package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/DeeAjayi/ocluso/internal/audit"
	"github.com/DeeAjayi/ocluso/internal/config"
	"github.com/DeeAjayi/ocluso/internal/keyring"
	"github.com/DeeAjayi/ocluso/internal/policy"
	"github.com/DeeAjayi/ocluso/internal/shiplog"
	"github.com/DeeAjayi/ocluso/internal/store"
)

// Sending the activity log somewhere else (see package shiplog). This and the
// checks of keys are the only network calls ocluso makes by itself, and this
// one only after the user or the company's policy turned it on.

// logTokenName is the receiver's token in the system keychain. It is no key
// of the user's: no list shows it and no command can get it. The value starts
// with the host it is for, so that a changed address never receives it.
const logTokenName = "_ocluso.log-token"

func logQueue() shiplog.Queue { return shiplog.Queue{Dir: filepath.Join(config.Dir(), "ship")} }

// logDest returns where the log goes now, without the token, and who decided.
func logDest(f *store.File) (d *shiplog.Dest, by string) {
	pol, _ := policy.Current()
	to, level := pol.LogTo, pol.LogLevel
	by = "company"
	if to == "" {
		if f == nil || f.Settings.LogTo == nil {
			return nil, ""
		}
		to, level, by = f.Settings.LogTo.URL, f.Settings.LogTo.Level, "you"
	}
	u, err := shiplog.ParseDest(to)
	if err != nil {
		return nil, ""
	}
	if levelSays[level] == "" { // none, or one of a newer ocluso
		level = "names"
	}
	return &shiplog.Dest{URL: u, Level: level}, by
}

// logDestReady adds what sending needs: the token and certificates.
func logDestReady(f *store.File) (*shiplog.Dest, error) {
	d, by := logDest(f)
	if d == nil {
		return nil, nil
	}
	pol, _ := policy.Current()
	ca, err := pol.CA()
	if err != nil {
		return nil, err
	}
	d.CA = ca
	if by == "company" {
		d.Token = pol.LogToken
		return d, nil
	}
	if s := f.Settings.LogTo; s.CAFile != "" {
		b, err := os.ReadFile(s.CAFile)
		if err != nil {
			return nil, err
		}
		if sum(b) != s.CASum {
			return nil, fmt.Errorf("the certificate file %s has changed; if that is right: ocluso log --to %s --ca-file %s", printable(s.CAFile), d.URL, shellQuote(s.CAFile))
		}
		d.CA = append(append(append([]byte{}, d.CA...), '\n'), b...)
	}
	d.Token = logToken(f.Settings.LogTo, d.URL)
	return d, nil
}

func logStore(s *store.LogTo) (keyring.Backend, error) {
	return keyring.OpenNamed(s.Store, s.Service, "")
}

func logToken(s *store.LogTo, u *url.URL) string {
	b, err := logStore(s)
	if err != nil {
		return ""
	}
	v, err := b.Get(logTokenName)
	host, token, ok := strings.Cut(v, " ")
	if err != nil || !ok || host != u.Host {
		return ""
	}
	return token
}

func storedIn(f *store.File) func(string) bool {
	return func(n string) bool { return f != nil && f.Get(n) != nil || brokerHas(n) }
}

// brokerHas knows the keys of a broker that has a keychain of its own.
var brokerHas = func(string) bool { return false }

// ship queues an entry that was just logged. It must never get in the way.
func ship(e audit.Entry) {
	f, _ := store.Load(config.TokensFile())
	d, _ := logDest(f)
	if d == nil {
		return
	}
	if e.Extra && d.Level != "trace" {
		return // people agreed to the other levels before there were such entries
	}
	logQueue().Add(logRecord(e, d.Level, f))
	startSender()
}

// tickSender starts the sender if something is waiting or the daily sign of
// life is due. It runs with every command, so it looks at little.
func tickSender() {
	if _, err := os.Lstat(filepath.Join(config.Dir(), "ship", "state")); err != nil {
		if pol, _ := policy.Current(); pol.LogTo == "" {
			return
		}
	}
	if !logQueue().Due() {
		return
	}
	f, _ := store.Load(config.TokensFile())
	if d, _ := logDest(f); d != nil {
		startSender()
	}
}

