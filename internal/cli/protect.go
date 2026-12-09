package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/DeeAjayi/ocluso/internal/checks"
	"github.com/DeeAjayi/ocluso/internal/keyring"
	"github.com/DeeAjayi/ocluso/internal/store"
	"github.com/DeeAjayi/ocluso/internal/touchid"
)

// Keys that can do real damage should not be handed to whatever asks. When one
// is typed into `ocluso add`, the best protection this machine has is switched
// on by itself; for keys that came another way, `ocluso protect` does it.

var sensitiveName = regexp.MustCompile(`(?i)(?:^|[_.-])(PROD|PRODUCTION|LIVE|ADMIN|ROOT)(?:[_.-]|$)`)

var sensitiveValue = []struct{ prefix, what string }{
	{"sk_live_", "a live Stripe key"}, {"rk_live_", "a live Stripe key"}, {"sk-ant-admin", "an Anthropic admin key"}, {"sk-admin-", "an OpenAI admin key"},
}

// sensitive says why t deserves more protection, or "". value may be "".
func sensitive(t *store.Token, value string) string {
	for _, s := range sensitiveValue {
		if strings.HasPrefix(value, s.prefix) {
			return s.what
		}
	}
	if m := sensitiveName.FindStringSubmatch(t.Name); m != nil {
		return "called " + strings.ToUpper(m[1])
	}
	if t.LastCheck != nil {
		for _, s := range t.LastCheck.Scopes {
			if strings.HasPrefix(s, "admin:org") || strings.HasPrefix(s, "admin:enterprise") || s == "delete_repo" {
				return "it has " + printable(s) + " rights"
			}
		}
	}
	return ""
}

// guarded reports whether using t already takes more than asking for it.
func guarded(t *store.Token) bool {
	return isTouch(t) || t.StandIn || t.AgentDenied || t.KeyFile != nil || t.Kube != nil
}

// protection picks the strongest one that works here: touch-id, stand-in or
// no-agents. What the user keeps in 1Password stays there.
func protection(t *store.Token, storeName string) string {
	switch {
	case t.AWSProfile != "":
		return "no-agents"
	case t.From == "" && storeName != keyring.OnePasswordName && touchid.Ready() == nil: // what is kept elsewhere can't be put behind Touch ID
		return "touch-id"
	case standInProblem(t) == "":
		return "stand-in"
	}
	return "no-agents"
}

var protectionMeans = map[string]string{
	"touch-id":  "asks for Touch ID or your password at every use",
	"stand-in":  "programs get a stand-in, never the real key",
	"no-agents": "off-limits to AI agents",
}

// protectNew protects a key that is being added, before it is stored. It
// returns the store to use ("" = the usual one) and what to tell the user.
// Whatever goes wrong here, the key is stored: it was typed and may be shown
// only once by its provider.
func (a *App) protectNew(f *store.File, t *store.Token, value, why string) (storeName, note string) {
	probe := *t
	probe.Provider = firstNonEmpty(t.Provider, checks.Detect(value, t.Env...))
	how := protection(&probe, f.Settings.Backend)
	failed := ""
	if how == "touch-id" {
		b, err := a.touch()
		if err == nil {
			var has bool
			if has, err = keyring.Has(b.Inner, t.Name, 5*time.Second); err == nil && has {
				err = errors.New("the keychain already has a locked copy of that name")
			}
		}
		if err == nil {
			a.printf("This key is sensitive (%s), so it will ask for Touch ID. Once now, to prove that you can open it.\n", why)
			err = a.prepareTouch(t.Name)
		}
		if err == nil {
			return touchid.StoreName, fmt.Sprintf("  Don't want that? ocluso edit %s --no-touch-id\n", t.Name)
		}
		failed = fmt.Sprintf("  Touch ID was not set up (%v). To try again: ocluso edit %s --touch-id\n", strings.TrimPrefix(err.Error(), "nothing was changed: "), t.Name)
		if how = "no-agents"; standInProblem(&probe) == "" {
			how = "stand-in"
		}
	}
	undo := "--agents"
	if how == "stand-in" {
		t.StandIn, undo = true, "--no-stand-in"
	} else {
		t.AgentDenied = true
	}
	return "", fmt.Sprintf("  This key is sensitive (%s), so: %s. Don't want that? ocluso edit %s %s\n", why, protectionMeans[how], t.Name, undo) + failed
}

