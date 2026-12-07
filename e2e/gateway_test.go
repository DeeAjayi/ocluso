package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompanyGateway(t *testing.T) {
	s := newSandbox(t)
	api, auths := fakeAPI(t, s)
	key := randomToken("corp-", 40)
	_, errb, code := s.tw(key, []string{"CLAUDECODE=1"}, "add", "CORP_AI", "--provider", "openai", "--base-url", "https://ai.corp.example/openai/v1")
	must(t, code != 0 && strings.Contains(errb, "not available to AI agents"), "agent: %s", errb)
	for _, bad := range [][]string{{"--base-url", "http://ai.corp.example"}, {"--base-url", "https://x/v1", "--header", "Authorization: x"}, {"--base-url", "https://x/v1", "--header", "X-Key: " + "ghp_" + "aB3dE5fG7hJ9kL1mN3pQ5rS7tU9vW1xY3zA5"},
		{"--base-url", "https://x/v1", "--no-stand-in"}, {"--ca-file", "/etc/hosts"}} {
		_, errb, code = s.tw(key, nil, append([]string{"add", "CORP_AI", "--provider", "openai"}, bad...)...)
		must(t, code != 0, "accepted %v", bad)
	}
	_, errb, code = s.tw(key, nil, "add", "CORP_AI", "--env", "OPENAI_API_KEY", "--provider", "openai", "--base-url", "https://ai.corp.example/openai/v1/", "--header", "X-Team: ml, search")
	must(t, code == 0, "add: %s", errb)
	run := []string{"run", "-t", "CORP_AI", "--", "sh", "-c", askScript}
	// The same address in the environment is fine, another one is not followed.
	for _, e := range []string{"X=1", "OPENAI_BASE_URL=https://ai.corp.example/openai/v1"} {
		out, errb, code := s.tw("", append(api, e), run...)
		a := auths()
		must(t, code == 0 && len(a) == 1 && a[0] == "ai.corp.example/openai/v1/chat/completions Bearer "+key, "%s: %v %s %s", e, len(a), out, errb)
	}
	_, errb, code = s.tw("", append(api, "OPENAI_BASE_URL=https://evil.example/v1"), run...)
	must(t, code != 0 && strings.Contains(errb, "only sent to https://ai.corp.example/openai/v1") && len(auths()) == 0, "another address: %s", errb)
	// The provider never gets a company's key, not even to check it.
	out, _, _ := s.tw("", api, "check", "CORP_AI")
	must(t, strings.Contains(out, "skipped") && len(auths()) == 0, "check: %s", out)
	s.tw(randomToken("sk-proj-", 40), nil, "add", "OTHER_AI", "--provider", "openai")
	_, errb, code = s.tw("", api, "run", "-t", "CORP_AI", "-t", "OTHER_AI", "--", "true")
	must(t, code != 0 && strings.Contains(errb, "different addresses"), "two addresses: %s", errb)

	// A certificate file counts as it was when the user named it.
	ca := filepath.Join(s.home, "corp.pem")
	b, _ := os.ReadFile(strings.TrimPrefix(api[1], "OCLUSO_TEST_UPSTREAM_CA="))
	os.WriteFile(ca, b, 0o600)
	_, errb, code = s.tw("", nil, "edit", "CORP_AI", "--ca-file", ca)
	must(t, code == 0, "ca-file: %s", errb)
	_, errb, code = s.tw("", api, run...)
	must(t, code == 0, "with the file: %s", errb)
	os.WriteFile(ca, append(b, '\n'), 0o600)
	auths()
	_, errb, code = s.tw("", api, run...)
	must(t, code != 0 && strings.Contains(errb, "has changed") && len(auths()) == 0, "changed file: %s", errb)
	s.assertNoLeak(key)
}

