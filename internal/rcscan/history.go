package rcscan

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// HistoryFiles are the shell history files that exist. History keeps every
// command typed, including ones that carried a token.
func HistoryFiles(home string) []string {
	var cands []string
	if h := os.Getenv("HISTFILE"); filepath.IsAbs(h) {
		cands = append(cands, h)
	}
	if z := os.Getenv("ZDOTDIR"); filepath.IsAbs(z) {
		cands = append(cands, filepath.Join(z, ".zsh_history"))
	}
	// The session files are macOS Terminal's separate history per window.
	for _, g := range []string{".zsh_history", ".zhistory", ".histfile", ".bash_history",
		".local/share/fish/fish_history", ".zsh_sessions/*.history*", ".bash_sessions/*.history*"} {
		m, _ := filepath.Glob(filepath.Join(home, g))
		cands = append(cands, m...)
	}
	seen := map[string]bool{}
	var out []string
	for _, c := range cands {
		real, err := filepath.EvalSymlinks(c)
		if err != nil || seen[real] {
			continue
		}
		if fi, err := os.Stat(real); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		seen[real] = true
		out = append(out, real)
	}
	return out
}

// HistoryHit says how many history entries in a file contain stored values.
// It never includes the entries themselves.
type HistoryHit struct {
	File    string   `json:"file"`
	Entries int      `json:"entries"`
	Tokens  []string `json:"tokens"` // names of the tokens whose values were found
}

var bashStampRe = regexp.MustCompile(`^#\d{9,}$`)

// entries groups a history file's lines into whole commands, so a multi-line
// one is kept or removed as a unit. It returns each line's entry number.
func entries(path string, lines []string) []int {
	stamped := len(lines) > 0 && bashStampRe.MatchString(lines[0])
	starts := func(i int) bool { return true } // plain bash: one line, one entry
	switch {
	case strings.HasSuffix(path, "fish_history"):
		starts = func(i int) bool { return strings.HasPrefix(lines[i], "- cmd:") }
	case stamped: // bash with HISTTIMEFORMAT: "#1700000000" precedes each command
		starts = func(i int) bool { return bashStampRe.MatchString(lines[i]) }
	case !strings.Contains(path, "bash"): // zsh joins a multi-line command with backslashes
		starts = func(i int) bool { return !strings.HasSuffix(lines[i-1], `\`) }
	}
	id := make([]int, len(lines))
	n := 0
	for i := range lines {
		if i > 0 && starts(i) {
			n++
		}
		id[i] = n
	}
	return id
}

// findHistory returns the lines to keep, how many entries would go, and the
// names of the tokens found.
func findHistory(path string, lines []string, secrets map[string]string) (kept []string, n int, names []string) {
	id := entries(path, lines)
	hit, found := map[int]bool{}, map[string]bool{}
	for i, l := range lines {
		for name, v := range secrets {
			if Searchable(v) && containsValue(l, v) {
				hit[id[i]], found[name] = true, true
			}
		}
	}
	for i, l := range lines {
		if !hit[id[i]] {
			kept = append(kept, l)
		}
	}
	for name := range found {
		names = append(names, name)
	}
	sort.Strings(names)
	return kept, len(hit), names
}

// ScanHistory reports which history files contain any of the given values
// (token name -> value), and which files could not be read. Nothing is changed.
func ScanHistory(files []string, secrets map[string]string) (out []HistoryHit, unread []string) {
	for _, f := range files {
		lines, _, err := readLines(f)
		if err != nil {
			unread = append(unread, f)
			continue
		}
		if _, n, names := findHistory(f, lines, secrets); n > 0 {
			out = append(out, HistoryHit{File: f, Entries: n, Tokens: names})
		}
	}
	return out, unread
}

// CleanHistory deletes every entry containing one of the values from path and
// returns how many went. No copy of the deleted entries is kept.
func CleanHistory(path string, secrets map[string]string) (int, error) {
	lines, trailingNL, err := readLines(path)
	if err != nil {
		return 0, err
	}
	kept, n, _ := findHistory(path, lines, secrets)
	if n == 0 {
		return 0, nil
	}
	return n, replaceFile(path, joinLines(lines, trailingNL), joinLines(kept, trailingNL))
}
