// Package cli implements the tokenward command line.
package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/oladipupo/tokenward/internal/agent"
	"github.com/oladipupo/tokenward/internal/audit"
	"github.com/oladipupo/tokenward/internal/awsprofile"
	"github.com/oladipupo/tokenward/internal/config"
	"github.com/oladipupo/tokenward/internal/keyring"
	"github.com/oladipupo/tokenward/internal/project"
	"github.com/oladipupo/tokenward/internal/redact"
	"github.com/oladipupo/tokenward/internal/runner"
	"github.com/oladipupo/tokenward/internal/store"
	"golang.org/x/term"
)

// Version is set at build time.
var Version = "0.1.0"

// App holds process-wide state; tests construct it directly.
type App struct {
	Stdin          *os.File
	Stdout, Stderr io.Writer
	Now            func() time.Time
	HTTP           *http.Client
	Agent          bool
	AgentName      string
	Client         string // what an MCP client calls itself, for the audit log
	kr             *keyring.Router
}

// NewApp builds an App from the real environment.
func NewApp() *App {
	a := &App{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Now: time.Now,
		HTTP: &http.Client{Timeout: 20 * time.Second}}
	a.Agent, a.AgentName = agent.Detect()
	audit.SetPath(filepath.Join(config.Dir(), "audit.log"))
	return a
}

// actor is who is acting: "human" or the detected agent.
func (a *App) actor() string {
	if a.Agent {
		return a.AgentName
	}
	return "human"
}

// audit records an event (never a value; commands are masked).
func (a *App) audit(e audit.Entry, secrets ...redact.Secret) {
	if e.Actor == "" {
		e.Actor = a.actor()
	}
	if e.Via == "mcp" {
		e.Client = a.Client
	}
	audit.Log(e, secrets...)
}

func cmdline() string { return strings.Join(os.Args, " ") }

// Exit codes.
const (
	exitOK    = 0
	exitErr   = 1
	exitUsage = 64
)

type usageError struct{ msg string }

func (u usageError) Error() string { return u.msg }

func usagef(f string, a ...any) error { return usageError{fmt.Sprintf(f, a...)} }

// exitError carries a specific exit code.
type exitError struct {
	code int
	msg  string
}

func (e exitError) Error() string { return e.msg }

// keyring returns a router that sends each token to the store holding it.
func (a *App) keyring() (*keyring.Router, error) {
	if a.kr != nil {
		return a.kr, nil
	}
	f, err := a.load()
	if err != nil {
		return nil, err
	}
	legacy := keyring.PlatformDefault()
	newName := f.Settings.Backend
	if newName == "" {
		newName = legacy
	}
	byToken := map[string]string{}
	for _, t := range f.Tokens {
		byToken[t.Name] = t.Store
	}
	vault := f.Settings.OPVault
	a.kr = keyring.NewRouter(newName, legacy, byToken, func(name string) (keyring.Backend, error) {
		return keyring.OpenNamed(name, config.KeychainService(), vault)
	})
	return a.kr, nil
}

func (a *App) load() (*store.File, error) { return store.Load(config.TokensFile()) }

func (a *App) update(fn func(*store.File) error) error {
	if err := config.EnsureDir(); err != nil {
		return err
	}
	return store.Update(config.TokensFile(), fn)
}

func (a *App) printf(f string, args ...any)  { fmt.Fprintf(a.Stdout, f, args...) }
func (a *App) eprintf(f string, args ...any) { fmt.Fprintf(a.Stderr, f, args...) }

func (a *App) stdinTTY() bool { return a.Stdin != nil && term.IsTerminal(int(a.Stdin.Fd())) }

func (a *App) refuseAgent(what string) error {
	if a.Agent {
		a.audit(audit.Entry{Event: "denied", Via: "cli", Command: cmdline(), Result: what + " is not available to agents"})
		return exitError{exitErr, fmt.Sprintf("tokenward: %s is not available to AI agents (detected: %s). Ask the user to run it.\n\n%s", what, a.AgentName, agent.HowTo)}
	}
	return nil
}

// barred returns why the current agent may not use t, or "" if it may.
func (a *App) barred(t *store.Token) string {
	switch {
	case !a.Agent || t.AllowsAgent(a.AgentName):
		return ""
	case len(t.AgentsAllowed) == 0:
		return "off-limits to agents"
	}
	return "not allowed for " + a.AgentName
}

// --- argument parsing --------------------------------------------------------

type kind int

const (
	kBool kind = iota
	kString
	kMulti // repeatable; comma-separated values are split
	kOpt   // bool that may carry =value
)

type spec struct {
	long, short string
	k           kind
}

type args struct {
	pos   []string
	vals  map[string][]string
	set   map[string]bool
	after []string // after "--" (or after first positional when stopAtPos)
}

func (p *args) str(name string) string {
	if v := p.vals[name]; len(v) > 0 {
		return v[len(v)-1]
	}
	return ""
}
func (p *args) multi(name string) []string { return p.vals[name] }
func (p *args) has(name string) bool       { return p.set[name] }