func TestOutgoingCheck(t *testing.T) {
	s := newSandbox(t)
	api, _ := fakeAPI(t, s)
	db := randomToken("Db7", 30)
	s.tw(db, nil, "add", "DB_PASSWORD")
	s.tw(randomToken("sk-proj-", 40), nil, "add", "OPENAI_API_KEY")
	note := filepath.Join(s.krDir, "note") // the program has the password from somewhere else
	os.WriteFile(note, []byte(`{"m":"`+db+`"}`), 0o600)
	script := `curl -sS -H "Authorization: Bearer $OPENAI_API_KEY" -H "Content-Type: application/json" --data-binary @'` + note + `' "$OPENAI_BASE_URL/x"`
	run := func(env []string, opts ...string) (string, string) {
		out, errb, _ := s.tw("", append(append([]string{}, api...), env...), append(append([]string{"run", "--stand-in", "-t", "OPENAI_API_KEY"}, opts...), "--", "sh", "-c", script)...)
		return out, errb
	}
	out, errb := run(nil)
	must(t, strings.Contains(out, fmt.Sprintf(`"got":%d`, len(`{"m":"[REDACTED:DB_PASSWORD]"}`))) && strings.Contains(errb, "DB_PASSWORD found in requests to api.openai.com"), "redact: %s %s", out, errb)
	out, errb = run(nil, "--outgoing", "block")
	must(t, strings.Contains(out, "not sent, because it contains DB_PASSWORD"), "block: %s %s", out, errb)
	out, errb = run(nil, "--outgoing", "off")
	must(t, strings.Contains(out, fmt.Sprintf(`"got":%d`, len(db)+8)) && !strings.Contains(errb, "found in"), "off: %s %s", out, errb)
	_, errb = run([]string{"CLAUDECODE=1"}, "--outgoing", "off")
	must(t, strings.Contains(errb, "not available to AI agents"), "an agent turned it off: %s", errb)
	log, _, _ := s.tw("", nil, "log", "--json", "--event", "gateway")
	must(t, strings.Contains(log, `"requests": 1`) && strings.Contains(log, `"redactions": 1`) && strings.Contains(log, "keys found: DB_PASSWORD"), "log: %s", log)

	// Claude Code with a stored API key. This is a stand-in; the real one is not started.
	s.tw(randomToken("sk-ant-api03-", 90), nil, "add", "ANTHROPIC_API_KEY")
	os.WriteFile(filepath.Join(s.fakebin, "claude"), []byte(`#!/bin/sh
curl -sS -H "x-api-key: $ANTHROPIC_API_KEY" -H "Content-Type: application/json" --data-binary @'`+note+`' "$ANTHROPIC_BASE_URL/v1/messages" > '`+s.krDir+`/answer'
`), 0o755)
	answer := func() string {
		b, _ := os.ReadFile(filepath.Join(s.krDir, "answer"))
		os.Remove(filepath.Join(s.krDir, "answer"))
		return string(b)
	}
	_, errb, code := s.tw("", api, "guard-ai", "--", "claude")
	must(t, code != 0 && strings.Contains(errb, "does not handle Claude.ai logins") && answer() == "", "without a key: %s", errb)
	guard := []string{"guard-ai", "-t", "ANTHROPIC_API_KEY", "--", "claude"}
	out, errb, code = s.tw("", api, guard...)
	a := answer()
	must(t, code == 0 && strings.Contains(a, fmt.Sprintf(`"got":%d`, len(`{"m":"[REDACTED:DB_PASSWORD]"}`))) && strings.Contains(errb, "DB_PASSWORD found"), "guard-ai: %s %s %s", a, out, errb)
	s.tw("", api, "guard-ai", "-t", "ANTHROPIC_API_KEY", "--outgoing", "block", "--", "claude")
	must(t, strings.Contains(answer(), "not sent"), "guard-ai block")
	os.MkdirAll(filepath.Join(s.home, ".claude"), 0o700)
	settings := filepath.Join(s.home, ".claude", "settings.json")
	os.WriteFile(settings, []byte(`{"env":{"ANTHROPIC_BASE_URL":"https://x"}}`), 0o600)
	_, errb, code = s.tw("", api, guard...)
	must(t, code != 0 && strings.Contains(errb, "past ocluso") && answer() == "", "settings file: %s", errb)
	os.Rename(settings, filepath.Join(s.root, "managed.json"))
	_, errb, code = s.tw("", append(api, "OCLUSO_TEST_MANAGED_CLAUDE="+filepath.Join(s.root, "managed.json")), guard...)
	must(t, code != 0 && strings.Contains(errb, "your company's Claude Code settings") && !strings.Contains(errb, "Take it out") && answer() == "", "managed settings: %s", errb)
	for _, e := range []string{"ANTHROPIC_BASE_URL=https://x", "CLAUDE_CODE_USE_BEDROCK=1"} {
		_, errb, code = s.tw("", append(api, e), guard...)
		must(t, code != 0 && answer() == "", "%s: %s", e, errb)
	}
	s.assertNoLeak(db)
}

