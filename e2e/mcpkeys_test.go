package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPKeys(t *testing.T) {
	s := newSandbox(t)
	v1, v2 := randomToken("", 30)+"1a", randomToken("sbp_", 40)+"2b"
	// A stand-in server: answers one request, proving it got both keys.
	os.WriteFile(filepath.Join(s.fakebin, "fakemcp"), []byte(`#!/bin/sh
read line
h=$(printf '%s' "$ONE_API_KEY" | shasum -a 256 2>/dev/null || printf '%s' "$ONE_API_KEY" | sha256sum); g=$(printf '%s' "$2" | shasum -a 256 2>/dev/null || printf '%s' "$2" | sha256sum)
echo "{\"got\":$line,\"env\":\"${h%% *}\",\"arg\":\"${g%% *}\",\"mode\":\"$MODE\",\"echo\":\"$2\"}"
cat >/dev/null
`), 0o755)
	cfg := filepath.Join(s.home, ".cursor", "mcp.json")
	os.MkdirAll(filepath.Dir(cfg), 0o755)
	src := `{"mcpServers": {"one": {"command": "fakemcp", "args": ["--access-token", "` + v2 + `"], "env": {"ONE_API_KEY": "` + v1 + `", "MODE": "fast"}}}}`
	os.WriteFile(cfg, []byte(src), 0o600)
	_, errb, code := s.tw("", nil, "setup", "--yes", "--only", "cursor") // keeps a copy of the file
	must(t, code == 0, "setup: %s", errb)
	s.tw("someone-elses-value", nil, "add", "ONE_API_KEY") // the obvious name is taken

	out, _, code := s.tw("", nil, "mcp-keys")
	must(t, code == 0 && strings.Contains(out, "one") && strings.Contains(out, "ONE_API_KEY, access-token"), "list: %s", out)
	_, errb, code = s.tw("", []string{"CLAUDECODE=1"}, "mcp-keys", "move", "--yes")
	must(t, code != 0 && strings.Contains(errb, "not available to AI agents"), "agent: %s", errb)
	_, errb, code = s.tw("", nil, "mcp-keys", "move")
	must(t, code != 0 && strings.Contains(errb, "--yes"), "no tty: %s", errb)
	_, errb, code = s.tw("", nil, "mcp-keys", "move", "nope", "--yes")
	must(t, code != 0 && strings.Contains(errb, "nope"), "unknown server: %s", errb)
	out, errb, code = s.tw("", nil, "mcp-keys", "move", "--yes")
	must(t, code == 0 && strings.Contains(out, "stored as ONE_ONE_API_KEY, ACCESS_TOKEN"), "move: %s %s", out, errb)

	// Start the server exactly as the app would, agent markers included.
	b, _ := os.ReadFile(cfg)
	var doc struct {
		S map[string]struct {
			Command string
			Args    []string
			Env     map[string]string
		} `json:"mcpServers"`
	}
	must(t, json.Unmarshal(b, &doc) == nil && doc.S["one"].Env["MODE"] == "fast" && doc.S["ocluso"].Command != "", "config: %s", b)
	one := doc.S["one"]
	out, errb, code = s.run(s.home, "{\"id\":1}\n", s.env("CURSOR_AGENT=1", "MODE="+one.Env["MODE"], "ONE_API_KEY="+one.Env["ONE_API_KEY"]), one.Command, one.Args...)
	var res map[string]any
	must(t, code == 0 && json.Unmarshal([]byte(out), &res) == nil, "server: %d %s %s", code, out, errb)
	must(t, res["env"] == sha(v1) && res["arg"] == sha(v2) && res["mode"] == "fast" && res["echo"] == v2, "server got: %v", res)
	// mcp-run only starts recorded servers: it can't put a key into another command.
	_, errb, code = s.run(s.home, "", s.env("K={{ocluso:ACCESS_TOKEN}}"), twBin, "mcp-run", "--", "sh", "-c", "echo $K")
	must(t, code != 0 && strings.Contains(errb, "not an MCP server you approved"), "arbitrary command: %s", errb)
	s.outputs = nil // the stand-in echoes its argument on purpose: mcp-run becomes the server, so nothing masks it
	s.tw("", nil, "edit", "ACCESS_TOKEN", "--no-agents")
	_, errb, code = s.run(s.home, "", s.env("CURSOR_AGENT=1"), one.Command, one.Args...)
	must(t, code != 0 && strings.Contains(errb, "off-limits"), "off-limits token: %s", errb)
	out, _, _ = s.tw("", nil, "mcp-keys")
	must(t, strings.Contains(out, "No keys found"), "after: %s", out)
	out, _, _ = s.tw("", nil, "teardown", "--yes")
	must(t, strings.Contains(out, "still start through ocluso") && strings.Contains(out, "one"), "teardown note: %s", out)
	s.assertNoLeak(v1) // config, setup's copy, audit log and output
	s.assertNoLeak(v2)
}
