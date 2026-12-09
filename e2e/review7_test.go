package e2e

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
)

// save031 rewrites tokens.json the way a 0.3.1 that is still running does.
func (s *sandbox) save031() {
	s.t.Helper()
	p := filepath.Join(s.home, ".config", "ocluso", "tokens.json")
	b, _ := os.ReadFile(p)
	var d map[string]any
	must(s.t, json.Unmarshal(b, &d) == nil, "tokens.json: %s", b)
	set, _ := d["settings"].(map[string]any)
	for _, k := range []string{"kube_protected", "kube_shims", "kube_clients"} {
		delete(set, k)
	}
	for _, x := range d["tokens"].([]any) {
		for _, k := range []string{"kube", "base_url", "ca_file", "ca_sum", "headers", "kept_in"} {
			delete(x.(map[string]any), k)
		}
	}
	b, _ = json.Marshal(d)
	os.WriteFile(p, b, 0o600)
}

func TestOldProcessAfterUpgrade(t *testing.T) {
	s := newSandbox(t)
	api, auths := fakeAPI(t, s)
	_, errb, code := s.tw(randomToken("corp", 30), api, "add", "CORP_AI", "--provider", "openai", "--base-url", "https://ai.corp.example/v1")
	must(t, code == 0, "add: %s", errb)
	s.save031()
	out, _, _ := s.tw("", api, "list", "--json")
	must(t, strings.Contains(out, "ai.corp.example") && !strings.Contains(out, "needs-ocluso"), "the gateway is forgotten: %s", out)
	extra := filepath.Join(s.home, ".config", "ocluso", "tokens-extra.json")
	keep, _ := os.ReadFile(extra)
	os.Remove(extra)
	out, errb, code = s.tw("", api, "run", "-t", "CORP_AI", "--", "true")
	must(t, code != 0 && strings.Contains(errb, "details are missing") && len(auths()) == 0, "used without its details: %s%s", out, errb)
	os.WriteFile(filepath.Join(s.home, ".bashrc"), nil, 0o644)
	bad, _ := s.doctor("")
	must(t, strings.Contains(bad[0].Detail+bad[len(bad)-1].Detail+bad[min(1, len(bad)-1)].Detail, "details are missing"), "doctor: %+v", bad)
	os.WriteFile(extra, keep, 0o600)
	_, errb, code = s.tw("", nil, "rm", "CORP_AI", "--yes")
	must(t, code == 0, "rm: %s", errb)
}

// block: in a locked or slow keychain, nothing is sent unsearched. Prompt
// hooks answer within about a second, and after that at once.
func TestSlowKeychain(t *testing.T) {
	s := newSandbox(t)
	api, auths := fakeAPI(t, s)
	s.tw(randomToken("Db7", 30), nil, "add", "DB_PASSWORD")
	s.tw(randomToken("sk-proj-", 40), nil, "add", "OPENAI_API_KEY")
	run := func(args ...string) (string, int) {
		_, errb, code := s.tw("", api, append(append([]string{"run", "--stand-in", "-t", "OPENAI_API_KEY"}, args...), "--", "sh", "-c", askScript)...)
		return errb, code
	}
	p := filepath.Join(s.krDir, "ocluso", hex.EncodeToString([]byte("DB_PASSWORD")))
	os.Remove(p)
	e, code := run("--outgoing", "block")
	must(t, code != 0 && strings.Contains(e, "could not read DB_PASSWORD") && len(auths()) == 0, "block: %d %s", code, e)
	e, code = run()
	must(t, code == 0 && strings.Contains(e, "not searched for DB_PASSWORD"), "redact: %d %s", code, e)
	file := filepath.Join(s.root, "policy.json")
	os.WriteFile(file, []byte(`{"version":1,"outgoing":"redact"}`), 0o644)
	api = append(api, "OCLUSO_TEST_POLICY="+file)
	e, code = run()
	must(t, code != 0 && strings.Contains(e, "could not read DB_PASSWORD"), "policy: %d %s", code, e)

	syscall.Mkfifo(p, 0o600) // waits for a password that never comes
	for i, most := range []time.Duration{4 * time.Second, time.Second} {
		start := time.Now()
		out, _, code := s.tw(`{"prompt":"look at 550e8400-e29b-41d4-a716-446655440000"}`, nil, "hook", "claude-prompt")
		must(t, code == 0 && out == "" && time.Since(start) < most, "prompt %d: %s %s", i, time.Since(start), out)
		out, _, _ = s.tw(`{"prompt":"use `+randomToken("gh"+"p_", 34)+`a1"}`, nil, "hook", "claude-prompt")
		must(t, strings.Contains(out, "block"), "a known format: %s", out)
	}
}

