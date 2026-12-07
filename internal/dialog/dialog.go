// Package dialog asks the human at the machine for a secret through a native
// OS dialog with hidden input. It is how an AI agent can *request* a token
// (via MCP) without the value ever passing through the agent: the value goes
// from the dialog straight into ocluso and on into the keychain.
package dialog

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode"
)

var (
	ErrCancelled   = errors.New("the user cancelled the dialog")
	ErrTimeout     = errors.New("nobody answered the dialog in time")
	ErrUnavailable = errors.New("no way to show a dialog on this machine")
)

// Request describes the prompt.
type Request struct {
	Title   string
	Message string
	Button  string        // confirm button label
	Timeout time.Duration // default 5 minutes
}

// Clean makes agent-supplied text safe to show: no control characters, bounded length.
func Clean(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		// Invisible characters can reorder text or fake extra lines.
		if !unicode.IsGraphic(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if len([]rune(s)) > max {
		s = string([]rune(s)[:max]) + "…"
	}
	return s
}

// AskSecret shows a hidden-input dialog and returns what the user typed.
func AskSecret(ctx context.Context, r Request) (string, error) {
	if r.Timeout <= 0 {
		r.Timeout = 5 * time.Minute
	}
	if r.Button == "" {
		r.Button = "Store"
	}
	ctx, cancel := context.WithTimeout(ctx, r.Timeout+10*time.Second)
	defer cancel()
	// Test hook / custom UI: program receives title and message, prints the
	// value; exit 1 = cancelled, exit 2 = timed out.
	if prog := os.Getenv("OCLUSO_DIALOG"); prog != "" {
		return run(ctx, exec.CommandContext(ctx, prog, r.Title, r.Message), map[int]error{1: ErrCancelled, 2: ErrTimeout})
	}
	if os.Getenv("SSH_CONNECTION") != "" || runtime.GOOS != "darwin" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return "", ErrUnavailable // nobody would see it
	}
	switch runtime.GOOS {
	case "darwin":
		script := []string{
			"on run argv",
			"activate",
			"set r to display dialog (item 2 of argv) with title (item 1 of argv) default answer \"\" with hidden answer " +
				"buttons {\"Cancel\", (item 3 of argv)} default button (item 3 of argv) cancel button \"Cancel\" " +
				"with icon caution giving up after ((item 4 of argv) as integer)",
			"if gave up of r then error \"ocluso-timeout\" number 1",
			"return text returned of r",
			"end run",
		}
		args := []string{}
		for _, l := range script {
			args = append(args, "-e", l)
		}
		args = append(args, r.Title, r.Message, r.Button, fmt.Sprint(int(r.Timeout.Seconds())))
		v, err := run(ctx, exec.CommandContext(ctx, "/usr/bin/osascript", args...), nil)
		if err != nil {
			msg := err.Error()
			switch {
			case strings.Contains(msg, "-128"), strings.Contains(msg, "canceled"), strings.Contains(msg, "cancelled"):
				return "", ErrCancelled
			case strings.Contains(msg, "ocluso-timeout"):
				return "", ErrTimeout
			case strings.Contains(msg, "-1713"), strings.Contains(strings.ToLower(msg), "interaction is not allowed"): // no desktop session
				return "", ErrUnavailable
			}
		}
		return v, err
	default:
		if p, err := exec.LookPath("zenity"); err == nil {
			return run(ctx, exec.CommandContext(ctx, p, "--entry", "--hide-text", "--title", r.Title, "--text", r.Message,
				"--ok-label", r.Button, "--timeout", fmt.Sprint(int(r.Timeout.Seconds()))), map[int]error{1: ErrCancelled, 5: ErrTimeout})
		}
		if p, err := exec.LookPath("kdialog"); err == nil {
			return run(ctx, exec.CommandContext(ctx, p, "--title", r.Title, "--password", r.Message), map[int]error{1: ErrCancelled})
		}
		return "", ErrUnavailable
	}
}

func run(ctx context.Context, cmd *exec.Cmd, codes map[int]error) (string, error) {
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", ErrTimeout
	}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			if e, ok := codes[ee.ExitCode()]; ok {
				return "", e
			}
		}
		return "", fmt.Errorf("dialog failed: %s", strings.TrimSpace(errb.String()))
	}
	return strings.TrimRight(out.String(), "\r\n"), nil
}