// openSensitive lists sensitive keys that anything may use.
func openSensitive(f *store.File) (out []*store.Token) {
	for _, t := range f.Tokens {
		if o := awsOther(f, t); o != nil && strings.HasPrefix(t.Name, "AWS_ACCESS_KEY_ID") {
			continue // only a name; the other half is the secret
		}
		if !guarded(t) && sensitive(t, "") != "" {
			out = append(out, t)
		}
	}
	return out
}

// hintProtect points at `ocluso protect` after keys came in by themselves.
func (a *App) hintProtect() {
	if f, err := a.load(); err == nil && !a.Agent {
		if n := len(openSensitive(f)); n > 0 {
			a.printf("%s for production or admin use can be used by any program that asks. Protect: ocluso protect\n", plural(n, "key"))
		}
	}
}

func (a *App) cmdProtect(in []string) error {
	if err := a.refuseAgent("protecting keys"); err != nil {
		return err
	}
	p, err := parse(in, []spec{{"dry-run", "n", kBool}, {"yes", "y", kBool}, {"json", "", kBool}}, false)
	if err != nil {
		return err
	}
	f, err := a.load()
	if err != nil {
		return err
	}
	list := openSensitive(f)
	if len(p.pos) > 0 {
		list = nil
		for _, n := range p.pos {
			t := f.Get(n)
			if t == nil {
				return noToken(f, n)
			}
			if guarded(t) {
				a.printf("%s is protected already: %s.\n", n, protectedHow(t))
				continue
			}
			list = append(list, t)
		}
	}
	if p.has("json") {
		type item struct {
			Name string `json:"name"`
			How  string `json:"how"` // touch-id | stand-in | no-agents
			Why  string `json:"why"`
		}
		items := []item{}
		for _, t := range list {
			items = append(items, item{t.Name, protectHow(f, t), sensitive(t, "")})
		}
		return json.NewEncoder(a.Stdout).Encode(map[string]any{"keys": items})
	}
	if len(list) == 0 {
		if len(p.pos) == 0 {
			a.printf("No production or admin key is open to every program. To protect another one: ocluso protect NAME\n")
		}
		return nil
	}
	how := make([]string, len(list))
	for i, t := range list {
		how[i] = protectHow(f, t)
		a.printf("  %-28s %s (%s)\n", t.Name, protectionMeans[how[i]], firstNonEmpty(sensitive(t, ""), "you chose it"))
	}
	if p.has("dry-run") {
		return nil
	}
	if contains(how, "touch-id") {
		a.printf("Keys that ask for Touch ID don't work in jobs that run while you are away.\n")
	}
	if !p.has("yes") {
		if !a.stdinTTY() {
			return errors.New("nothing changed: run it again with --yes")
		}
		if !a.confirm("Protect " + plural(len(list), "key") + "?") {
			return errors.New("nothing changed")
		}
	}
	for i, t := range list {
		if err := a.cmdEdit([]string{t.Name, "--" + how[i]}); err != nil {
			return fmt.Errorf("%s: %w", t.Name, err)
		}
	}
	return nil
}

// protectHow is protection for a key that is in use already.
func protectHow(f *store.File, t *store.Token) string {
	how := protection(t, t.Store)
	try := *t
	try.StandIn = true
	if how == "stand-in" && checkStandIn(f, &try) != nil { // an MCP server needs the real one
		return "no-agents"
	}
	return how
}

func protectedHow(t *store.Token) string {
	switch {
	case isTouch(t):
		return protectionMeans["touch-id"]
	case t.StandIn:
		return protectionMeans["stand-in"]
	case t.AgentDenied:
		return t.AgentAccess()
	}
	return "its value is not handed out from your keychain"
}
