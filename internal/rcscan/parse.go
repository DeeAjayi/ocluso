package rcscan

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// atCommand asks the real shell whether line n (1-based) is a command of its
// own. It parses two variants of the file: one with a syntax error on that
// line, one with two harmless commands. Inside a string or here-document the
// error goes unnoticed; inside a list both fail. Mistakes further down don't
// matter. known is false if no shell could judge; badLine is then the line
// the shell stumbles over, if any. Nothing is executed (-n), the content
// travels on stdin, and of the shell's message, which may quote the file,
// only the line number is used.
func atCommand(lines []string, path string, n int) (yes, known bool, badLine int) {
	if n >= 2 && strings.HasSuffix(strings.TrimSuffix(lines[n-2], "\r"), `\`) {
		return false, true, 0
	}
	sh := shellFor(path)
	if sh == "" {
		return false, false, 0
	}
	// firstError returns the line of the first syntax error, 0 if there is none.
	firstError := func(repl string) int {
		ls := append([]string{}, lines...)
		ls[n-1] = repl
		args := []string{"-n", "/dev/stdin"}
		if filepath.Base(sh) == "zsh" {
			args = []string{"-f", "-n", "/dev/stdin"}
		}
		c := exec.Command(sh, args...)
		c.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=en_US.UTF-8"} // no BASH_ENV, no ZDOTDIR
		c.Dir = "/"
		c.Stdin = strings.NewReader(strings.Join(ls, "\n") + "\n")
		var msg bytes.Buffer
		c.Stderr = &msg
		err := c.Run()
		if m := errLineRe.FindSubmatch(msg.Bytes()); m != nil {
			line, _ := strconv.Atoi(string(m[1]))
			return max(line, 1)
		}
		if err != nil || msg.Len() > 0 {
			return 1
		}
		return 0
	}
	if e := firstError(lines[n-1]); e > 0 && e <= n {
		return false, false, e
	}
	fine, broken := firstError(": && :"), firstError(";; ;;")
	return (fine == 0 || fine > n) && broken == n, true, 0
}

var errLineRe = regexp.MustCompile(`^/dev/stdin:(?: line )?(\d+):`)

func shellFor(path string) string {
	base := filepath.Base(path)
	name := filepath.Base(os.Getenv("SHELL")) // a sourced file: the user's own shell
	switch {
	case strings.HasSuffix(base, ".fish"):
		return ""
	case strings.HasPrefix(base, ".z") || strings.HasSuffix(base, ".zsh"):
		name = "zsh"
	case strings.HasPrefix(base, ".bash") || strings.HasSuffix(base, ".bash") || base == ".profile":
		name = "bash"
	}
	if name != "zsh" && name != "bash" {
		return ""
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	return p
}
