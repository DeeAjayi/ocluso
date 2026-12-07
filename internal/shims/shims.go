// Package shims manages the small wrapper scripts that make ordinary commands
// (tofu, gh, ...) receive their bound tokens automatically.
package shims

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const header = "# tokenward shim"

// Script returns the shim content for cmd.
func Script(bin, cmd string) string {
	return "#!/bin/sh\n" + header + " for " + cmd + " (generated; manage with `tokenward shims`)\n" +
		"exec " + shq(bin) + " shim-exec " + shq(cmd) + " \"$@\"\n"
}

func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// Sync makes dir contain exactly the shims for cmds. Returns added and removed.
func Sync(dir, bin string, cmds []string) (added, removed []string, err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, err
	}
	want := map[string]bool{}
	for _, c := range cmds {
		want[c] = true
		p := filepath.Join(dir, c)
		content := Script(bin, c)
		old, rerr := os.ReadFile(p)
		if rerr == nil && string(old) == content {
			continue
		}
		if err := os.WriteFile(p, []byte(content), 0o755); err != nil {
			return added, removed, err
		}
		if rerr != nil {
			added = append(added, c)
		}
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if want[e.Name()] {
			continue
		}
		p := filepath.Join(dir, e.Name())
		b, err := os.ReadFile(p)
		if err == nil && strings.Contains(string(b), header) {
			os.Remove(p)
			removed = append(removed, e.Name())
		}
	}
	return added, removed, nil
}

// List returns the shims present in dir.
func List(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out
}
