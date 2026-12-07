package rcscan

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
)

// Removal asks for one finding's value to be taken out of its file.
type Removal struct {
	Line  int    // 1-based, as reported by Scan
	Name  string // the variable the line assigns
	Value string // the literal value expected there (never logged)
}

// A line qualifies only if it is nothing but one assignment of a literal:
//
//	export NAME=value        NAME="value"   # comment
//	typeset -x NAME='value'  set -gx NAME value        (fish)
//
// It is replaced by a no-op command, never deleted: deleting could leave an
// `if` body empty, or make the next line the target of a trailing `&&`.
var (
	simpleRe     = regexp.MustCompile(`^(\s*)(?:export\s+|declare\s+-x\s+|typeset\s+-x\s+)?([A-Za-z_][A-Za-z0-9_]*)=("[^"\\$` + "`" + `]*"|'[^']*'|[^\s;&|"'` + "`" + `$()<>\\#]+)\s*;?\s*(?:#.*)?$`)
	simpleFishRe = regexp.MustCompile(`^(\s*)set\s+(?:-[a-zA-Z]+\s+)+([A-Za-z_][A-Za-z0-9_]*)\s+("[^"\\$]*"|'[^']*'|[^\s;&|"'$()<>\\#]+)\s*;?\s*(?:#.*)?$`)
)

func simpleAssignment(line string, fish bool) (indent, name, value string, ok bool) {
	re := simpleRe
	if fish {
		re = simpleFishRe
	}
	m := re.FindStringSubmatch(strings.TrimSuffix(line, "\r"))
	if m == nil {
		return "", "", "", false
	}
	v := m[3]
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') {
		v = v[1 : len(v)-1]
	}
	return m[1], m[2], v, true
}

// CanRemove says whether the value a finding points at could be taken out,
// and if not, why. files are all the startup files (see Files): a use of the
// variable, or another assignment, in any of them keeps the line.
func CanRemove(f Finding, files []string) (bool, string) {
	if f.Kind != "literal" || f.Trailing {
		return false, "the value is computed when the shell starts; edit the line by hand"
	}
	lines, _, err := readLines(f.File)
	if err != nil {
		return false, "the file cannot be read"
	}
	if _, why := checkLine(lines, f.File, Removal{Line: f.Line, Name: f.Name, Value: f.Value}); why != "" {
		return false, why
	}
	q := regexp.QuoteMeta(f.Name)
	uses := regexp.MustCompile(`\$\{?(?:\([^)]*\)|[#^=~!])*` + q + `\b`)
	sets := regexp.MustCompile(`(?:^|[\s;&|(])` + q + `\+?=|\bset\s+(?:-\S+\s+)*` + q + `\s`)
	for _, file := range files {
		ls, _, err := readLines(file)
		if err != nil {
			continue
		}
		for i, l := range ls {
			if (file == f.File && i == f.Line-1) || strings.HasPrefix(strings.TrimSpace(l), "#") {
				continue
			}
			at := fmt.Sprintf("%s:%d", filepath.Base(file), i+1)
			if uses.MatchString(l) {
				return false, at + " uses $" + f.Name + ", so removing this would break it; edit both by hand"
			}
			if sets.MatchString(l) {
				// The same value twice is fine: both lines go.
				if _, n, v, ok := simpleAssignment(l, strings.HasSuffix(file, ".fish")); !ok || n != f.Name || v != f.Value {
					return false, at + " sets it too, and would take over; edit both by hand"
				}
			}
		}
	}
	return true, ""
}

// checkLine returns the replacement for the line, or why it must stay.
func checkLine(lines []string, path string, r Removal) (replacement, why string) {
	if r.Line < 1 || r.Line > len(lines) {
		return "", "the file has changed since it was scanned"
	}
	line := lines[r.Line-1]
	fish := strings.HasSuffix(path, ".fish")
	indent, name, value, ok := simpleAssignment(line, fish)
	if !ok {
		return "", "the line does more than set this one variable; edit it by hand"
	}
	if name != r.Name || value != r.Value {
		return "", "the file has changed since it was scanned"
	}
	ok, known, badLine := atCommand(lines, path, r.Line)
	if !known {
		ok = !insideText(lines[:r.Line-1])
	}
	if !ok && badLine > 0 {
		return "", fmt.Sprintf("the shell finds a syntax error at line %d, so this can't be changed safely; edit it by hand", badLine)
	}
	if !ok {
		return "", "the line is part of a longer string, list or here-document; edit it by hand"
	}
	noop := ":"
	if fish {
		noop = "true"
	}
	cr := ""
	if strings.HasSuffix(line, "\r") {
		cr = "\r"
	}
	return indent + noop + " # " + name + " is now in ocluso" + cr, ""
}