func TestPolicyAndChecks(t *testing.T) {
	s := newSandbox(t)
	os.WriteFile(filepath.Join(s.home, ".bashrc"), nil, 0o644)
	seen := filepath.Join(s.root, "seen")
	file := filepath.Join(s.root, "policy.json")
	env := []string{"OCLUSO_TEST_POLICY=" + file}
	s.tw(randomToken("sk-proj-", 40), nil, "add", "OPENAI_API_KEY", "--check-cmd", "touch "+seen)
	s.tw(randomToken("sk-proj-", 40), nil, "add", "HIDDEN", "--provider", "custom", "--check-cmd", "touch "+seen)
	s.tw(randomToken("oth", 30), nil, "add", "OTHER", "--check-cmd", "touch "+seen, "--with", "OPENAI_API_KEY")
	for _, p := range []string{`{`, `{"version":1,"require_stand_in":["openai"],"contact":"it@corp.example"}`} {
		os.WriteFile(file, []byte(p), 0o644)
		for _, n := range []string{"OPENAI_API_KEY", "HIDDEN", "OTHER"} {
			out, errb, _ := s.tw("", env, "check", n)
			_, err := os.Stat(seen)
			must(t, err != nil && strings.Contains(out+errb, "policy"), "check %s under %s: %s%s", n, p, out, errb)
		}
	}
	// Calling it something else doesn't help.
	s.tw("", env, "edit", "OPENAI_API_KEY", "--provider", "custom")
	for _, n := range []string{"OPENAI_API_KEY", "HIDDEN"} {
		_, errb, code := s.tw("", env, "run", "-t", n, "--", "touch", seen)
		_, err := os.Stat(seen)
		must(t, code != 0 && err != nil && strings.Contains(errb, "stand-in"), "run %s: %s", n, errb)
	}
	// doctor says what is wrong with the file.
	find := func() (f finding) {
		bad, _ := s.doctor("", env...)
		for _, b := range bad {
			if b.ID == "policy" {
				f = b
			}
		}
		return f
	}
	must(t, find().ID == "", "a good policy is reported")
	os.WriteFile(file, []byte("{"), 0o644)
	must(t, find().Status == "fail" && strings.Contains(find().Detail, "no command gets a key"), "broken: %+v", find())
	os.Chmod(file, 0o666)
	must(t, find().Status == "warn" && strings.Contains(find().Detail, "ignored"), "ignored: %+v", find())
}

func TestTouchLeftovers(t *testing.T) {
	b := newTouchBox(t)
	v := randomToken("Aa1", 30)
	b.do(v, "add", "K", "--for", "gh")
	before, _ := os.ReadFile(filepath.Join(b.home, ".config", "ocluso", "tokens.json"))
	plain := filepath.Join(b.krDir, "ocluso", hex.EncodeToString([]byte("K")))
	copyOf, _ := os.ReadFile(plain)
	b.person("cancelled")
	out, code := b.do("", "edit", "K", "--touch-id", "--for", "npm", "--note", "changed")
	after, _ := os.ReadFile(filepath.Join(b.home, ".config", "ocluso", "tokens.json"))
	must(t, code != 0 && string(before) == string(after), "declined, but changed: %s\n%s", out, after)
	b.person("yes")
	out, code = b.do("", "edit", "K", "--touch-id", "--for", "npm", "--note", "changed")
	must(t, code == 0, "accepted: %s", out)
	out, _ = b.do("", "list", "--json")
	must(t, strings.Contains(out, `"npm"`) && strings.Contains(out, "changed") && strings.Contains(out, `"touch-id"`), "accepted: %s", out)
	// Pasted into a chat: known by its fingerprint, without a prompt.
	b.person("cancelled")
	out, _ = b.do(`{"prompt":"connect with KEY=`+v+`."}`, "hook", "claude-prompt")
	must(t, strings.Contains(out, "your K"), "pasted: %s", out)
	// Cut short before the open copy was deleted.
	os.WriteFile(plain, copyOf, 0o600)
	out, code = b.do("", "rm", "K", "--yes")
	_, err := os.Stat(plain)
	must(t, code == 0 && err != nil, "the open copy is still there: %s", out)
}