func parse(in []string, specs []spec, stopAtPos bool) (*args, error) {
	p := &args{vals: map[string][]string{}, set: map[string]bool{}}
	find := func(name string) *spec {
		for i := range specs {
			if specs[i].long == name || (specs[i].short != "" && specs[i].short == name) {
				return &specs[i]
			}
		}
		return nil
	}
	for i := 0; i < len(in); i++ {
		a := in[i]
		if a == "--" {
			p.after = append(p.after, in[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			if stopAtPos {
				p.after = append(p.after, in[i:]...)
				break
			}
			p.pos = append(p.pos, a)
			continue
		}
		name := strings.TrimLeft(a, "-")
		val, hasVal := "", false
		if k, v, ok := strings.Cut(name, "="); ok {
			name, val, hasVal = k, v, true
		}
		s := find(name)
		if s == nil {
			return nil, usagef("unknown option %s", a)
		}
		p.set[s.long] = true
		switch s.k {
		case kBool:
			if hasVal {
				return nil, usagef("option --%s takes no value", s.long)
			}
		case kOpt:
			if hasVal {
				p.vals[s.long] = append(p.vals[s.long], val)
			}
		case kString, kMulti:
			if !hasVal {
				if i+1 >= len(in) {
					return nil, usagef("option --%s needs a value", s.long)
				}
				i++
				val = in[i]
			}
			if s.k == kMulti {
				for _, v := range strings.Split(val, ",") {
					if v = strings.TrimSpace(v); v != "" {
						p.vals[s.long] = append(p.vals[s.long], v)
					}
				}
				if val == "" {
					p.vals[s.long] = append(p.vals[s.long], "")
				}
			} else {
				p.vals[s.long] = append(p.vals[s.long], val)
			}
		}
	}
	return p, nil
}

// --- time/duration parsing ---------------------------------------------------

// parseDays parses "90d", "12w", "6m" (months = 30d), "1y" or a bare number of days.
func parseDays(s string) (int, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" || s == "0" || s == "never" || s == "off" {
		return 0, nil
	}
	mult := 1
	switch {
	case strings.HasSuffix(s, "d"):
		s = s[:len(s)-1]
	case strings.HasSuffix(s, "w"):
		s, mult = s[:len(s)-1], 7
	case strings.HasSuffix(s, "m"):
		s, mult = s[:len(s)-1], 30
	case strings.HasSuffix(s, "y"):
		s, mult = s[:len(s)-1], 365
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("bad duration %q (use e.g. 90d, 12w, 6m, 1y)", s)
	}
	return n * mult, nil
}

// parseExpiry parses an absolute date/time or a relative "30d".
func parseExpiry(s string, now time.Time) (*time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "never" || s == "none" {
		return nil, nil
	}
	for _, l := range []string{"2006-01-02", time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(l, s, time.Local); err == nil {
			return &t, nil
		}
	}
	d, err := parseDays(s)
	if err != nil {
		return nil, fmt.Errorf("bad expiry %q (use YYYY-MM-DD, RFC3339 or e.g. 30d)", s)
	}
	t := now.Add(time.Duration(d) * 24 * time.Hour)
	return &t, nil
}

// --- reading values ----------------------------------------------------------

// readValue obtains a token value without echoing it. Order: --from-env,
// piped stdin, interactive hidden prompt on the terminal.
func (a *App) readValue(p *args, name string, envNames []string) (string, error) {
	if p.has("from-env") {
		v := p.str("from-env")
		if v == "" && len(envNames) > 0 {
			v = envNames[0]
		}
		if v == "" {
			v = name
		}
		val := os.Getenv(v)
		if val == "" {
			return "", fmt.Errorf("$%s is empty or not exported in this shell", v)
		}
		return val, nil
	}
	if p.has("stdin") || !a.stdinTTY() {
		b, err := io.ReadAll(io.LimitReader(a.Stdin, 1<<20))
		if err != nil {
			return "", err
		}
		return strings.TrimRight(string(b), "\r\n"), nil
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return "", errors.New("no terminal to prompt on; pipe the value in or use --from-env")
	}
	defer tty.Close()
	fmt.Fprintf(tty, "Value for %s (input hidden, paste then Enter): ", name)
	b, err := term.ReadPassword(int(tty.Fd()))
	fmt.Fprintln(tty)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

func validateValue(v string) error {
	if v == "" {
		return errors.New("empty value")
	}
	if strings.ContainsAny(v, "\n\r\x00") {
		return errors.New("value contains a newline or NUL byte")
	}
	return nil
}

// confirm asks y/N on the terminal.
func (a *App) confirm(q string) bool {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer tty.Close()
	fmt.Fprintf(tty, "%s [y/N] ", q)
	line, _ := bufio.NewReader(tty).ReadString('\n')
	line = strings.ToLower(strings.TrimSpace(line))
	return line == "y" || line == "yes"
}

// --- token resolution for run/shims -------------------------------------------

type resolved struct {
	env     map[string]string
	secrets []redact.Secret
	names   []string
}

// resolveTokens loads values for names (explicit=true: errors are fatal).
// cmd (basename of the program, "" if unknown) selects per-command env names.
func (a *App) resolveTokens(f *store.File, names []string, aliases map[string]string, explicit bool, cmd string) (*resolved, error) {
	r := &resolved{env: map[string]string{}}
	kr, err := a.keyring()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	values := map[string]string{}
	awsSet := "" // who provides AWS credentials: "keys" or "profile"
	for _, n := range names {
		if seen[n] {
			continue
		}
		seen[n] = true
		t := f.Get(n)
		if t == nil {
			t = f.ByEnv(n) // allow referring to a token by its env var name
		}
		if t == nil {
			msg := fmt.Sprintf("unknown token %q (see `tokenward list`; the user can add it with `tokenward add %s`)", n, n)
			if explicit {
				return nil, errors.New(msg)
			}
			a.eprintf("tokenward: warning: %s\n", msg)
			continue
		}
		if why := a.barred(t); why != "" {
			msg := fmt.Sprintf("token %s is marked off-limits to AI agents; ask the user to run this command", t.Name)
			if len(t.AgentsAllowed) > 0 {
				msg = fmt.Sprintf("token %s is %s; ask the user to run this command", t.Name, why)
			}
			a.audit(audit.Entry{Event: "denied", Via: "cli", Tokens: []string{t.Name}, Command: cmdline(), Result: why})
			if explicit {
				return nil, errors.New(msg)
			}
			a.eprintf("tokenward: %s (not injected)\n", msg)
			continue
		}
		// AWS credentials are a set. Never mix two sets, and let a choice made
		// for this command (an outer run, AWS_PROFILE) win over a binding.
		names := t.EnvFor(cmd)
		for e, n := range aliases {
			if n == t.Name || f.ByEnv(n) == t {
				names = append(names, e)
			}
		}
		if awsNames(names) || t.AWSProfile != "" {
			problem := ""
			switch {
			case !explicit && awsprofile.Chosen():
				problem = "the environment already chooses AWS credentials"
			case t.AWSProfile != "" && awsSet != "", awsSet == "profile":
				problem = "another token already provides AWS credentials; choose one"
			case t.AWSProfile != "" && len(names) > len(t.EnvFor(cmd)):
				problem = "an AWS profile can't be given another variable name"
			}
			if problem != "" {
				if explicit {
					return nil, fmt.Errorf("%s: %s", t.Name, problem)
				}
				a.eprintf("tokenward: %s not injected: %s\n", t.Name, problem)
				continue
			}
			awsSet = "keys"
		}
		if t.AWSProfile != "" {
			awsSet = "profile"
			c, err := a.awsCreds(t)
			if err != nil {
				if explicit {
					return nil, err
				}
				a.eprintf("tokenward: warning: %s not injected: %v\n", t.Name, err)
				continue
			}
			for k, v := range c.Env() {
				r.env[k] = v
			}
			r.secrets = append(r.secrets, redact.Secret{Name: t.Name, Value: c.SecretAccessKey})
			if c.SessionToken != "" {
				r.secrets = append(r.secrets, redact.Secret{Name: t.Name, Value: c.SessionToken})
			}
			r.names = append(r.names, t.Name)
			continue
		}
		v, err := kr.Get(t.Name)
		if err != nil {
			msg := fmt.Sprintf("cannot read %s from %s: %v", t.Name, kr.Description(), err)
			if explicit {
				return nil, errors.New(msg)
			}
			a.eprintf("tokenward: warning: %s\n", msg)
			continue
		}
		values[t.Name] = v
		for _, e := range t.EnvFor(cmd) {
			r.env[e] = v
		}
		r.secrets = append(r.secrets, redact.Secret{Name: t.Name, Value: v})
		r.names = append(r.names, t.Name)
	}
	for envName, tokName := range aliases {
		t := f.Get(tokName)
		if t == nil {
			continue
		}
		if v, ok := values[t.Name]; ok {
			r.env[envName] = v
		}
	}
	if awsSet == "keys" && r.env["AWS_ACCESS_KEY_ID"] != "" && r.env["AWS_SECRET_ACCESS_KEY"] != "" && r.env["AWS_SESSION_TOKEN"] == "" {
		r.env["AWS_SESSION_TOKEN"] = runner.Unset // it would belong to other credentials
	}
	return r, nil
}

// implicitTokens returns tokens bound to cmd plus those the project declares.
func implicitTokens(f *store.File, proj *project.Project, cmd string) ([]string, map[string]string) {
	var names []string
	base := filepath.Base(cmd)
	for _, t := range f.Tokens {
		for _, c := range t.Commands {
			if c == base {
				names = append(names, t.Name)
			}
		}
	}
	aliases := map[string]string{}
	if proj != nil && proj.AppliesTo(base) {
		names = append(names, proj.Tokens...)
		for k, v := range proj.Env {
			aliases[k] = v
			names = append(names, v)
		}
	}
	sort.Strings(names)
	return names, aliases
}

func fmtDate(t *time.Time) string {
	if t == nil || t.IsZero() {
		return "-"
	}
	return t.Local().Format("2006-01-02")
}

func ago(t time.Time, now time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}