var heredocRe = regexp.MustCompile(`^<<(-?)\s*(?:"([^"]+)"|'([^']+)'|\\?([A-Za-z0-9_.!-]+))`)

// insideText reports whether the line after these ones would not start a new
// command: an open quote, parenthesis or here-document, or a continuation.
// It is a rough lexer that errs towards true, which keeps the line.
func insideText(lines []string) bool {
	type doc struct {
		word string
		tabs bool
	}
	var docs []doc
	var quote byte
	depth := 0
	cont := false
	for _, l := range lines {
		l = strings.TrimSuffix(l, "\r")
		if quote == 0 && len(docs) > 0 {
			t := l
			if docs[0].tabs {
				t = strings.TrimLeft(t, "\t")
			}
			if t == docs[0].word {
				docs = docs[1:]
			}
			continue
		}
		cont = false
		for i := 0; i < len(l); i++ {
			c := l[i]
			switch {
			case c == '\\' && quote != '\'':
				cont = i == len(l)-1
				i++
			case quote != 0:
				if c == quote || quote == '$' && c == '\'' {
					quote = 0
				}
			case c == '\'' && i > 0 && l[i-1] == '$': // $'…' allows \'
				quote = '$'
			case c == '\'' || c == '"' || c == '`':
				quote = c
			case c == '#' && (i == 0 || strings.IndexByte(" \t;&|", l[i-1]) >= 0): // not "(#", a zsh glob flag
				i = len(l)
			case c == '(':
				depth++
			case c == ')' && depth > 0: // an unmatched one ends a `case` pattern
				depth--
			case c == '<' && strings.HasPrefix(l[i:], "<<<"):
				i += 2
			case c == '<':
				if m := heredocRe.FindStringSubmatch(l[i:]); m != nil {
					docs = append(docs, doc{m[2] + m[3] + m[4], m[1] == "-"})
					i += len(m[0]) - 1
				}
			}
		}
	}
	return quote != 0 || depth > 0 || len(docs) > 0 || cont
}

// RemoveLines replaces the given assignments in path, all or nothing. Each
// line must still hold exactly the expected variable and value. No copy is
// kept: a copy would hold whatever other secrets the file has, and the
// removed values are in ocluso's store.
func RemoveLines(path string, removals []Removal) error {
	real, err := filepath.EvalSymlinks(path) // dotfiles: edit the target, keep the link
	if err != nil {
		return err
	}
	lines, trailingNL, err := readLines(real)
	if err != nil {
		return err
	}
	out := append([]string{}, lines...)
	for _, r := range removals {
		repl, why := checkLine(lines, path, r)
		if why != "" {
			return fmt.Errorf("%s:%d: %s", path, r.Line, why)
		}
		out[r.Line-1] = repl
	}
	return replaceFile(real, joinLines(lines, trailingNL), joinLines(out, trailingNL))
}

// Searchable reports whether a value is distinctive enough to look for inside
// other text. "postgres" is a password somewhere and a word everywhere.
func Searchable(v string) bool {
	return len(v) >= 16 && strings.ContainsAny(v, "0123456789") &&
		strings.ContainsAny(strings.ToLower(v), "abcdefghijklmnopqrstuvwxyz")
}

func alnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// replaceValue replaces v in s where it stands alone, not inside a longer word.
func replaceValue(s, v, with string) string {
	var b strings.Builder
	for from := 0; ; {
		i := strings.Index(s[from:], v)
		if i < 0 {
			b.WriteString(s[from:])
			return b.String()
		}
		i += from
		end := i + len(v)
		if i > 0 && alnum(s[i-1]) && alnum(v[0]) || end < len(s) && alnum(s[end]) && alnum(v[len(v)-1]) {
			b.WriteString(s[from : i+1])
			from = i + 1
			continue
		}
		b.WriteString(s[from:i])
		b.WriteString(with)
		from = end
	}
}