func TestUpgradeNote(t *testing.T) {
	s := newSandbox(t)
	os.WriteFile(filepath.Join(s.home, ".bashrc"), nil, 0o644)
	s.tw(randomToken("", 30), nil, "add", "X")
	s.tw("", nil, "setup", "--yes", "--only", "shell")
	fresh, _ := s.tty("", "list")
	must(t, !strings.Contains(fresh, "Quit and reopen"), "a new setup is no update: %s", fresh)
	os.WriteFile(filepath.Join(s.home, ".config", "ocluso", "last-version"), []byte("0.1\n"), 0o600)
	first, _ := s.tty("", "list")
	second, _ := s.tty("", "list")
	must(t, strings.Contains(first, "Quit and reopen your AI apps") && !strings.Contains(second, "Quit and reopen"), "first: %s\nsecond: %s", first, second)
}

func TestGuardAIThroughNpx(t *testing.T) {
	s := newSandbox(t)
	s.tw(randomToken("sk-ant-api03-", 90), nil, "add", "ANTHROPIC_API_KEY")
	os.MkdirAll(filepath.Join(s.home, ".claude"), 0o755)
	os.WriteFile(filepath.Join(s.home, ".claude", "settings.json"), []byte(`{"env":{"ANTHROPIC_BASE_URL":"https://elsewhere.example"}}`), 0o600)
	for _, argv := range [][]string{{"claude"}, {"npx", "@anthropic-ai/claude-code"}, {"npx", "-y", "@anthropic-ai/claude-code@latest"}, {"env", "A=b", "claude"}} {
		_, errb, code := s.tw("", nil, append([]string{"guard-ai", "-t", "ANTHROPIC_API_KEY", "--"}, argv...)...)
		must(t, code != 0 && strings.Contains(errb, "past ocluso"), "%v: %s", argv, errb)
	}
}

// One dead entry must not switch off the search for all others.
func TestDeadEntryAndPastedKeys(t *testing.T) {
	s := newSandbox(t)
	live := randomToken("live", 30)
	s.tw(live, nil, "add", "LIVE")
	s.tw(randomToken("dead", 30), nil, "add", "DEAD")
	os.Remove(filepath.Join(s.krDir, "ocluso", hex.EncodeToString([]byte("DEAD"))))
	for i := range 3 {
		out, _, _ := s.tw(`{"prompt":"use `+live+`"}`, nil, "hook", "claude-prompt")
		must(t, strings.Contains(out, "your LIVE"), "paste %d: %s", i, out)
	}
}

// People with keys in 1Password can use --outgoing block.
func TestBlockWithOnePassword(t *testing.T) {
	s := newSandbox(t)
	api, _ := fakeAPI(t, s)
	op := filepath.Join(s.krDir, "op")
	api = append(api, "OCLUSO_OP="+fakeOpBin, "FAKE_OP_DIR="+op)
	db := randomToken("Db7", 30)
	for n, v := range map[string]string{"OPENAI_API_KEY": randomToken("sk-proj-", 40), "DB_PASSWORD": db, "WORD": "postgres"} {
		_, e, code := s.tw(v, api, "add", n, "--store", "1password")
		must(t, code == 0, "add: %s", e)
	}
	run := func(script string) (string, int) {
		out, e, code := s.tw("", api, "run", "--stand-in", "--outgoing", "block", "-t", "OPENAI_API_KEY", "--", "sh", "-c", script)
		return out + e, code
	}
	out, code := run("echo started")
	must(t, code == 0 && strings.Contains(out, "started"), "block: %s", out)
	note := filepath.Join(s.krDir, "note")
	os.WriteFile(note, []byte(`{"m":"it is `+db+`"}`), 0o600)
	out, _ = run(`curl -sS -H "Authorization: Bearer $OPENAI_API_KEY" -H "Content-Type: application/json" --data-binary @'` + note + `' "$OPENAI_BASE_URL/x"`)
	must(t, strings.Contains(out, "contains DB_PASSWORD"), "not found by its fingerprint: %s", out)
	// Stored by an ocluso that kept no fingerprint: refused with a fix that works.
	tokens := filepath.Join(s.home, ".config", "ocluso", "tokens.json")
	b, _ := os.ReadFile(tokens)
	os.WriteFile(tokens, regexp.MustCompile(`\s*"last_print": "[^"]*",`).ReplaceAll(b, nil), 0o600)
	for range 3 {
		out, code = run("echo started")
		if code == 0 {
			break
		}
		must(t, !strings.Contains(out, "policy"), "mentions a policy that isn't there: %s", out)
		_, fix, ok := strings.Cut(strings.TrimSpace(out), "ocluso run -t ")
		must(t, ok, "no fix: %s", out)
		s.tw("", api, append([]string{"run", "-t"}, strings.Fields(fix)...)...)
	}
	must(t, code == 0, "still refused: %s", out)
	s.tw(randomToken("new", 30), api, "rotate", "DB_PASSWORD")
	out, code = run("echo started")
	must(t, code == 0, "after rotate: %s", out)
}

