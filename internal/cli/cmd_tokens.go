package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/DeeAjayi/ocluso/internal/audit"
	"github.com/DeeAjayi/ocluso/internal/checks"
	"github.com/DeeAjayi/ocluso/internal/config"
	"github.com/DeeAjayi/ocluso/internal/health"
	"github.com/DeeAjayi/ocluso/internal/keyring"
	"github.com/DeeAjayi/ocluso/internal/shims"
	"github.com/DeeAjayi/ocluso/internal/store"
)

var metaSpecs = []spec{
	{"env", "e", kMulti}, {"provider", "p", kString}, {"for", "", kMulti},
	{"expires", "", kString}, {"rotate-every", "", kString}, {"warn", "", kString},
	{"no-agents", "", kBool}, {"agents", "", kOpt}, {"api-url", "", kString},
	{"check-cmd", "", kString}, {"check-url", "", kString}, {"check-header", "", kMulti},
	{"with", "", kMulti}, {"note", "", kString}, {"json", "", kBool},
	{"command-env", "", kMulti}, {"stand-in", "", kBool}, {"no-stand-in", "", kBool},
}

// parseCommandEnv parses "gh=GH_TOKEN,glab=GITLAB_TOKEN" items.
func parseCommandEnv(items []string) (map[string][]string, error) {
	m := map[string][]string{}
	for _, it := range items {
		if it == "" {
			continue
		}
		cmd, env, ok := strings.Cut(it, "=")
		if !ok {
			cmd, env, ok = strings.Cut(it, ":")
		}
		cmd, env = strings.TrimSpace(cmd), strings.TrimSpace(env)
		if err := refuseKeyName(env, it); err != nil {
			return nil, err
		}
		if !ok || !store.ValidCommandName(cmd) || !store.ValidEnvName(env) {
			return nil, usagef("--command-env expects CMD=ENV_VAR items, e.g. gh=GH_TOKEN (got %q)", it)
		}
		m[cmd] = append(m[cmd], env)
	}
	if len(m) == 0 {
		return nil, nil
	}
	return m, nil
}

var valueSpecs = []spec{{"from-env", "", kOpt}, {"stdin", "", kBool}, {"check", "", kBool}}

// applyMeta applies metadata flags to t.
func (a *App) applyMeta(t *store.Token, p *args) error {
	if p.has("env") {
		if err := refuseKeyName(p.multi("env")...); err != nil {
			return err
		}
		var envs []string
		for _, e := range p.multi("env") {
			if !store.ValidEnvName(e) {
				return usagef("invalid env var name %q", e)
			}
			envs = append(envs, e)
		}
		if len(envs) > 0 {
			t.Env = envs
		}
	}
	if p.has("command-env") {
		m, err := parseCommandEnv(p.multi("command-env"))
		if err != nil {
			return err
		}
		t.CommandEnv = m
	}
	if p.has("provider") {
		pr := strings.ToLower(p.str("provider"))
		if pr == "none" {
			pr = ""
		}
		ok := pr == ""
		for _, x := range checks.Providers {
			ok = ok || x == pr
		}
		if !ok {
			return usagef("unknown provider %q (known: %s)", pr, strings.Join(checks.Providers, ", "))
		}
		t.Provider = pr
	}
	if p.has("for") {
		var cmds []string
		for _, c := range p.multi("for") {
			if c == "" {
				continue
			}
			if !store.ValidCommandName(c) {
				return usagef("invalid command name %q", c)
			}
			cmds = append(cmds, c)
		}
		sort.Strings(cmds)
		t.Commands = cmds
	}
	if p.has("expires") {
		e, err := parseExpiry(p.str("expires"), a.Now())
		if err != nil {
			return usagef("%v", err)
		}
		t.ExpiresAt = e
		t.ExpirySource = ""
		if e != nil {
			t.ExpirySource = "manual"
		}
	}
	if p.has("rotate-every") {
		d, err := parseDays(p.str("rotate-every"))
		if err != nil {
			return usagef("%v", err)
		}
		t.RotateEveryDays = d
	}
	if p.has("warn") {
		d, err := parseDays(p.str("warn"))
		if err != nil {
			return usagef("%v", err)
		}
		t.WarnDays = d
	}
	if p.has("no-agents") {
		t.AgentDenied, t.AgentsAllowed = true, nil
	}
	if p.has("agents") { // --agents = all, --agents=codex,cursor = only those
		t.AgentDenied, t.AgentsAllowed = false, nil
		list := p.vals["agents"]
		for _, n := range strings.Split(strings.Join(list, ","), ",") {
			if n = strings.TrimSpace(n); n == "" {
				continue
			}
			if !store.ValidAgentName(n) {
				return usagef("invalid agent name %q (e.g. claude-code, codex, cursor)", n)
			}
			if !contains(t.AgentsAllowed, n) {
				t.AgentsAllowed = append(t.AgentsAllowed, n)
			}
		}
		if len(list) > 0 && len(t.AgentsAllowed) == 0 {
			return usagef("--agents= needs agent names; use --agents alone to allow all, or --no-agents for none")
		}
		t.AgentDenied = len(t.AgentsAllowed) > 0
	}
	if p.has("stand-in") || p.has("no-stand-in") {
		if p.has("stand-in") && p.has("no-stand-in") {
			return usagef("choose --stand-in or --no-stand-in")
		}
		t.StandIn = p.has("stand-in")
	}
	if p.has("api-url") {
		t.APIURL = p.str("api-url")
	}
	if p.has("note") {
		t.Note = p.str("note")
	}
	if p.has("check-cmd") || p.has("check-url") || p.has("check-header") || p.has("with") {
		c := t.Check
		if c == nil {
			c = &store.CustomCheck{}
		}
		if p.has("check-cmd") {
			c.Command = p.str("check-cmd")
		}
		if p.has("check-url") {
			c.URL = p.str("check-url")
		}
		if p.has("check-header") {
			c.Headers = p.multi("check-header")
		}
		if p.has("with") {
			c.With = p.multi("with")
		}
		if c.Command == "" && c.URL == "" {
			t.Check = nil
		} else {
			t.Check = c
			if t.Provider == "" {
				t.Provider = "custom"
			}
		}
	}
	return nil
}

