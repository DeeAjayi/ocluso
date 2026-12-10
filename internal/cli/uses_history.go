package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/DeeAjayi/ocluso/internal/audit"
)

// `where` reads the newest two log files, which is quick, but a key used once
// a quarter would drop out of them, and that is the one forgotten when it is
// replaced. So what leaves those two files is summed up in audit-uses.json,
// once, when `where` next runs: names, folders and counts, as in the log.

const pastVersion = 1

// pastUse sums up the uses of one token in one folder.
type pastUse struct {
	Token    string    `json:"token"`
	Cwd      string    `json:"cwd"`
	Server   string    `json:"server,omitempty"` // an MCP server's command: its folder is found later
	Uses     int       `json:"uses"`
	Last     time.Time `json:"last"`
	Commands []string  `json:"commands,omitempty"`
	Agents   []string  `json:"agents,omitempty"`
}

// pastUses is what the older log files said.
type pastUses struct {
	Version int        `json:"version"`
	Upto    time.Time  `json:"upto"`            // entries before this are counted here, the rest are in the newest two files
	Since   *time.Time `json:"since,omitempty"` // the oldest entry counted
	Folders []string   `json:"folders,omitempty"`
	Uses    []pastUse  `json:"uses,omitempty"`

	rows    map[[3]string]int // token, folder, server -> index in Uses
	folders map[string]bool
}

func pastPath() string {
	if audit.Path() == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(audit.Path()), "audit-uses.json")
}

// readUses reads what the log says about uses: the newest two files into
// recent, and what has left them from audit-uses.json, adding first what
// left them since the last time. Both are read under one lock, so that two
// runs at once agree on where one ends and the other starts. A summary this
// ocluso can't read, or one from a newer ocluso, is used as far as it goes
// and never written over: it may be the only record of old uses.
func readUses() (recent, past *pastUses, err error) {
	recent, past = &pastUses{}, &pastUses{Version: pastVersion}
	file := pastPath()
	write := false
	if file != "" {
		if unlock := lockPast(file); unlock != nil {
			defer unlock()
			write = true
		}
		switch b, rerr := os.ReadFile(file); {
		case errors.Is(rerr, os.ErrNotExist):
		case rerr != nil:
			write = false
		default:
			var p pastUses
			switch jerr := json.Unmarshal(b, &p); {
			case jerr == nil && p.Version == pastVersion:
				past = &p
			case jerr == nil && p.Version > pastVersion:
				write = false // a newer ocluso's; it adds to it itself
			} // else damaged, or from before: start again
		}
	}
	upto := past.Upto
	var boundary time.Time
	err = audit.Each(func(e audit.Entry) {
		if t := e.Time; !t.IsZero() && (boundary.IsZero() || t.Before(boundary)) {
			boundary = t
		}
		recent.add(e)
	})
	// A boundary before upto means older entries came into the newest files:
	// imported, written with a wrong clock, or a log put back from a backup.
	// They count as they are, and the summary stays as it is; only a backup
	// of files already summed up counts twice.
	if err != nil || boundary.IsZero() || !boundary.After(upto) {
		return recent, past, err
	}
	if audit.EachOlder(upto, boundary, past.add) != nil {
		return recent, past, nil // not saved: the next run tries again
	}
	past.Upto = boundary
	if write {
		past.tidy()
		past.save(file)
	}
	return recent, past, nil
}

// lockPast waits a little for the summary's lock and returns how to let it
// go, or nil: then the summary is only read, not added to.
func lockPast(file string) func() {
	lock, err := os.OpenFile(file+".lock", os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil
	}
	for start := time.Now(); ; time.Sleep(50 * time.Millisecond) {
		if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
			return func() { lock.Close() }
		}
		if time.Since(start) > 2*time.Second {
			lock.Close()
			return nil
		}
	}
}

func (p *pastUses) add(e audit.Entry) {
	if p.rows == nil {
		p.rows, p.folders = map[[3]string]int{}, map[string]bool{}
		for i, u := range p.Uses {
			p.rows[[3]string{u.Token, u.Cwd, u.Server}] = i
		}
		for _, d := range p.Folders {
			p.folders[d] = true
		}
	}
	if t := e.Time; !t.IsZero() && (p.Since == nil || t.Before(*p.Since)) {
		p.Since = &t
	}
	cwd := filepath.Clean(e.Cwd)
	if !filepath.IsAbs(e.Cwd) {
		cwd = ""
	} else if !p.folders[cwd] {
		p.folders[cwd] = true
		p.Folders = append(p.Folders, cwd)
	}
	if e.Event != "access" {
		return
	}
	server := ""
	if e.Via == "mcp-server" {
		server = e.Command
	}
	for _, n := range e.Tokens {
		k := [3]string{n, cwd, server}
		i, ok := p.rows[k]
		if !ok {
			i = len(p.Uses)
			p.rows[k] = i
			p.Uses = append(p.Uses, pastUse{Token: n, Cwd: cwd, Server: server})
		}
		u := &p.Uses[i]
		u.Uses++
		if e.Time.After(u.Last) {
			u.Last = e.Time
		}
		if c := programOf(e.Command); c != "" && !slices.Contains(u.Commands, c) {
			u.Commands = append(u.Commands, c)
		}
		if a := e.Actor; a != "" && a != "human" && !slices.Contains(u.Agents, a) {
			u.Agents = append(u.Agents, a)
		}
	}
}

// tidy drops folders that are gone: they only serve to find MCP settings in
// them. Uses in a folder that is gone stay, as `where` shows those too.
func (p *pastUses) tidy() {
	p.Folders = slices.DeleteFunc(p.Folders, gone)
	slices.Sort(p.Folders)
}

func (p *pastUses) save(file string) {
	b, err := json.Marshal(p)
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".audit-uses-*") // 0600, like the log
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil || tmp.Sync() != nil || tmp.Close() != nil {
		tmp.Close()
		return
	}
	_ = os.Rename(tmp.Name(), file)
}