func containsValue(s, v string) bool {
	return strings.Contains(s, v) && replaceValue(s, v, "") != s
}

// Blank replaces a value in copies ocluso keeps. Teardown never restores a
// copy that contains it.
const Blank = "[value removed by ocluso]"

// ScrubBackups blanks stored values in the copies `ocluso setup` kept of
// files it edited (dir/STAMP/NAME, where NAME is the path under home with "/"
// written "__"), once the live file no longer contains the value. With dryRun
// it only counts.
func ScrubBackups(dir, home string, secrets map[string]string, dryRun bool) (int, error) {
	values := make([]string, 0, len(secrets))
	for _, v := range secrets {
		if Searchable(v) {
			values = append(values, v)
		}
	}
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	paths, _ := filepath.Glob(filepath.Join(dir, "*", "*")) // matches dotfiles too
	n := 0
	for _, p := range paths {
		if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		live, err := os.ReadFile(filepath.Join(home, strings.ReplaceAll(filepath.Base(p), "__", "/")))
		if err != nil {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return n, err
		}
		s := string(b)
		for _, v := range values {
			if !strings.Contains(string(live), v) {
				s = replaceValue(s, v, Blank)
			}
		}
		if s == string(b) {
			continue
		}
		n++
		if !dryRun {
			if err := replaceFile(p, string(b), s); err != nil {
				return n, err
			}
		}
	}
	return n, nil
}

// DropBackups deletes setup's copies of file. Teardown then removes only
// ocluso's own entry instead of restoring the copy.
func DropBackups(dir, home, file string) error {
	rel, err := filepath.Rel(home, file)
	if err != nil || strings.HasPrefix(rel, "..") {
		return nil
	}
	copies, _ := filepath.Glob(filepath.Join(dir, "*", "*"))
	var errs []error
	for _, c := range copies {
		if filepath.Base(c) == strings.ReplaceAll(rel, "/", "__") {
			errs = append(errs, os.Remove(c))
		}
	}
	return errors.Join(errs...)
}

func readLines(path string) (lines []string, trailingNL bool, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false, err
	}
	if len(b) > 64<<20 {
		return nil, false, errors.New("file is too large")
	}
	s := string(b)
	trailingNL = strings.HasSuffix(s, "\n")
	s = strings.TrimSuffix(s, "\n")
	if s == "" && !trailingNL {
		return nil, false, nil
	}
	return strings.Split(s, "\n"), trailingNL, nil
}

func joinLines(lines []string, trailingNL bool) string {
	s := strings.Join(lines, "\n")
	if trailingNL && len(lines) > 0 {
		s += "\n"
	}
	return s
}

// ReplaceFile is replaceFile for other packages.
func ReplaceFile(path, orig, data string) error { return replaceFile(path, orig, data) }

// replaceFile swaps path's content through a temporary file beside it,
// keeping the permissions. It gives up if the content is no longer orig, so a
// change made meanwhile (an editor, a shell saving history) is not lost.
func replaceFile(path, orig, data string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if fi.Mode().Perm()&0o200 == 0 {
		return fmt.Errorf("%s is read-only", path)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Nlink > 1 {
		return fmt.Errorf("%s has another hard link, which would keep the value; edit it by hand", path)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".ocluso-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(data)
	err = errors.Join(err, tmp.Chmod(fi.Mode().Perm()), tmp.Sync(), tmp.Close())
	if err != nil {
		return err
	}
	if now, err := os.ReadFile(path); err != nil || string(now) != orig {
		return fmt.Errorf("%s changed while it was being cleaned; nothing was written, try again", path)
	}
	return os.Rename(tmp.Name(), path)
}

// InGitRepo reports whether path sits inside a git working tree, in which
// case a value removed from the file may still be in the repository's history.
func InGitRepo(path string) bool {
	if r, err := filepath.EvalSymlinks(path); err == nil {
		path = r
	}
	for dir := filepath.Dir(path); ; {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}
