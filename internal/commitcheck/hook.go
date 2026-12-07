package commitcheck

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode/utf8"
)

// The check is added to a repository's pre-commit hook as a marked block
// right after the first line, because a hook often ends in exit or exec.
// Removing the block gives back exactly the bytes that were there before.

const (
	blockBegin = "# >>> ocluso commit-check >>>"
	blockEnd   = "# <<< ocluso commit-check <<<"
	// In the first line of the block if ocluso made the file, so removal
	// deletes it again.
	madeNote = " (ocluso made this file)"
	shebang  = "#!/bin/sh\n"
)

// run is the shell text that runs the check. Only exit code 1 means a key was
// found: a broken ocluso must not stop anyone from committing.
const run = " commit-check --quiet || [ $? -ne 1 ] || exit 1"

// SharedLine is for hooks that are committed: it does nothing on a machine
// without ocluso.
const SharedLine = "if command -v ocluso >/dev/null; then ocluso" + run + "; fi"

// PreCommitHook is the same for .pre-commit-config.yaml.
const PreCommitHook = `  - repo: local
    hooks:
      - id: ocluso
        name: no keys in the commit
        language: system
        entry: sh -c 'command -v ocluso >/dev/null || exit 0; ocluso commit-check --quiet; [ $? -ne 1 ]'
        always_run: true
        pass_filenames: false`

// LefthookCommand is the same for lefthook.yml.
const LefthookCommand = "pre-commit:\n  commands:\n    ocluso:\n      run: " + SharedLine

func block(bin, note string) string {
	q := "'" + strings.ReplaceAll(bin, "'", `'\''`) + "'"
	return blockBegin + note + "\n" +
		"# Stops a commit that contains a key. Remove with: ocluso commit-check --remove\n" +
		startsBegin + q + startsEnd + "\n" +
		"if [ -n \"$ocluso_bin\" ]; then \"$ocluso_bin\"" + run + "; fi\n" +
		blockEnd
}

// If that ocluso is gone, another one on PATH will do.
const (
	startsBegin = "ocluso_bin="
	startsEnd   = `; [ -x "$ocluso_bin" ] || ocluso_bin=$(command -v ocluso) || ocluso_bin=`
)

// HookStarts returns the ocluso a hook starts, or "" if it has no check.
func HookStarts(hook string) string {
	b, err := os.ReadFile(hook)
	if err != nil {
		return ""
	}
	start, end, err := findBlock(hook, string(b))
	if err != nil || start < 0 {
		return ""
	}
	_, rest, _ := strings.Cut(string(b[start:end]), "\n"+startsBegin+"'")
	bin, _, ok := strings.Cut(rest, "'"+startsEnd+"\n")
	if !ok {
		return ""
	}
	return strings.ReplaceAll(bin, `'\''`, "'")
}

// Root is the folder of the repository a hook file belongs to.
func (g *Git) Root(hook string) string {
	if root, ok := strings.CutSuffix(hook, "/.git/hooks/pre-commit"); ok {
		return root
	}
	root, _ := g.output("rev-parse", "--show-toplevel")
	return root
}

// Manual means the hook must not be edited by ocluso.
type Manual struct {
	File string // the hook, or the file to change
	Why  string
	Add  string // text for the user to add; "" if it is not a shell script
}

func (m *Manual) Error() string { return m.Why }

// managers own the hook they wrote and may write it again at any time.
var managers = []struct{ text, name, file, add string }{
	{"pre-commit.com", "the pre-commit framework", ".pre-commit-config.yaml", PreCommitHook},
	{"husky", "husky", ".husky/pre-commit", SharedLine},
	{"lefthook", "lefthook", "lefthook.yml", LefthookCommand},
	{"overcommit", "overcommit", ".overcommit.yml", ""},
}

// hook finds the pre-commit hook and reads it ("" and exists=false if there is none).
func (g *Git) hook() (path, content string, exists bool, err error) {
	dir, own, err := g.hooks()
	if err != nil {
		return "", "", false, err
	}
	path = filepath.Join(dir, "pre-commit")
	if !own {
		m := &Manual{File: path, Why: "this repository takes its hooks from " + dir + " (core.hooksPath), which ocluso leaves alone", Add: SharedLine}
		if filepath.Base(dir) == "_" { // husky 9 writes .husky/_ itself and runs .husky/pre-commit
			m.File = filepath.Join(filepath.Dir(dir), "pre-commit")
		}
		return path, "", false, m
	}
	fi, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return path, "", false, nil
	}
	if err != nil {
		return path, "", false, err
	}
	if !fi.Mode().IsRegular() {
		return path, "", true, &Manual{File: path, Why: "the pre-commit hook is a link to another file, which ocluso leaves alone", Add: SharedLine}
	}
	b, err := os.ReadFile(path)
	return path, string(b), true, err
}

// editable explains why the block can't go into an existing hook, or nil.
func editable(path, content string) error {
	for _, m := range managers {
		if strings.Contains(strings.ToLower(content), m.text) {
			return &Manual{File: m.file, Why: "the pre-commit hook here belongs to " + m.name + ", which would overwrite a change", Add: m.add}
		}
	}
	first, _, _ := strings.Cut(content, "\n")
	if !utf8.ValidString(content) || strings.ContainsRune(content, 0) || !shellScript(first) {
		return &Manual{File: path, Why: "the pre-commit hook here is not a shell script"}
	}
	if hybrid(content) {
		return &Manual{File: path, Why: "the pre-commit hook here is a shell script and a program in another language in one"}
	}
	if fi, err := os.Stat(path); err != nil {
		return err
	} else if fi.Mode().Perm()&0o111 == 0 {
		return &Manual{File: path, Why: "the pre-commit hook here is switched off (it is not executable), and adding the check would switch it on", Add: SharedLine}
	} else if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Nlink > 1 {
		return &Manual{File: path, Why: "the pre-commit hook here is shared with another file (a hard link)", Add: SharedLine}
	}
	return nil
}