// startSender starts the process that sends the queue. It lives on by itself
// for as long as there is something to send.
func startSender() {
	if q := logQueue(); testing.Testing() || q.Sending() || !q.Due() {
		return
	}
	self, err := os.Executable()
	if err != nil {
		return
	}
	// Through a shell that ends at once, so that the sender belongs to the
	// system. As a child it would stay behind as a zombie of an MCP server, or
	// of the user's program where ocluso becomes that program.
	cmd := exec.Command("/bin/sh", "-c", `"$0" _ship </dev/null >/dev/null 2>&1 &`, self)
	cmd.Dir = "/"
	// What it needs, none of the user's keys, and nothing with which one
	// command could spoil it for the others.
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin:/usr/local/bin:/run/current-system/sw/bin"}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "HOME", "USER", "LOGNAME", "TMPDIR", "XDG_CONFIG_HOME", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS", "OCLUSO_HOME",
			"HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy", "ALL_PROXY", "all_proxy":
			cmd.Env = append(cmd.Env, kv)
		default:
			if testEnv(k) {
				cmd.Env = append(cmd.Env, kv)
			}
		}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	_ = cmd.Run()
}

// cmdShip is the sender.
func (a *App) cmdShip() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, 0, 10) // also for reading the system log
	time.Sleep(300 * time.Millisecond)                   // a command's end usually follows its start
	for range 3 {                                        // a line may have come in just as it was about to leave
		if err := a.runSender(ctx, 2*time.Second, a.heartbeat); err != nil || !logQueue().Due() {
			return err
		}
	}
	return nil
}

func (a *App) runSender(ctx context.Context, linger time.Duration, beat func(bool) shiplog.Record) error {
	return logQueue().Run(ctx, func() (*shiplog.Dest, error) {
		f, err := a.load()
		if err != nil {
			return nil, err
		}
		return logDestReady(f)
	}, beat, linger)
}

// signOfLife is a heartbeat's content. At level trace it says which computer
// the device id belongs to.
func signOfLife(level string, f *store.File) (r shiplog.Record) {
	if level == "trace" {
		r = logRecord(audit.Entry{}, level, f)
	}
	r.Version = Version
	return r
}

// heartbeat adds, once a day, how many lines of the last 24 hours were removed
// from the local log, as far as the system's copy can tell.
func (a *App) heartbeat(daily bool) shiplog.Record {
	r := shiplog.Record{Version: Version}
	if f, err := a.load(); err == nil {
		if d, _ := logDest(f); d != nil {
			r = signOfLife(d.Level, f)
		}
	}
	if daily && !audit.TestsOptOut() {
		if sys, err := audit.System(time.Now().Add(-24 * time.Hour)); err == nil {
			if gone, err := audit.Missing(sys); err == nil {
				r.Removed = len(gone)
			}
		}
	}
	return r
}

// logProblem says why activity may be missing at the receiver, or "".
func logProblem() string {
	x, err := logQueue().Check()
	switch {
	case errors.Is(err, shiplog.ErrBusy):
		return "another program keeps the queue for sending activity busy"
	case err != nil:
		return "activity can't be queued for sending: " + err.Error()
	case x.Dropped > 0:
		return fmt.Sprintf("%s could not be sent in time and was given up", plural(int(x.Dropped), "log entry"))
	}
	return ""
}

// logRequired refuses keys if the company insists that activity is sent.
func logRequired() error {
	pol, _ := policy.Current()
	if pol.LogRequired != "block" {
		return nil
	}
	if why := logProblem(); why != "" {
		return fmt.Errorf("no key was used, because %s. To try again: ocluso log --to --send%s", why, pol.Ask())
	}
	return nil
}

// levelSays tells in short what each level sends.
var levelSays = map[string]string{
	"names": "time, key name, who, result",
	"full":  "time, key name, who, result, program, folder",
	"trace": "time, key name, who, result, program, folder, user name, computer name, AI session, where a key went, why one was refused, key fingerprints",
}

func (a *App) cmdLogTo(p *args) error {
	to := p.str("to")
	if to == "" && len(p.pos) == 1 {
		to = p.pos[0]
	} else if len(p.pos) > 0 {
		return usagef("usage: ocluso log --to [URL | off]")
	}
	for _, o := range []string{"since", "token", "agents", "event", "limit", "follow", "verify", "session", "id", "leaked"} {
		if p.has(o) {
			return usagef("--%s does not go with --to", o)
		}
	}
	level := p.str("level")
	if level != "" && levelSays[level] == "" {
		return usagef("--level is names, full or trace")
	}
	f, err := a.load()
	if err != nil {
		return err
	}
	d, by := logDest(f)
	switch {
	case p.has("preview"):
		if level == "" {
			level = "names"
			if d != nil {
				level = d.Level
			}
		}
		return a.previewLog(f, level)
	case p.has("send"):
		if d == nil {
			return errors.New("the log is not sent anywhere")
		}
		if err := logQueue().Beat(); err != nil {
			return err
		}
		if a.stdinTTY() {
			a.eprintf("Sending, and comparing the log with the system's copy. That can take a minute...\n")
		}
		if err := a.runSender(context.Background(), 0, a.heartbeat); err != nil && !errors.Is(err, shiplog.ErrBusy) {
			return err
		}
		return a.logToStatus(p, d, by)
	case to == "" && level == "":
		return a.logToStatus(p, d, by)
	}
	if err := a.refuseAgent("changing where the log goes"); err != nil {
		return err
	}
	if by == "company" {
		pol, _ := policy.Current()
		return errors.New("where the log goes can't be changed here" + pol.Ask())
	}
	if to == "off" {
		return a.logToOff(f, d)
	}
	if to == "" {
		if d == nil {
			return usagef("--level goes with an address: ocluso log --to URL --level full")
		}
		to = d.URL.String()
	}
	return a.logToOn(p, f.Settings.LogTo, d, to, firstNonEmpty(level, "names"))
}