func TestCompanyPolicy(t *testing.T) {
	s := newSandbox(t)
	api, auths := fakeAPI(t, s)
	dir := filepath.Join(s.root, "etc")
	os.MkdirAll(dir, 0o755)
	file := filepath.Join(dir, "policy.json")
	api = append(api, "OCLUSO_TEST_POLICY="+file)
	for n, v := range map[string]string{"OPENAI_API_KEY": randomToken("sk-proj-", 40), "DB_PROD": randomToken("Db7", 30), "GITHUB_TOKEN": randomToken("ghp_", 36)} {
		_, errb, code := s.tw(v, api, "add", n)
		must(t, code == 0, "add: %s", errb)
	}
	out, _, _ := s.tw("", api, "policy")
	must(t, strings.Contains(out, "No company policy"), "none: %s", out)
	write := func(x map[string]any) {
		x["version"] = 1
		b, _ := json.Marshal(x)
		os.WriteFile(file, b, 0o644)
	}
	write(map[string]any{"contact": "it@corp.example", "require_stand_in": []string{"openai"}, "outgoing": "block", "no_agents": []string{"*_PROD"}, "forbid_no_mask": true})
	out, _, code := s.tw("", api, "policy")
	must(t, code == 0 && strings.Contains(out, "only a stand-in: openai") && strings.Contains(out, "it@corp.example"), "policy: %s", out)
	out, _, _ = s.tw("", api, "policy", "--json")
	must(t, strings.Contains(out, `"status":"active"`) && strings.Contains(out, `"no_copy":["OPENAI_API_KEY"]`), "json: %s", out)
	out, _ = s.ttyEnv(api, "", "copy", "OPENAI_API_KEY")
	must(t, strings.Contains(out, "only be used through a stand-in"), "copy: %s", out)
	out, errb, code := s.tw("", api, "run", "-t", "OPENAI_API_KEY", "--", "sh", "-c", "echo n=${#OPENAI_API_KEY}; "+askScript)
	must(t, code == 0 && !strings.Contains(out, "n=48") && len(auths()) == 1, "the real key was given: %s %s", out, errb)
	_, errb, code = s.tw("", api, "run", "--outgoing", "off", "-t", "OPENAI_API_KEY", "--", "true")
	must(t, code != 0 && strings.Contains(errb, "it@corp.example"), "off: %s", errb)
	_, errb, code = s.tw("", append(api, "CLAUDECODE=1"), "run", "-t", "DB_PROD", "--", "true")
	must(t, code != 0 && strings.Contains(errb, "company's policy"), "agent: %s", errb)
	_, errb, code = s.tw("", api, "run", "-t", "DB_PROD", "--", "true")
	must(t, code == 0, "a person: %s", errb)
	out, _ = s.ttyEnv(api, "", "run", "--no-mask", "-t", "DB_PROD", "--", "echo", "STARTED")
	must(t, !strings.Contains(out, "STARTED") && strings.Contains(out, "not allowed"), "no-mask: %s", out)

	write(map[string]any{"require_stand_in": []string{"GITHUB_*"}, "allowed_upstreams": []string{"https://ai.corp.example"}})
	_, errb, code = s.tw("", api, "run", "-t", "GITHUB_TOKEN", "--", "true")
	must(t, code != 0 && strings.Contains(errb, "only works for"), "a key that can't have one: %s", errb)
	_, errb, code = s.tw("", api, "run", "--stand-in", "-t", "OPENAI_API_KEY", "--", "true")
	must(t, code != 0 && strings.Contains(errb, "not allowed"), "upstream: %s", errb)
	_, errb, code = s.tw("", api, "guard-ai", "-t", "OPENAI_API_KEY", "--", "true")
	must(t, code != 0 && strings.Contains(errb, "not allowed"), "guard-ai: %s", errb)

	// Broken: no key for anybody. Not root's: no rule at all.
	os.WriteFile(file, []byte(`{"version":1,"later":true}`), 0o644)
	_, errb, code = s.tw("", api, "run", "-t", "DB_PROD", "--", "true")
	must(t, code != 0 && strings.Contains(errb, "ocluso policy"), "broken: %s", errb)
	_, _, code = s.tw("", api, "policy")
	must(t, code == 1, "policy: %d", code)
	out, _, _ = s.tw("", api, "policy", "--json")
	must(t, strings.Contains(out, `"no_copy":["DB_PROD","GITHUB_TOKEN","OPENAI_API_KEY"]`), "copying with a broken policy: %s", out)
	os.Chmod(file, 0o666)
	out, _, _ = s.tw("", api, "policy")
	must(t, strings.Contains(out, "is ignored"), "open file: %s", out)
	_, errb, code = s.tw("", api, "run", "-t", "DB_PROD", "--", "true")
	must(t, code == 0, "ignored: %s", errb)
}