// shellScript reports whether a hook with this first line is run by a shell
// that understands the block. Git starts a script without "#!" with sh.
func shellScript(first string) bool {
	rest, ok := strings.CutPrefix(first, "#!")
	if !ok {
		return !strings.HasSuffix(first, "\r")
	}
	if strings.HasSuffix(first, "\r") {
		return false
	}
	f := strings.Fields(rest)
	for len(f) > 1 && (filepath.Base(f[0]) == "env" || strings.HasPrefix(f[0], "-") || strings.Contains(f[0], "=")) {
		f = f[1:]
	}
	if len(f) == 0 {
		return false
	}
	switch filepath.Base(f[0]) {
	case "sh", "bash", "dash", "zsh", "ksh", "ash":
		return true
	}
	return false
}

// A script can hand itself to another language, which then reads all of it
// again, including lines ocluso would add.
var (
	handsOver = regexp.MustCompile(`(?m)^[^#\n]*\bexec\b.*[\s"'=]\$(?:0|\{0\}|\{?BASH_SOURCE\S*)["']?(?:\s|$)`)
	twoInOne  = regexp.MustCompile(`^(?:''|""|["']:|["']exec|//|/\*|:["'])`)
)

func hybrid(content string) bool {
	if handsOver.MatchString(strings.ReplaceAll(content, "\\\n", " ")) {
		return true
	}
	for _, l := range strings.Split(content, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			return twoInOne.MatchString(l)
		}
	}
	return false
}

// findBlock returns where the block starts and ends (start -1 if there is none).
func findBlock(path, s string) (start, end int, err error) {
	n, m := strings.Count(s, blockBegin), strings.Count(s, blockEnd)
	if n == 0 && m == 0 {
		return -1, -1, nil
	}
	start, end = strings.Index(s, blockBegin), strings.Index(s, blockEnd)
	if n != 1 || m != 1 || end < start {
		return 0, 0, fmt.Errorf("the ocluso lines in %s are damaged. Delete everything from %q to %q by hand, then run this again", path, blockBegin, blockEnd)
	}
	return start, end + len(blockEnd), nil
}

// Install adds the check to this repository's pre-commit hook. changed is
// false if it was there already.
func (g *Git) Install(bin string) (path string, changed bool, err error) {
	path, old, exists, err := g.hook()
	if err != nil {
		return path, false, err
	}
	if !exists {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return path, false, err
		}
		return path, true, create(path, shebang+block(bin, madeNote)+"\n")
	}
	start, end, err := findBlock(path, old)
	if err != nil {
		return path, false, err
	}
	if start < 0 {
		if err := editable(path, old); err != nil {
			return path, false, err
		}
		new := block(bin, "") + "\n" + old
		if strings.HasPrefix(old, "#!") {
			first, rest, nl := strings.Cut(old, "\n")
			new = first + "\n" + block(bin, "")
			if nl {
				new += "\n" + rest
			}
		}
		return path, true, replace(path, old, new)
	}
	note := ""
	if strings.HasPrefix(old[start+len(blockBegin):], madeNote) {
		note = madeNote
	}
	new := old[:start] + block(bin, note) + old[end:]
	if new == old {
		return path, false, nil
	}
	return path, true, replace(path, old, new)
}

// Remove takes the check out again. changed is false if it was not there.
func (g *Git) Remove() (path string, changed bool, err error) {
	path, old, exists, err := g.hook()
	if err != nil || !exists {
		return path, false, err
	}
	start, end, err := findBlock(path, old)
	if err != nil || start < 0 {
		return path, false, err
	}
	made := strings.HasPrefix(old[start+len(blockBegin):], madeNote)
	if end < len(old) && old[end] == '\n' {
		end++
	} else if start > 0 {
		start-- // the file ended without a newline
	}
	new := old[:start] + old[end:]
	if made && new == shebang {
		return path, true, os.Remove(path)
	}
	return path, true, replace(path, old, new)
}

// create writes a new hook, but never over one that just appeared.
func create(path, content string) error {
	tmp, err := write(path, content, 0o755)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	err = os.Link(tmp, path)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s was created just now; nothing was written. Run this again", path)
	}
	if err != nil { // a file system without hard links
		err = os.Rename(tmp, path)
	}
	return err
}

// replace swaps a hook's content in one step, keeping its permissions. It
// gives up if the file changed meanwhile.
func replace(path, old, new string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp, err := write(path, new, fi.Mode().Perm())
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	if now, err := os.ReadFile(path); err != nil || string(now) != old {
		return fmt.Errorf("%s changed just now; nothing was written. Run this again", path)
	}
	return os.Rename(tmp, path)
}

func write(path, content string, mode os.FileMode) (string, error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".ocluso-*")
	if err != nil {
		return "", err
	}
	_, err = tmp.WriteString(content)
	if err = errors.Join(err, tmp.Chmod(mode), tmp.Sync(), tmp.Close()); err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}