func (a *App) logToOn(p *args, old *store.LogTo, before *shiplog.Dest, to, level string) error {
	u, err := shiplog.ParseDest(to)
	if err != nil {
		return usagef("%v", err)
	}
	s := &store.LogTo{URL: u.String(), Level: level, Store: keyring.PlatformDefault(), Service: config.KeychainService()}
	if c := p.str("ca-file"); c != "" {
		abs, err := filepath.Abs(c)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(abs)
		if err != nil {
			return err
		}
		s.CAFile, s.CASum = abs, sum(b)
	} else if old != nil && old.URL == s.URL {
		s.CAFile, s.CASum, s.Store, s.Service = old.CAFile, old.CASum, old.Store, old.Service
	}
	what := "the time, the key's name, who used it (you or which AI agent) and whether it worked"
	if level != "names" {
		what += ", and the program, the folder and how long it took"
	}
	if level == "trace" {
		what += ".\nLevel trace also sends who and where you are: your user name, this computer's name, the id of the AI agent's conversation, the MCP app, the repository or host a key went to, " +
			"why one was refused, and a fingerprint of each key (SHA-256, or the AWS access key id), so that a leaked key can be traced back to this computer"
	}
	a.printf("From now on, ocluso sends every use of a key to %s: %s.\nNever a key itself. See exactly what: ocluso log --to --preview --level %s\n", u.Host, what, level)
	if !p.has("yes") {
		if !a.stdinTTY() {
			return errors.New("nothing changed: re-run with --yes")
		}
		if !a.confirm("Switch it on?") {
			return errors.New("aborted; nothing changed")
		}
	}
	token := ""
	switch {
	case u.Scheme == "syslog+tls":
	case p.has("stdin"), a.stdinTTY() && logToken(s, u) == "" && a.confirm("Does "+u.Host+" want a token?"):
		if token, err = a.readValue(p, "the token for "+u.Host, nil); err == nil {
			err = validateValue(token)
		}
		if err != nil {
			return err
		}
	default:
		token = logToken(s, u) // the one from last time
	}
	if strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return errors.New("that can't be a token")
	}
	// Try it before relying on it.
	try := &shiplog.Dest{URL: u, Level: level, Token: token}
	pol, _ := policy.Current()
	if try.CA, err = pol.CA(); err != nil {
		return err
	}
	if s.CAFile != "" {
		b, err := os.ReadFile(s.CAFile)
		if err != nil {
			return err
		}
		if sum(b) != s.CASum {
			return fmt.Errorf("the certificate file %s has changed; if that is right, add --ca-file %s", printable(s.CAFile), shellQuote(s.CAFile))
		}
		try.CA = append(append(append([]byte{}, try.CA...), '\n'), b...)
	}
	x, err := logQueue().Info()
	if err != nil {
		return err
	}
	test, _ := json.Marshal(shiplog.Record{Device: x.Device, Time: a.Now().UTC(), Event: "test", Version: Version})
	if err := try.Send(context.Background(), [][]byte{test}); err != nil {
		return fmt.Errorf("not switched on: %w", err)
	}
	if before != nil && before.URL.Host != u.Host {
		if err := a.tellOff(); err != nil {
			a.eprintf("%s could not be told that it gets nothing more: %v\n", before.URL.Host, err)
		}
	}
	b, err := logStore(s)
	if err != nil {
		return err
	}
	if token != "" {
		if err := b.Set(logTokenName, u.Host+" "+token); err != nil {
			return err
		}
	}
	if err := a.update(func(f *store.File) error { f.Settings.LogTo = s; return nil }); err != nil {
		return err
	}
	logQueue().Beat()
	a.audit(audit.Entry{Event: "log-to", Via: "cli", Result: "on: " + u.String() + " (" + level + ")"})
	x, _ = logQueue().Info()
	a.printf("On. This device is %s there. Switch it off: ocluso log --to off\n", x.Device)
	return nil
}

