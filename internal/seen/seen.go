// Package seen searches the conversations AI agents save on this machine for
// stored values. It only reads, and never returns or logs any content.
package seen

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/DeeAjayi/ocluso/internal/redact"
)

// File is one saved conversation, or one app's store of them.
type File struct {
	Agent string
	Path  string
	Size  int64
	mod   time.Time
	lines bool // one JSON record per line
}

// Files lists the saved conversations under home.
func Files(home string) []File {
	var out []File
	add := func(agent, root string, lines bool, ok func(string) bool) {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() || !ok(p) {
				return nil
			}
			if fi, err := d.Info(); err == nil && fi.Size() > 0 {
				out = append(out, File{agent, p, fi.Size(), fi.ModTime(), lines})
			}
			return nil
		})
	}
	ext := func(es ...string) func(string) bool {
		return func(p string) bool {
			for _, e := range es {
				if strings.HasSuffix(p, e) {
					return true
				}
			}
			return false
		}
	}
	h := func(p ...string) string { return filepath.Join(append([]string{home}, p...)...) }
	add("Claude Code", h(".claude", "projects"), true, ext(".jsonl", ".txt"))
	add("Claude Code", h(".claude", "history.jsonl"), true, ext(""))
	add("Codex", h(".codex", "sessions"), true, ext(".jsonl"))
	add("Codex", h(".codex", "archived_sessions"), true, ext(".jsonl"))
	add("Codex", h(".codex", "history.jsonl"), true, ext(""))
	add("Gemini CLI", h(".gemini", "tmp"), false, ext(".json", ".jsonl"))
	for _, base := range []string{h("Library", "Application Support", "Cursor", "User"), h(".config", "Cursor", "User")} {
		add("Cursor", filepath.Join(base, "globalStorage"), false, ext("state.vscdb", "state.vscdb-wal"))
		add("Cursor", filepath.Join(base, "workspaceStorage"), false, ext("state.vscdb", "state.vscdb-wal"))
	}
	return out
}

// Hit says that a value is in a saved conversation.
type Hit struct {
	Token  string     `json:"token"`
	Agent  string     `json:"agent"`
	Path   string     `json:"path"`
	Folder string     `json:"folder,omitempty"` // where the agent was working
	Last   *time.Time `json:"last,omitempty"`   // when it was last seen there; unknown for Cursor
}

type needle struct {
	token string
	b     []byte
}

// Search looks for the values in files. Files that can't be read are returned.
func Search(files []File, secrets []redact.Secret) (hits []Hit, unread []string) {
	var ns []needle
	longest := 0
	for _, s := range secrets {
		for _, f := range redact.Forms(s) {
			ns = append(ns, needle{s.Name, f})
			longest = max(longest, len(f))
		}
	}
	if len(ns) == 0 {
		return nil, nil
	}
	// Biggest first, so one huge file doesn't run alone at the end.
	files = append([]File{}, files...)
	sort.Slice(files, func(i, j int) bool { return files[i].Size > files[j].Size })
	var mu sync.Mutex
	var wg sync.WaitGroup
	work := make(chan File)
	for range min(8, runtime.NumCPU()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := make([]byte, 4<<20+longest)
			for f := range work {
				found, err := scan(f.Path, ns, longest, buf)
				var hs []Hit
				if err == nil && len(found) > 0 {
					hs = locate(f, ns, found)
				}
				mu.Lock()
				hits = append(hits, hs...)
				if err != nil && !errors.Is(err, fs.ErrNotExist) {
					unread = append(unread, f.Path)
				}
				mu.Unlock()
			}
		}()
	}
	for _, f := range files {
		work <- f
	}
	close(work)
	wg.Wait()
	sort.Slice(hits, func(i, j int) bool { return hits[i].Path+hits[i].Token < hits[j].Path+hits[j].Token })
	sort.Strings(unread)
	return hits, unread
}

// scan reports which tokens occur anywhere in the file.
func scan(path string, ns []needle, longest int, buf []byte) (map[string]bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	found := map[string]bool{}
	keep := 0 // bytes carried over, so a value across two reads is found
	for {
		n, err := io.ReadFull(f, buf[keep:])
		data := buf[:keep+n]
		for _, x := range ns {
			if !found[x.token] && bytes.Contains(data, x.b) {
				found[x.token] = true
			}
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return found, nil
		}
		if err != nil {
			return found, err
		}
		keep = copy(buf, data[len(data)-min(longest, len(data)):])
	}
}

var (
	stampRe = regexp.MustCompile(`"timestamp"\s*:\s*(?:"([^"]{10,40})"|(\d{10,13}))`)
	cwdRe   = regexp.MustCompile(`"(?:cwd|project)"\s*:\s*"((?:[^"\\]|\\.){1,400})"`)
)

// locate finds when and in which folder the tokens appear.
func locate(f File, ns []needle, found map[string]bool) []Hit {
	at := map[string]*Hit{}
	for t := range found {
		at[t] = &Hit{Token: t, Agent: f.Agent, Path: f.Path}
	}
	if fh, err := os.Open(f.Path); err == nil && f.lines {
		defer fh.Close()
		r := bufio.NewReaderSize(fh, 1<<20)
		folder := ""
		for {
			line, err := r.ReadBytes('\n')
			if m := cwdRe.FindSubmatch(line); m != nil {
				folder = string(m[1])
			}
			for _, x := range ns {
				h := at[x.token]
				if h == nil || !bytes.Contains(line, x.b) {
					continue
				}
				h.Folder = folder
				if m := stampRe.FindSubmatch(line); m != nil {
					if ts, ok := parseStamp(string(m[1]), string(m[2])); ok && (h.Last == nil || ts.After(*h.Last)) {
						h.Last = &ts
					}
				}
			}
			if err != nil {
				break
			}
		}
	}
	var out []Hit
	for _, h := range at {
		if h.Last == nil && f.Agent != "Cursor" {
			m := f.mod
			h.Last = &m
		}
		out = append(out, *h)
	}
	return out
}

func parseStamp(text, num string) (time.Time, bool) {
	if text != "" {
		t, err := time.Parse(time.RFC3339, text)
		return t, err == nil
	}
	var n int64
	for _, c := range num {
		n = n*10 + int64(c-'0')
	}
	if len(num) > 11 {
		return time.UnixMilli(n), true
	}
	return time.Unix(n, 0), true
}