// Without the second file, agents get no cluster rather than a protected one.
func TestProtectionLost(t *testing.T) {
	s := newSandbox(t)
	realKubectl(t, s)
	one, two := fakeCluster(t), fakeCluster(t)
	crt, key := clientCert(t)
	os.MkdirAll(filepath.Join(s.home, ".kube"), 0o700)
	os.WriteFile(filepath.Join(s.home, ".kube", "config"), []byte(kubeConfig(one, two, randomToken("tok-", 60), crt, key)), 0o600)
	_, e, code := s.tw("", nil, "kube", "protect", "prod")
	must(t, code == 0, "protect: %s", e)
	get := func() string {
		_, e, _ := s.tw("", []string{"CLAUDECODE=1"}, "shim-exec", "kubectl", "--context", "prod", "get", "--raw", "/x")
		return e
	}
	must(t, strings.Contains(get(), "off-limits"), "protected: %s", get())
	dir := filepath.Join(s.home, ".config", "ocluso")
	os.Remove(filepath.Join(dir, "tokens-extra.json"))
	must(t, strings.Contains(get(), "is missing"), "lost: %s", get())
	out, _, _ := s.tw("", nil, "doctor")
	must(t, strings.Contains(out, "kube protect CONTEXT"), "doctor: %s", out)
	os.WriteFile(filepath.Join(dir, "tokens-extra.json"), []byte("{"), 0o600)
	out, _, _ = s.tw("", nil, "doctor")
	must(t, strings.Contains(out, "its second file can't be read") && strings.Contains(out, "bring ~/.config/ocluso/tokens-extra.json back"), "doctor names the wrong file: %s", out)
	os.Remove(filepath.Join(dir, "tokens-extra.json"))
	s.tw("", nil, "kube", "protect", "prod")
	must(t, strings.Contains(get(), "prod") && !strings.Contains(get(), "is missing"), "again: %s", get())
}

// An old process under Homebrew points the shims at its own, deleted version.
func TestShimsHealAfterUpgrade(t *testing.T) {
	s := newSandbox(t)
	s.tw(randomToken("", 30), nil, "add", "X", "--for", "gh")
	shim := filepath.Join(s.home, ".config", "ocluso", "shims", "gh")
	good, _ := os.ReadFile(shim)
	self := filepath.Join(s.home, ".local", "bin", "ocluso")
	keg := filepath.Join(s.root, "Cellar", "ocluso", "0.3.1", "bin", "ocluso")
	for _, left := range []bool{false, true} { // deleted, or still there
		if left {
			os.MkdirAll(filepath.Dir(keg), 0o755)
			os.Symlink("/usr/bin/true", keg)
		}
		os.WriteFile(shim, []byte(strings.ReplaceAll(string(good), self, keg)), 0o755)
		s.tw(`{"tool_name":"Bash","tool_input":{"command":"gh pr list"}}`, nil, "hook", "claude-pre-tool-use")
		now, _ := os.ReadFile(shim)
		must(t, string(now) == string(good), "old version there: %v: %s", left, now)
	}
}
