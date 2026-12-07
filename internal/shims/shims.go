// Package shims manages the small wrapper scripts that make ordinary commands
// (tofu, gh, ...) receive their bound tokens automatically.
package shims

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const header = "# ocluso shim"

// Script returns the shim content for cmd. If ocluso is gone (deleted without
// a teardown), the shim runs the real command instead of breaking it.
func Script(bin, cmd string) string {
	return "#!/bin/sh\n" + header + " for " + cmd + " (generated; manage with `ocluso shims`)\n" +
		"if [ -x " + shq(bin) + " ]; then exec " + shq(bin) + " shim-exec " + shq(cmd) + ` "$@"; fi
here=$(cd "$(dirname "$0")" && pwd -P); IFS=:; set -f
for d in $PATH; do
  [ "$(cd "${d:-.}" 2>/dev/null && pwd -P)" = "$here" ] && continue
  if [ -f "${d:-.}/"` + shq(cmd) + ` ] && [ -x "${d:-.}/"` + shq(cmd) + ` ]; then unset IFS; exec "${d:-.}/"` + shq(cmd) + ` "$@"; fi
done
echo "ocluso: "` + shq(cmd) + `" not found" >&2; exit 127
`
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
		if rerr == nil && string(old) == content && executable(p) {
			continue
		}
		if err := os.WriteFile(p, []byte(content), 0o755); err != nil {
			return added, removed, err
		}
		if err := os.Chmod(p, 0o755); err != nil { // WriteFile keeps an existing file's mode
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

func executable(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0
}

// Target returns the ocluso that cmd's shim starts, or "" if there is no
// working shim for cmd in dir.
func Target(dir, cmd string) string {
	p := filepath.Join(dir, cmd)
	b, err := os.ReadFile(p)
	if err != nil || !executable(p) {
		return ""
	}
	_, rest, _ := strings.Cut(string(b), "\nif [ -x '")
	bin, _, _ := strings.Cut(rest, "' ]; then exec ")
	bin = strings.ReplaceAll(bin, `'\''`, "'")
	if string(b) != Script(bin, cmd) {
		return ""
	}
	return bin
}
