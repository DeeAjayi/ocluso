package cli

import (
	"bufio"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/DeeAjayi/ocluso/internal/audit"
	"github.com/DeeAjayi/ocluso/internal/awsprofile"
	"github.com/DeeAjayi/ocluso/internal/clip"
	"github.com/DeeAjayi/ocluso/internal/config"
	"github.com/DeeAjayi/ocluso/internal/project"
	"github.com/DeeAjayi/ocluso/internal/runner"
	"github.com/DeeAjayi/ocluso/internal/store"
)

func selfPath() (string, error) {
	if p := os.Getenv("OCLUSO_BIN"); p != "" {
		return p, nil
	}
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	// Prefer the stable path on PATH (e.g. ~/.local/bin/ocluso symlink).
	if lp, err := exec.LookPath("ocluso"); err == nil {
		if r, err := filepath.EvalSymlinks(lp); err == nil && r == p {
			if abs, err := filepath.Abs(lp); err == nil {
				return abs, nil
			}
		}
	}
	return stablePath(p), nil
}

// stablePath turns Homebrew's versioned path, which an upgrade deletes, into
// the one that stays: …/Cellar/ocluso/0.1.0/bin/ocluso -> …/bin/ocluso.
func stablePath(p string) string {
	prefix, rest, ok := strings.Cut(p, "/Cellar/")
	if !ok {
		return p
	}
	link := filepath.Join(prefix, "bin", filepath.Base(rest))
	if r, err := filepath.EvalSymlinks(link); err == nil && r == p {
		return link
	}
	return p
}

func (a *App) cmdRun(in []string) (int, error) {
	p, err := parse(in, []spec{{"token", "t", kMulti}, {"env", "e", kMulti}, {"no-mask", "", kBool}, {"pty", "", kString}, {"no-project", "", kBool}}, true)
	if err != nil {
		return exitUsage, err
	}
	argv := p.after
	if len(p.pos) > 0 {
		argv = append(p.pos, argv...)
	}
	if len(argv) == 0 {
		return exitUsage, usagef("usage: ocluso run [-t NAME]... -- COMMAND [ARGS...]")
	}
	if p.has("no-mask") {
		if err := a.refuseAgent("--no-mask"); err != nil {
			return exitErr, err
		}
		if !a.stdinTTY() {
			return exitErr, errors.New("--no-mask is only allowed in an interactive terminal")
		}
	}
	f, err := a.load()
	if err != nil {
		return exitErr, err
	}
	names := p.multi("token")
	aliases := map[string]string{}
	// -e VAR=SECRET: inject SECRET as $VAR for this run only.
	for _, m := range p.multi("env") {
		v, tok, ok := strings.Cut(m, "=")
		if !ok || !store.ValidEnvName(v) || tok == "" {
			return exitUsage, usagef("-e expects ENV_VAR=SECRET, e.g. -e GH_TOKEN=github-work (got %q)", m)
		}
		aliases[v] = tok
		names = append(names, tok)
	}
	explicit := len(names) > 0
	var sel selection
	if explicit {
		sel = applyUses(f, ".", filepath.Base(argv[0]), names, aliases, true, false)
		names, aliases = sel.names, sel.aliases
	} else {
		var gate projectGate
		if !p.has("no-project") {
			if gate, err = a.lookupProject("."); err != nil {
				return exitErr, err
			}
		}
		// Only a declaration the user approved on this machine is honoured.
		proj := gate.trusted()
		names, aliases = implicitTokens(f, proj, argv[0])
		if proj != nil && !proj.AppliesTo(filepath.Base(argv[0])) {
			// explicit `run` in a project injects everything it declares
			names = append(names, proj.TokenNames()...)
			aliases = proj.Env
		}
		sel = applyUses(f, ".", filepath.Base(argv[0]), names, aliases, false, true)
		names, aliases = sel.names, sel.aliases
		if gate.blocked() {
			a.denyProject(gate, "run", strings.Join(argv, " "), "")
			if len(names) == 0 {
				return exitErr, exitError{exitErr, "ocluso: nothing to inject, so the command was not run (pass -t NAME to choose tokens yourself)"}
			}
		}
		if len(names) == 0 {
			return exitUsage, usagef("no tokens selected: pass -t NAME, bind tokens to %s (ocluso edit NAME --for %s), or declare them in %s",
				filepath.Base(argv[0]), filepath.Base(argv[0]), project.FileName)
		}
	}
	r, err := a.resolveTokens(f, names, aliases, true, filepath.Base(argv[0]))
	if err == nil {
		err = sel.enforce(r)
	}
	if err != nil {
		return exitErr, err
	}
	pty := p.str("pty")
	if pty == "" {
		pty = "auto"
	}
	id, start := audit.NewID(), time.Now()
	res := ""
	if p.has("no-mask") {
		res = "unmasked (interactive)"
	}
	a.audit(audit.Entry{ID: id, Event: "access", Via: "run", Tokens: r.names, Command: strings.Join(argv, " "), Result: res}, r.secrets...)
	var hidden atomic.Int64
	code, err := runner.Run(argv, runner.Options{Hidden: &hidden, Env: r.env, Secrets: r.secrets, Mask: !p.has("no-mask"),
		PTY: pty, ExcludePathDir: config.ShimDir(), Stdin: a.Stdin, Stdout: a.Stdout, Stderr: a.Stderr})
	a.audit(audit.Entry{ID: id, Event: "end", Via: "run", Tokens: r.names, Command: strings.Join(argv, " "),
		Result: fmt.Sprintf("exit %d", code), DurationMS: time.Since(start).Milliseconds(), Hidden: hidden.Load()}, r.secrets...)
	return code, err
}