// tellOff tells the receiver that it gets nothing more: that is an event too.
func (a *App) tellOff() error {
	a.audit(audit.Entry{Event: "log-to", Via: "cli", Result: "off"})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := a.runSender(ctx, 0, nil)
	for i := 0; errors.Is(err, shiplog.ErrBusy) && i < 40; i++ { // the sender is at it already
		time.Sleep(100 * time.Millisecond)
		err = a.runSender(ctx, 0, nil)
	}
	return err
}

func (a *App) logToOff(f *store.File, d *shiplog.Dest) error {
	if d == nil {
		a.printf("The log is not sent anywhere.\n")
		return nil
	}
	err := a.tellOff()
	if err := a.update(func(f *store.File) error { f.Settings.LogTo = nil; return nil }); err != nil {
		return err
	}
	if b, err := logStore(f.Settings.LogTo); err == nil {
		b.Delete(logTokenName)
	}
	logQueue().Clear()
	a.printf("Off. Nothing more is sent to %s.\n", d.URL.Host)
	if err != nil {
		a.printf("It could not be told (%v), so the last entries may be missing there.\n", err)
	}
	return nil
}

func (a *App) logToStatus(p *args, d *shiplog.Dest, by string) error {
	x, err := logQueue().Info()
	if err != nil {
		return err
	}
	if p.has("json") {
		to, level := "", ""
		if d != nil {
			to, level = d.URL.String(), d.Level
		}
		return json.NewEncoder(a.Stdout).Encode(struct {
			On    bool   `json:"on"`
			To    string `json:"to"`
			Level string `json:"level"`
			By    string `json:"by"`
			shiplog.Info
		}{d != nil, to, level, by, x})
	}
	if d == nil {
		a.printf("The activity log stays on this machine. To send it somewhere too: ocluso log --to https://logs.example.com/ocluso\n")
		return nil
	}
	who := "you switched it on"
	if by == "company" {
		who = "set by your company's policy"
	}
	a.printf("Your activity is sent to %s (%s).\n", d.URL, who)
	a.printf("  what           %s. See it: ocluso log --to --preview\n", "level "+d.Level+": "+levelSays[d.Level])
	a.printf("  this device    %s\n", firstNonEmpty(x.Device, "no id yet"))
	last := "never"
	if x.OK != nil {
		last = x.OK.Local().Format("2 Jan 2006 15:04")
	}
	a.printf("  last success   %s\n  waiting        %s\n", last, plural(int(x.Backlog), "entry"))
	if x.Dropped > 0 {
		a.printf("  given up       %s, because the queue was full\n", plural(int(x.Dropped), "entry"))
	}
	if x.Error != "" {
		a.printf("  problem        %s. It is tried again by itself; now: ocluso log --to --send\n", printable(x.Error))
	}
	return nil
}

// previewLog prints lines exactly as they would be sent.
func (a *App) previewLog(f *store.File, level string) error {
	es, err := audit.Read(audit.Filter{Limit: 10})
	if err != nil {
		return err
	}
	x, err := logQueue().Info()
	if err != nil {
		return err
	}
	enc := json.NewEncoder(a.Stdout)
	for i, e := range es {
		if e.Extra && level != "trace" {
			continue
		}
		r := logRecord(e, level, f)
		r.Device, r.Seq = firstNonEmpty(x.Device, "random-id"), x.Seq+int64(i)+1
		if err := enc.Encode(r); err != nil {
			return err
		}
	}
	beat := signOfLife(level, f)
	beat.Device, beat.Seq, beat.Time, beat.Event = firstNonEmpty(x.Device, "random-id"), x.Seq+int64(len(es))+1, a.Now().UTC(), "heartbeat"
	return enc.Encode(beat)
}

// logTo reports on sending, for doctor.
func (d *doctor) logTo() {
	to, by := logDest(d.f)
	if to == nil {
		return
	}
	title := "Activity sent to " + to.URL.Host
	x, err := logQueue().Check()
	_, setup := logDestReady(d.f)
	who := "you switched it on"
	if by == "company" {
		who = "by your company's policy"
	}
	fix := "ocluso log --to --send"
	switch {
	case err != nil:
		d.warn("log-to", title, "it can't be queued: "+err.Error(), "check the folder "+d.path(filepath.Join(config.Dir(), "ship")))
	case x.Dropped > 0:
		d.warn("log-to", title, logProblem(), fix)
	case setup != nil:
		d.warn("log-to", title, "nothing can be sent: "+printable(setup.Error()), "ocluso log --to")
	case x.Oldest != nil && time.Since(*x.Oldest) > 24*time.Hour:
		d.warn("log-to", title, "entries have been waiting for more than a day: "+printable(firstNonEmpty(x.Error, "no error so far")), fix)
	default:
		d.ok("log-to", title, fmt.Sprintf("%s, level %s (%s); %s waiting", who, to.Level, levelSays[to.Level], plural(int(x.Backlog), "entry")))
	}
}