// jwtExpiry sets expiry from a JWT value unless the user set one manually.
func jwtExpiry(t *store.Token, value string) {
	if t.ExpirySource == "manual" {
		return
	}
	if c, err := checks.ParseJWT(value); err == nil && c.Exp != nil {
		t.ExpiresAt, t.ExpirySource = c.Exp, "jwt"
	}
}

func (a *App) syncShims(f *store.File) {
	bin, err := selfPath()
	if err != nil {
		return
	}
	if _, _, err := shims.Sync(config.ShimDir(), bin, f.Commands()); err != nil {
		a.eprintf("ocluso: warning: updating shims: %v\n", err)
	}
}

func (a *App) cmdAdd(in []string) error {
	p, err := parse(in, append(append([]spec{{"force", "f", kBool}, {"store", "", kString}, {"from-rc", "", kString}, {"aws-profile", "", kString}, {"from", "", kString}, {"field", "", kString}}, metaSpecs...), valueSpecs...), false)
	if err != nil {
		return err
	}
	if len(p.pos) != 1 {
		return usagef("usage: ocluso add NAME [--env VAR] [--provider P] [--for cmd,...] [--expires DATE] [--rotate-every 90d] [--no-agents] [--from-env[=VAR] | --from-rc FILE:LINE | --from REFERENCE | --stdin]")
	}
	name := p.pos[0]
	if err := refuseKeyName(name); err != nil {
		return err
	}
	if p.has("from") {
		return a.addFrom(p, name)
	}
	if p.has("field") {
		return usagef("--field only goes with --from")
	}
	if p.has("aws-profile") {
		return a.addAWSProfile(p, name)
	}
	if p.has("from-rc") {
		if err := a.refuseAgent("importing a value from a shell file"); err != nil {
			return err
		}
	}
	// A check runs later with the user's rights and other tokens (--with), so
	// an agent must not choose what it runs or where it sends the value.
	for _, o := range []string{"check-cmd", "check-url", "check-header", "with", "api-url"} {
		if p.has(o) {
			if err := a.refuseAgent("--" + o); err != nil {
				return err
			}
		}
	}
	if err := keyring.ValidateName(name); err != nil {
		return usagef("%v", err)
	}
	if a.Agent && p.has("force") {
		return a.refuseAgent("overwriting a token")
	}
	f, err := a.load()
	if err != nil {
		return err
	}
	if f.Get(name) != nil && !p.has("force") {
		return fmt.Errorf("token %s already exists; use `ocluso rotate %s` to replace its value or `ocluso edit %s` for metadata", name, name, name)
	}
	t := &store.Token{Name: name, Env: []string{store.DefaultEnvName(name)}, CreatedAt: a.Now().UTC()}
	if err := a.applyMeta(t, p); err != nil {
		return err
	}
	if err := f.Conflict(t); err != nil {
		return err
	}
	var value string
	if p.has("from-rc") {
		value, err = valueFromRC(p.str("from-rc"))
	} else {
		value, err = a.readValue(p, name, t.Env)
	}
	if err != nil {
		return err
	}
	if err := validateValue(value); err != nil {
		return err
	}
	if !p.has("force") {
		if err := a.refuseRetired(value); err != nil {
			return err
		}
	}
	old := "" // --force: what is being overwritten
	if prev := f.Get(name); prev != nil && prev.AWSProfile == "" {
		t.Replaced = prev.Replaced
		if kr, err := a.keyring(); err == nil {
			old, _ = kr.Get(name)
		}
	}
	storeName := ""
	if st := p.str("store"); st != "" {
		if storeName = normalizeStore(st); storeName == "" {
			return usagef("unknown store %q (use keychain or 1password)", st)
		}
	}
	if prev := f.Get(name); prev != nil && prev.From != "" && storeName == "" {
		storeName = firstNonEmpty(f.Settings.Backend, keyring.PlatformDefault()) // ocluso can't write where it was
	}
	backendDesc, detected, err := a.storeNewToken(t, value, storeName, !p.has("provider"), "cli")
	if err != nil {
		return err
	}
	if old != "" && old != value {
		if err := a.update(func(f *store.File) error {
			if t := f.Get(name); t != nil {
				f.Retire(t, old, a.Now().UTC())
			}
			return nil
		}); err != nil {
			return err
		}
	}
	a.printf("Stored %s in %s.\n", name, backendDesc)
	if detected != "" {
		a.printf("  provider: %s (detected from the token format; change with --provider)\n", detected)
	}
	a.printf("  injected as: $%s", strings.ReplaceAll(t.EnvSummary(), ", ", ", $"))
	if len(t.Commands) > 0 {
		a.printf(" into: %s (automatic via shims)", strings.Join(t.Commands, ", "))
	}
	a.printf("\n")
	if t.ExpiresAt != nil {
		a.printf("  expires: %s (%s)\n", fmtDate(t.ExpiresAt), t.ExpirySource)
	}
	if len(value) < 8 {
		a.eprintf("ocluso: warning: values shorter than 8 characters are hard to mask reliably\n")
	}
	if p.has("from-env") {
		a.printf("  You can now `unset %s` in this shell.\n", firstNonEmpty(p.str("from-env"), t.Env[0]))
	}
	if p.has("check") {
		_, err := a.runChecks([]string{name}, false, false)
		return err
	}
	a.hintSiblings(t)
	a.printf("Use it: ocluso run -t %s -- <command>   |   verify: ocluso check %s\n", name, name)
	return nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (a *App) cmdEdit(in []string) error {
	if err := a.refuseAgent("editing token settings"); err != nil {
		return err
	}
	p, err := parse(in, append([]spec{{"clear-check", "", kBool}, {"from", "", kString}, {"field", "", kString}, {"check", "", kBool}, {"force", "f", kBool}}, metaSpecs...), false)
	if err != nil {
		return err
	}
	if len(p.pos) != 1 {
		return usagef("usage: ocluso edit NAME [metadata options] [--from REFERENCE]")
	}
	name := p.pos[0]
	if !p.has("from") && (p.has("force") || p.has("check") || p.has("field")) {
		return usagef("--force, --check and --field only go with --from; to check a token: ocluso check %s", name)
	}
	var moved *movedKey
	if p.has("from") {
		if moved, err = a.prepareFrom(p, name); err != nil {
			return err
		}
	}
	var out *store.Token
	err = a.update(func(f *store.File) error {
		t := f.Get(name)
		if t == nil {
			return fmt.Errorf("unknown token %s", name)
		}
		if t.AWSProfile != "" && (p.has("env") || p.has("command-env") || p.has("provider")) {
			return fmt.Errorf("%s stands for an AWS profile, so its variables and provider are fixed", name)
		}
		if err := a.applyMeta(t, p); err != nil {
			return err
		}
		if p.has("clear-check") {
			t.Check = nil
			if t.Provider == "custom" {
				t.Provider = ""
			}
		}
		if err := f.Conflict(t); err != nil {
			return err
		}
		if err := checkStandIn(f, t); err != nil {
			return err
		}
		if moved != nil {
			if err := moved.apply(f, t, a.Now().UTC()); err != nil {
				return err
			}
		}
		a.syncShims(f)
		out = t
		return nil
	})
	if err != nil {
		return err
	}
	a.audit(audit.Entry{Event: "edit", Via: "cli", Tokens: []string{out.Name}, Command: cmdline()})
	if moved != nil {
		return a.finishFrom(p, out, moved)
	}
	a.printf("Updated %s.\n", out.Name)
	if p.has("for") {
		a.hintSiblings(out)
	}
	return nil
}

func (a *App) cmdRotate(in []string) error {
	if err := a.refuseAgent("rotating a token"); err != nil {
		return err
	}
	p, err := parse(in, append([]spec{{"expires", "", kString}, {"auto", "", kBool}, {"yes", "y", kBool}, {"force", "f", kBool}}, valueSpecs...), false)
	if err != nil {
		return err
	}
	if len(p.pos) != 1 {
		return usagef("usage: ocluso rotate NAME [--from-env[=VAR] | --stdin] [--expires DATE] [--check]")
	}
	name := p.pos[0]
	f, err := a.load()
	if err != nil {
		return err
	}
	t := f.Get(name)
	if t == nil {
		return fmt.Errorf("unknown token %s", name)
	}
	if t.AWSProfile != "" {
		return fmt.Errorf("%s has no stored value to rotate; sign in again with: ocluso login %s", name, name)
	}
	if t.From != "" {
		return a.rotateFrom(t, p)
	}
	if p.has("auto") {
		return a.rotateAuto(f, t, p)
	}
	value, err := a.readValue(p, name, t.Env)
	if err != nil {
		return err
	}
	if err := validateValue(value); err != nil {
		return err
	}
	if !p.has("force") {
		if err := a.refuseRetired(value); err != nil {
			return err
		}
	}
	var expires *time.Time
	if p.has("expires") {
		if expires, err = parseExpiry(p.str("expires"), a.Now()); err != nil {
			return usagef("%v", err)
		}
	}
	// With --check, test the new value first: a rejected one must not replace
	// a working one. Store it anyway if the check can't run (offline), isn't
	// conclusive (HTTP 403), or needs a companion token that may have to be
	// rotated too (an AWS key pair).
	var checked *checks.Result
	old := ""
	if p.has("check") {
		kr, err := a.keyring()
		if err != nil {
			return err
		}
		old, _ = kr.Get(name)
		r := a.checkValue(f, kr, t, value, config.ShimDir())
		if r.Status == "invalid" && !r.Unsure && (t.Check == nil || len(t.Check.With) == 0) {
			return fmt.Errorf("the new value was rejected, so %s was not changed: %s. To store it anyway, rotate without the check", name, strings.TrimRight(r.Message, ": "))
		}
		checked = &r
	}
	now, err := a.rotateValue(name, value, expires, "cli")
	if err != nil {
		return err
	}
	a.printf("Rotated %s at %s.\n", name, now.Local().Format("2006-01-02 15:04"))
	a.noteUsedIn(f, name)
	if expires == nil && t.ExpirySource == "manual" && t.ExpiresAt != nil {
		a.printf("  expiry is still the date you set, %s; update it with: ocluso edit %s --expires DATE\n", fmtDate(t.ExpiresAt), name)
	}
	page := ""
	for _, x := range checks.All() {
		if x.Name == t.Provider && t.APIURL == "" && x.Page != "" {
			page = ": " + x.Page
		}
	}
	if checked == nil {
		a.printf("Verify it: ocluso check %s\n", name)
		a.printf("If the old one is still active, revoke it%s\n", page)
		return nil
	}
	a.printf("%s: %s\n", checked.Status, checked.Message)
	if old != "" {
		if kr, err := a.keyring(); err == nil {
			switch a.checkValue(f, kr, t, old, config.ShimDir()).Status {
			case "valid":
				a.printf("The OLD value still works. Revoke it%s\n", page)
			case "invalid":
				a.printf("The old value no longer works.\n")
			}
		}
	}
	return a.update(func(f *store.File) error {
		if t := f.Get(name); t != nil {
			a.recordCheck(t, *checked, a.Now().UTC())
		}
		return nil
	})
}

// checkValue tests value as t's value, without storing anything. Pass the
// shim directory as skipPathDir if value is not the stored one.
func (a *App) checkValue(f *store.File, kr *keyring.Router, t *store.Token, value, skipPathDir string) checks.Result {
	later := "" // why another token the check needs can't be read right now
	lookup := func(n string) (string, *store.Token, error) {
		t := f.Get(n)
		if t == nil {
			t = f.ByEnv(n)
		}
		if t == nil {
			return "", nil, fmt.Errorf("unknown token %s", n)
		}
		if why := a.barred(t); why != "" {
			return "", nil, fmt.Errorf("%s is %s", n, why)
		}
		v, err := kr.Fetch(t.Name)
		if notNow(err) {
			later = t.Name + " " + kept(t, err)
		}
		return v, t, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	e := checks.Env{HTTP: a.HTTP, Now: a.Now, Lookup: lookup, SkipPathDir: skipPathDir, Background: kr.Background}
	if a.Agent {
		e.Agent = a.AgentName
	}
	r := checks.Run(ctx, t, value, e)
	if later != "" && r.Status == "error" {
		return checks.Result{Status: "skipped", Message: later}
	}
	return r
}

// recordCheck saves a check result in t's metadata and the audit log.
func (a *App) recordCheck(t *store.Token, r checks.Result, now time.Time) {
	if r.Status == "skipped" {
		return
	}
	t.LastCheck = &store.CheckResult{At: now, Status: r.Status, Message: r.Message, Identity: r.Identity, Scopes: r.Scopes, NoExpiry: r.NoExpiry}
	if r.ExpiresAt != nil && t.ExpirySource != "manual" {
		src := "provider"
		if t.Provider == "jwt" {
			src = "jwt"
		}
		t.ExpiresAt, t.ExpirySource = r.ExpiresAt, src
	} else if r.NoExpiry && t.ExpirySource == "provider" {
		t.ExpiresAt, t.ExpirySource = nil, ""
	}
	a.audit(audit.Entry{Event: "check", Via: "check", Tokens: []string{t.Name}, Result: r.Status + ": " + r.Message})
}

func (a *App) cmdRemove(in []string) error {
	if err := a.refuseAgent("deleting a token"); err != nil {
		return err
	}
	p, err := parse(in, []spec{{"yes", "y", kBool}}, false)
	if err != nil {
		return err
	}
	if len(p.pos) != 1 {
		return usagef("usage: ocluso rm NAME [--yes]")
	}
	name := p.pos[0]
	f, err := a.load()
	if err != nil {
		return err
	}
	if f.Get(name) == nil {
		return fmt.Errorf("unknown token %s", name)
	}
	if in := a.usedIn(f, name); in != "" {
		a.printf("%s is used in %s.\n", name, in)
	}
	if !p.has("yes") {
		if !a.stdinTTY() {
			return errors.New("refusing to delete without --yes when not interactive")
		}
		q := fmt.Sprintf("Delete %s from the keychain? This cannot be undone.", name)
		if t := f.Get(name); t.From != "" {
			q = fmt.Sprintf("Remove %s from ocluso? The value stays in %s.", name, storeLabel(t.Store))
		}
		if !a.confirm(q) {
			return errors.New("aborted")
		}
	}
	if f.Get(name).AWSProfile == "" {
		kr, err := a.keyring()
		if err != nil {
			return err
		}
		if err := kr.Delete(name); err != nil && !errors.Is(err, keyring.ErrNotFound) {
			return err
		}
	}
	if err := a.update(func(f *store.File) error { f.Remove(name); a.syncShims(f); return nil }); err != nil {
		return err
	}
	a.audit(audit.Entry{Event: "remove", Via: "cli", Tokens: []string{name}})
	if t := f.Get(name); t.From != "" {
		a.printf("Removed %s from ocluso. The value is still in %s.\n", name, storeLabel(t.Store))
		return nil
	}
	a.printf("Deleted %s.\n", name)
	return nil
}

// tokenView is the JSON shape of `list --json` (consumed by the GUI).
type tokenView struct {
	*store.Token
	StoreLabel string        `json:"store_label"` // where the value lives, for people
	Health     health.Report `json:"health"`
}

func (a *App) views(f *store.File) []tokenView {
	now := a.Now()
	out := make([]tokenView, 0, len(f.Tokens))
	for _, t := range f.Tokens {
		c := *t
		c.Replaced, c.LastPrint = nil, "" // only for recognising old values, not for output
		t = &c
		out = append(out, tokenView{Token: t, StoreLabel: storeLabel(firstNonEmpty(t.Store, keyring.PlatformDefault())), Health: health.Evaluate(t, now, f.EffectiveWarnDays(t))})
	}
	return out
}

func (a *App) cmdList(in []string) error {
	p, err := parse(in, []spec{{"json", "", kBool}, {"exit-code", "", kBool}}, false)
	if err != nil {
		return err
	}
	f, err := a.load()
	if err != nil {
		return err
	}
	views := a.views(f)
	worst := health.OK
	for _, v := range views {
		worst = health.Worst(worst, v.Health.Level)
	}
	if p.has("json") {
		enc := json.NewEncoder(a.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(map[string]any{"tokens": views, "worst": worst.String(), "agent_context": a.Agent}); err != nil {
			return err
		}
	} else {
		a.printTable(views)
	}
	if p.has("exit-code") && worst != health.OK {
		return exitError{int(worst), ""}
	}
	return nil
}

func (a *App) printTable(views []tokenView) {
	if len(views) == 0 {
		a.printf("No tokens yet. Add one: ocluso add GITHUB_TOKEN --for gh,tofu\n")
		return
	}
	now := a.Now()
	tw := tabwriter.NewWriter(a.Stdout, 0, 0, 2, ' ', 0)
	var silent []string // nothing would ever warn about these
	fmt.Fprintln(tw, "NAME\tENV\tPROVIDER\tFOR\tEXPIRES\tROTATED\tCHECKED\tHEALTH")
	for _, v := range views {
		t := v.Token
		prov := firstNonEmpty(t.Provider, "-")
		if t.StandIn {
			prov += " (stand-in)"
		}
		forCmds := firstNonEmpty(strings.Join(t.Commands, ","), "-")
		if len(t.AgentsAllowed) > 0 {
			forCmds += " (" + t.AgentAccess() + ")"
		} else if t.AgentDenied {
			forCmds += " (no agents)"
		}
		exp := fmtDate(t.ExpiresAt)
		if t.ExpiresAt == nil && t.AWSProfile == "" {
			exp = "unknown"
			if t.LastCheck != nil && t.LastCheck.NoExpiry {
				exp = "never"
			}
		}
		if v.Health.ExpiresInDays != nil {
			exp += fmt.Sprintf(" (%dd)", *v.Health.ExpiresInDays)
		}
		rot := "-"
		if t.RotatedAt != nil {
			rot = ago(*t.RotatedAt, now)
		} else if t.AWSProfile == "" {
			rot = "never, added " + ago(t.CreatedAt, now)
		}
		if t.RotateEveryDays > 0 {
			rot += fmt.Sprintf(" /%dd", t.RotateEveryDays)
		} else if t.ExpiresAt == nil && t.AWSProfile == "" {
			silent = append(silent, t.Name)
		}
		checked := "never"
		if t.LastCheck != nil {
			checked = t.LastCheck.Status + " " + ago(t.LastCheck.At, now)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", t.Name, strings.ReplaceAll(t.EnvSummary(), ", ", ","), prov, forCmds, exp, rot, checked, healthLabel(v.Health))
	}
	tw.Flush()
	for _, v := range views {
		if v.Health.Level != health.OK {
			for _, r := range v.Health.Reasons {
				a.printf("  %s: %s\n", v.Name, r)
			}
		}
	}
	if len(silent) > 0 {
		a.printf("\nNo expiry date or reminder: %s\n  Add one: ocluso edit NAME --rotate-every 90d\n", strings.Join(silent, ", "))
	}
}

func healthLabel(r health.Report) string {
	switch r.Level {
	case health.OK:
		if r.Status == "unchecked" {
			return "ok (unchecked)"
		}
		return "ok"
	case health.Warning:
		return "WARN " + r.Status
	case health.Critical:
		return "CRIT " + r.Status
	}
	return "UNKNOWN " + r.Status
}

func (a *App) cmdCheck(in []string) error {
	p, err := parse(in, []spec{{"json", "", kBool}, {"quiet", "q", kBool}}, false)
	if err != nil {
		return err
	}
	worst, err := a.runChecks(p.pos, p.has("json"), p.has("quiet"))
	if err != nil {
		return err
	}
	if worst != health.OK {
		return exitError{int(worst), ""}
	}
	return nil
}

type checkOutput struct {
	Name   string        `json:"name"`
	Result checks.Result `json:"result"`
	Health health.Report `json:"health"`
}

// runChecks tests tokens (all if names is empty), records the results and
// returns the worst health level.
func (a *App) runChecks(names []string, asJSON, quiet bool) (health.Level, error) {
	f, err := a.load()
	if err != nil {
		return health.Unknown, err
	}
	// Checking everything, or quietly, without a terminal is background work
	// (the app's timer, cron): nobody is there to approve a prompt.
	background := (len(names) == 0 || quiet) && !a.stdinTTY()
	if len(names) == 0 {
		for _, t := range f.Tokens {
			names = append(names, t.Name)
		}
	}
	kr, err := a.keyring()
	if err != nil {
		return health.Unknown, err
	}
	if background {
		defer a.background()()
	}
	results := make([]checkOutput, len(names))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, n := range names {
		t := f.Get(n)
		if t == nil {
			return health.Unknown, fmt.Errorf("unknown token %s", n)
		}
		wg.Add(1)
		go func(i int, t *store.Token) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			var r checks.Result
			if why := a.barred(t); why != "" {
				r = checks.Result{Status: "skipped", Message: why}
			} else if t.AWSProfile != "" {
				r = a.checkAWSProfile(t)
			} else if v, err := kr.Fetch(t.Name); notNow(err) {
				r = checks.Result{Status: "skipped", Message: kept(t, err)}
			} else if err != nil && t.From != "" {
				r = checks.Result{Status: "error", Message: kept(t, err)}
			} else if err != nil {
				r = checks.Result{Status: "error", Message: "cannot read value: " + err.Error()}
			} else {
				r = a.checkValue(f, kr, t, v, "")
				if t.From != "" && r.Status == "skipped" {
					r.Message = "can be read from " + storeLabel(t.Store) + "; " + r.Message
				}
			}
			results[i] = checkOutput{Name: t.Name, Result: r}
		}(i, t)
	}
	wg.Wait()
	now := a.Now().UTC()
	worst := health.OK
	err = a.update(func(f *store.File) error {
		for i := range results {
			t := f.Get(results[i].Name)
			if t == nil {
				continue
			}
			r := results[i].Result
			a.recordCheck(t, r, now)
			results[i].Health = health.Evaluate(t, a.Now(), f.EffectiveWarnDays(t))
			worst = health.Worst(worst, results[i].Health.Level)
		}
		return nil
	})
	if err != nil {
		return health.Unknown, err
	}
	if asJSON {
		enc := json.NewEncoder(a.Stdout)
		enc.SetIndent("", "  ")
		return worst, enc.Encode(map[string]any{"results": results, "worst": worst.String()})
	}
	for _, r := range results {
		if quiet && r.Health.Level == health.OK {
			continue
		}
		line := fmt.Sprintf("%-24s %-8s %s", r.Name, r.Result.Status, r.Result.Message)
		if r.Result.Identity != "" && !strings.Contains(r.Result.Message, r.Result.Identity) {
			line += " [" + r.Result.Identity + "]"
		}
		a.printf("%s\n", line)
		for _, reason := range r.Health.Reasons {
			if r.Health.Level != health.OK {
				a.printf("%-24s   ↳ %s\n", "", reason)
			}
		}
	}
	if !quiet {
		a.printf("overall: %s\n", worst)
	}
	return worst, nil
}
