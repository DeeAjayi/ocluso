package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The app's first screen shows this plan before its one button runs `start --yes`.
func TestStartPlanJSON(t *testing.T) {
	s := newSandbox(t)
	gh, llm, db := randomToken("ghp_", 36), randomToken("zz", 30), randomToken("db", 30)
	os.WriteFile(filepath.Join(s.fakebin, "gh"), []byte("#!/bin/sh\n"), 0o755)
	rc := filepath.Join(s.home, ".bashrc")
	src := "export GITHUB_TOKEN=" + gh + "\nexport MY_API_KEY=" + llm + "\n"
	os.WriteFile(rc, []byte(src), 0o644)
	os.MkdirAll(filepath.Join(s.home, ".cursor"), 0o755)
	os.WriteFile(filepath.Join(s.home, ".cursor", "mcp.json"), []byte(`{"mcpServers":{"db":{"command":"npx","args":["db"],"env":{"DB_API_KEY":"`+db+`"}}}}`), 0o600)

	out, errb, code := s.tw("", nil, "start", "--dry-run", "--json")
	must(t, code == 0, "plan: %s", errb)
	for _, want := range []string{`"name":"GITHUB_TOKEN"`, `"action":"move","commands":["gh"`, `"reason":"no program is linked to it","ask":true,"plain":true`, `"app":"Cursor"`, `"guess":[`, `"tools":["shell"`, `"server":"db"`, `"keys":["DB_API_KEY"]`} {
		must(t, strings.Contains(out, want), "no %s in %s", want, out)
	}
	proj := filepath.Join(s.home, "proj")
	os.MkdirAll(proj, 0o755)
	os.WriteFile(filepath.Join(proj, ".env"), []byte("PAY_API_KEY="+randomToken("p", 30)+"\n"), 0o600)
	inProj, errb, _ := s.run(proj, "", s.env(), twBin, "start", "--dry-run", "--json")
	must(t, strings.Contains(inProj, `"vars":["PAY_API_KEY"]`), "this folder: %s %s", inProj, errb)
	b, _ := os.ReadFile(rc)
	must(t, string(b) == src, "a preview changed the file")
	_, errb, code = s.tw("", nil, "start", "--json")
	must(t, code != 0 && strings.Contains(errb, "--dry-run"), "start --json ran: %s", errb)
	for _, v := range []string{gh, llm, db} {
		must(t, !strings.Contains(out, v), "the plan holds a value")
	}
}

func TestDetect(t *testing.T) {
	s := newSandbox(t)
	gh, other := randomToken("ghp_", 36), randomToken("zz", 30)
	os.WriteFile(filepath.Join(s.fakebin, "gh"), []byte("#!/bin/sh\n"), 0o755)
	out, errb, code := s.tw(gh+"\n", nil, "_detect")
	must(t, code == 0 && strings.Contains(out, `"label":"GitHub"`) && strings.Contains(out, `"name":"GITHUB_TOKEN","commands":["gh"`), "detect: %s %s", out, errb)
	for _, v := range []string{other, ""} {
		out, _, code = s.tw(v, nil, "_detect")
		must(t, code == 0 && strings.TrimSpace(out) == "{}", "unknown: %s", out)
	}

	// A reference to another secret manager is no key.
	for in, want := range map[string]string{"op://Private/GitHub/token": `{"source":"1Password"}`, "vault://secret/app#STRIPE_KEY": `{"name":"STRIPE_KEY","source":"HashiCorp Vault"}`, "postgres://me:pw@localhost/db": "{}"} {
		out, _, _ = s.tw(in, nil, "_detect")
		must(t, strings.TrimSpace(out) == want, "%s: %s", in, out)
	}

	// A second GitHub key needs another name, and gh keeps the first.
	s.tw(gh, nil, "add", "GITHUB_TOKEN")
	out, _, _ = s.tw(randomToken("ghp_", 36), nil, "_detect")
	must(t, strings.Contains(out, `"name":"GITHUB_TOKEN_2","taken":"GITHUB_TOKEN"`), "second: %s", out)
	s.assertNoLeak(gh)
	s.assertNoLeak(other)
}