// cmdShimExec is invoked by a shim: inject bound/project tokens, or exec directly.
func (a *App) cmdShimExec(in []string) (int, error) {
	if len(in) == 0 {
		return exitUsage, usagef("shim-exec needs a command")
	}
	cmd := in[0]
	if os.Getenv(awsprofile.NoInjectEnv) != "" {
		return runner.Run(in, runner.Options{ExcludePathDir: config.ShimDir(), PTY: "auto", Stdin: a.Stdin, Stdout: a.Stdout, Stderr: a.Stderr})
	}
	f, err := a.load()
	if err != nil {
		a.eprintf("ocluso: warning: %v\n", err)
		f = nil
	}
	var names []string
	var sel selection
	aliases := map[string]string{}
	if f != nil {
		gate, perr := a.lookupProject(".")
		if perr != nil {
			a.eprintf("ocluso: warning: %v\n", perr)
		}
		// Tokens the user bound to this command are always injected; what the
		// repository's file asks for is injected only once the user trusts it.
		names, aliases = implicitTokens(f, gate.trusted(), cmd)
		sel = applyUses(f, ".", filepath.Base(cmd), names, aliases, false, false)
		names, aliases = sel.names, sel.aliases
		if gate.blocked() && gate.proj.AppliesTo(filepath.Base(cmd)) {
			a.denyProject(gate, "shim", strings.Join(in, " "), "")
		}
	}
	opts := runner.Options{ExcludePathDir: config.ShimDir(), PTY: "auto", Stdin: a.Stdin, Stdout: a.Stdout, Stderr: a.Stderr}
	var injected []string
	if len(names) > 0 {
		r, err := a.resolveTokens(f, names, aliases, false, filepath.Base(cmd))
		if e := sel.enforce(r); e != nil {
			return exitErr, e
		}
		if err != nil {
			a.eprintf("ocluso: warning: %v\n", err)
		} else if len(r.names) > 0 {
			opts.Env, opts.Secrets, opts.Mask = r.env, r.secrets, true
			injected = r.names
		}
	}
	if len(injected) == 0 {
		return runner.Run(in, opts) // nothing injected: plain exec, nothing to audit
	}
	id, start := audit.NewID(), time.Now()
	a.audit(audit.Entry{ID: id, Event: "access", Via: "shim", Tokens: injected, Command: strings.Join(in, " ")}, opts.Secrets...)
	var hidden atomic.Int64
	opts.Hidden = &hidden
	code, err := runner.Run(in, opts)
	a.audit(audit.Entry{ID: id, Event: "end", Via: "shim", Tokens: injected, Command: strings.Join(in, " "),
		Result: fmt.Sprintf("exit %d", code), DurationMS: time.Since(start).Milliseconds(), Hidden: hidden.Load()}, opts.Secrets...)
	return code, err
}

func (a *App) cmdCopy(in []string) error {
	if err := a.refuseAgent("copying a value to the clipboard"); err != nil {
		return err
	}
	p, err := parse(in, []spec{{"clear-after", "", kString}}, false)
	if err != nil {
		return err
	}
	if len(p.pos) != 1 {
		return usagef("usage: ocluso copy NAME [--clear-after 30s]")
	}
	if !a.stdinTTY() {
		return errors.New("copy is interactive-only (run it from a terminal)")
	}
	after := 30 * time.Second
	if s := p.str("clear-after"); s != "" {
		d, err := time.ParseDuration(s)
		if err != nil || d < time.Second || d > 10*time.Minute {
			return usagef("--clear-after must be between 1s and 10m")
		}
		after = d
	}
	f, err := a.load()
	if err != nil {
		return err
	}
	t := f.Get(p.pos[0])
	if t == nil {
		return fmt.Errorf("unknown token %s", p.pos[0])
	}
	kr, err := a.keyring()
	if err != nil {
		return err
	}
	if t.AWSProfile != "" {
		return fmt.Errorf("%s has no stored value to copy", t.Name)
	}
	v, err := kr.Get(t.Name)
	if err != nil {
		return err
	}
	if err := clip.Set(v); err != nil {
		return err
	}
	_ = clip.WriteMarker(config.ClipboardMarker(), t.Name, a.Now().Add(after))
	if err := spawnClearer(v, after); err != nil {
		a.eprintf("ocluso: warning: could not schedule clipboard clearing: %v\n", err)
	}
	a.audit(audit.Entry{Event: "copy", Via: "cli", Tokens: []string{t.Name}, Result: "clipboard, clears in " + after.String()})
	a.printf("Copied %s to the clipboard; it will be cleared in %s.\n", t.Name, after)
	return nil
}

// cmdAuditCopy lets the GUI record its own copy-to-clipboard events.
func (a *App) cmdAuditCopy(in []string) error {
	if len(in) != 1 {
		return usagef("usage: ocluso _audit-copy NAME")
	}
	a.audit(audit.Entry{Event: "copy", Via: "gui", Tokens: []string{in[0]}, Result: "clipboard, clears in 30s"})
	return nil
}

// spawnClearer starts a detached process that clears the clipboard later if
// it still holds our value. It receives only a SHA-256 digest, via stdin.
func spawnClearer(value string, after time.Duration) error {
	self, err := selfPath()
	if err != nil {
		return err
	}
	d := clip.Digest(value)
	cmd := exec.Command(self, "_clipclear", after.String())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin = strings.NewReader(fmt.Sprintf("%x\n", d[:]))
	cmd.Stdout, cmd.Stderr = nil, nil
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func (a *App) cmdClipClear(in []string) error {
	if len(in) != 1 {
		return nil
	}
	d, err := time.ParseDuration(in[0])
	if err != nil {
		return err
	}
	line, _ := bufio.NewReader(io.LimitReader(a.Stdin, 200)).ReadString('\n')
	var digest [32]byte
	b, err := hex.DecodeString(strings.TrimSpace(line))
	if err != nil || len(b) != 32 {
		return errors.New("bad digest")
	}
	copy(digest[:], b)
	// Wait on the wall clock, like the marker: a plain Sleep pauses while the
	// machine is asleep, so the marker would expire before the clipboard clears.
	for until := time.Now().Round(0).Add(d); ; {
		left := until.Sub(time.Now().Round(0))
		if left <= 0 {
			break
		}
		time.Sleep(min(left, 500*time.Millisecond))
	}
	cleared, err := clip.ClearIfUnchanged(digest)
	if cleared && err == nil {
		// Otherwise the marker may belong to a newer copy; it expires by itself.
		os.Remove(config.ClipboardMarker())
	}
	return err
}

func (a *App) refuseReveal(cmd string) error {
	a.audit(audit.Entry{Event: "denied", Via: "cli", Command: cmdline(), Result: "no command prints values"})
	return exitError{exitErr, fmt.Sprintf(`ocluso never prints token values (%q is not a command, on purpose).
  • To use a token:      ocluso run -t NAME -- <command>
  • To paste it somewhere (humans, interactive terminal): ocluso copy NAME   (auto-clears)
  • To see metadata:     ocluso list`, cmd)}
}
