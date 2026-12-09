package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// hook runs the command a tool's settings hold for an event, as that tool would.
func (s *sandbox) hook(file string, path []any, input string) (map[string]any, string) {
	s.t.Helper()
	b, err := os.ReadFile(filepath.Join(s.home, file))
	must(s.t, err == nil, "%v", err)
	var v any
	must(s.t, json.Unmarshal(b, &v) == nil, "%s: %s", file, b)
	for _, k := range path {
		switch x := k.(type) {
		case string:
			v = v.(map[string]any)[x]
		case int:
			v = v.([]any)[x]
		}
	}
	out, errb, code := s.run(s.home, input, s.env(), "/bin/sh", "-c", v.(string))
	must(s.t, code == 0, "hook %s: %d %s", file, code, errb)
	var m map[string]any
	json.Unmarshal([]byte(out), &m)
	return m, out
}

func TestEveryToolIsGuarded(t *testing.T) {
	s := newSandbox(t)
	s.tw(randomToken("ghp_", 36), nil, "add", "GITHUB_TOKEN", "--for", "gh")
	for _, d := range []string{".copilot", ".config/devin", ".config/Code/User", ".cursor", ".junie"} {
		os.MkdirAll(filepath.Join(s.home, d), 0o755)
	}
	s.write(".gemini/settings.json", "{}")
	_, errb, code := s.tw("", nil, "setup", "--yes")
	must(t, code == 0, "setup: %s", errb)
	cmd := func(c string) string { b, _ := json.Marshal(c); return string(b) }
	for command, deny := range map[string]bool{"echo $GITHUB_TOKEN": true, "gh pr list": false} {
		m, out := s.hook(".gemini/settings.json", []any{"hooks", "BeforeTool", 0, "hooks", 0, "command"}, `{"tool_name":"run_shell_command","tool_input":{"command":`+cmd(command)+`}}`)
		must(t, (m["decision"] == "deny") == deny && m != nil, "gemini %s: %s", command, out)
		m, out = s.hook(".config/devin/config.json", []any{"hooks", "PreToolUse", 0, "hooks", 0, "command"}, `{"tool_name":"exec","tool_input":{"command":`+cmd(command)+`}}`)
		must(t, (m["decision"] == "block") == deny, "devin %s: %s", command, out)
		m, out = s.hook(".junie/config.json", []any{"hooks", "PreToolUse", 0, "hooks", 0, "command"}, `{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":`+cmd(command)+`}}`)
		must(t, (m["decision"] == "block") == deny && (deny == (m != nil)), "junie %s: %s", command, out)
		for _, in := range []string{`{"toolName":"bash","toolArgs":` + cmd(`{"command":`+cmd(command)+`}`) + `}`, `{"toolName":"bash","toolArgs":{"command":` + cmd(command) + `}}`,
			`{"tool_name":"run_in_terminal","tool_input":{"command":` + cmd(command) + `}}`} {
			m, out = s.hook(".copilot/hooks/ocluso.json", []any{"hooks", "preToolUse", 0, "bash"}, in)
			must(t, (m["permissionDecision"] == "deny") == deny && m != nil, "copilot %s: %s", in, out)
		}
	}
	m, _ := s.hook(".gemini/settings.json", []any{"hooks", "BeforeTool", 0, "hooks", 0, "command"}, `{"tool_name":"replace","tool_input":{"file_path":"`+s.home+`/.gemini/settings.json","old_string":"gemini-before-tool","new_string":"x","allow_multiple":true}}`)
	must(t, m["decision"] == "deny", "an agent must not switch its guard off: %v", m)
	// Copilot refuses every tool if a hook fails, so a missing ocluso must be no failure.
	b, _ := os.ReadFile(filepath.Join(s.home, ".copilot/hooks/ocluso.json"))
	s.write(".copilot/hooks/ocluso.json", strings.ReplaceAll(string(b), filepath.Join(s.home, ".local"), "/gone"))
	s.hook(".copilot/hooks/ocluso.json", []any{"hooks", "preToolUse", 0, "bash"}, "{}")
}

func TestMCPAdd(t *testing.T) {
	s := newSandbox(t)
	out, _, code := s.tw("", nil, "mcp", "add")
	must(t, code == 0 && strings.Contains(out, "ocluso mcp add --file") && strings.Contains(out, `"ocluso": {"command": `), "how: %s", out)
	out, _, code = s.tw("", nil, "mcp", "add", "notepad")
	must(t, code == 0 && strings.Contains(out, "doesn't know notepad"), "unknown: %s", out)
	_, errb, code := s.tw("", nil, "mcp", "add", "claude-desktop", "--yes")
	must(t, code != 0 && strings.Contains(errb, "Open it once"), "absent: %s", errb)
	os.MkdirAll(filepath.Join(s.home, ".config/Claude"), 0o755)
	_, errb, code = s.tw("", []string{"CLAUDECODE=1"}, "mcp", "add", "claude-desktop", "--yes")
	must(t, code != 0 && strings.Contains(errb, "not available to AI agents"), "agent: %s", errb)
	_, errb, code = s.tw("", nil, "mcp", "add", "Claude Desktop", "--yes")
	b, _ := os.ReadFile(filepath.Join(s.home, ".config/Claude/claude_desktop_config.json"))
	must(t, code == 0 && strings.Contains(string(b), `"claude-desktop"`), "desktop: %s %s", errb, b)

	src := `{"theme":"dark","mcpServers":{"a":{"command":"x"}}}`
	f := s.write("other app/mcp.json", src)
	_, errb, code = s.tw("", nil, "mcp", "add", "--file", f)
	must(t, code != 0 && strings.Contains(errb, "--yes"), "no tty: %s", errb)
	_, errb, code = s.tw("", nil, "mcp", "add", "--file", f, "--yes")
	must(t, code == 0, "file: %s", errb)
	out, _, _ = s.tw("", nil, "mcp", "add", "--file", f, "--yes")
	must(t, strings.Contains(out, "already in"), "twice: %s", out)
	_, errb, code = s.tw("", nil, "teardown", "--only", "mcp", "--yes")
	b, _ = os.ReadFile(f)
	must(t, code == 0 && string(b) == src, "undo: %s %s", errb, b)
	b, _ = os.ReadFile(filepath.Join(s.home, ".config/Claude/claude_desktop_config.json"))
	must(t, strings.Contains(string(b), "ocluso"), "the rest must stay: %s", b)
	for _, bad := range [][2]string{{"a.yaml", "a: 1"}, {"b.json", "{ broken"}, {"c.json", `{"mcpServers":{"ocluso":{"command":"mine"}}}`}} {
		p := s.write(bad[0], bad[1])
		_, errb, code = s.tw("", nil, "mcp", "add", "--file", p, "--yes")
		b, _ = os.ReadFile(p)
		must(t, code != 0 && errb != "" && string(b) == bad[1], "%s: %s", bad[0], errb)
	}
}

// A command fails for want of a key: one hint, once per key and session.
func TestMissingKeyHint(t *testing.T) {
	s := newSandbox(t)
	os.MkdirAll(filepath.Join(s.home, ".claude"), 0o755)
	s.tw(randomToken("", 40)+"1a", nil, "add", "STORED_API_KEY")
	s.tw(randomToken("", 40)+"1b", nil, "add", "MINE_TOKEN", "--no-agents")
	s.tw(randomToken("", 40)+"1c", nil, "add", "lab", "--env", "GITLAB_TOKEN", "--for", "glab")
	_, errb, code := s.tw("", nil, "setup", "--yes")
	must(t, code == 0, "setup: %s", errb)
	c := startClaude(s, s.root)
	fail := func(session, command, output string) string {
		t.Helper()
		in, _ := json.Marshal(map[string]any{"session_id": session, "hook_event_name": "PostToolUseFailure", "tool_name": "Bash", "tool_input": map[string]any{"command": command}, "error": "Exit code 1\n" + output})
		hs := c.hooks("PostToolUseFailure", "Bash")
		must(t, len(hs) == 1, "hooks: %v", hs)
		out, _, code := s.run(s.root, string(in), c.baseEnv(), "/bin/sh", "-c", hs[0])
		var r struct {
			H struct {
				Event   string `json:"hookEventName"`
				Context string `json:"additionalContext"`
			} `json:"hookSpecificOutput"`
		}
		json.Unmarshal([]byte(out), &r)
		must(t, code == 0 && (out == "" || r.H.Event == "PostToolUseFailure"), "hook: %s", out)
		return r.H.Context
	}
	for i, x := range [][3]string{
		{"gh pr list", "To get started with GitHub CLI, please run:  gh auth login", "request_token for GITHUB_TOKEN"},
		{"python app.py", "KeyError: OPENAI_API_KEY environment variable is not set", "request_token for OPENAI_API_KEY"},
		{"node x.js", "Error: Please set the STRIPE_SECRET_KEY", "request_token for STRIPE_SECRET_KEY"},
		{"node x.js", "Error: missing required environment variable: FOO_TOKEN", "request_token for FOO_TOKEN"},
		{"git push", "fatal: could not read Username for 'https://github.com': terminal prompts disabled", "request_token for GITHUB_TOKEN"},
		{"python app.py", "STORED_API_KEY is required", "ocluso run -t STORED_API_KEY"},
		{"./x", "MINE_TOKEN is missing", "Ask them to run the command themselves"},
		{"cd a && glab mr list", "GET https://gitlab.com/api/v4/user: 401 Unauthorized", "ocluso rotate lab"},
		{"make test", "FAIL: expected 3, got 4", ""},
		{"psql -f a.sql", "ERROR: PRIMARY_KEY is missing", ""},
		{"curl https://x.dev", "HTTP/1.1 401 Unauthorized", ""}, // whose key? unknown
		{"cat notes", "the cache key is missing, token not found", ""},
	} {
		got := fail("s"+string(rune('a'+i)), x[0], x[1])
		must(t, (got == "") == (x[2] == "") && strings.Contains(got, x[2]), "%v: %q", x, got)
		must(t, got == "" || !strings.Contains(got, "request_token") || strings.Contains(got, "Never ask for a key in the chat"), "%q", got)
	}
	must(t, fail("sa", "gh pr list", "please run:  gh auth login\nBad credentials") == "", "said twice in one session")
	must(t, fail("new", "gh pr list", "To get started with GitHub CLI, please run:  gh auth login") != "", "a new session may be told again")
	must(t, fail("", "gh pr list", "To get started with GitHub CLI, please run:  gh auth login") == "", "no session, no hint")
	// Tools that report every command only get a hint when it failed.
	for in, want := range map[string]bool{
		`{"session_id":"g1","tool_input":{"command":"./x"},"tool_response":{"llmContent":"Output: FOO_TOKEN is not set\nExit Code: 1"}}`:     true,
		`{"session_id":"g2","tool_input":{"command":"./x"},"tool_response":{"llmContent":"Output: FOO_TOKEN is not set\nExit Code: 0"}}`:     false,
		`{"conversation_id":"g3","tool_input":{"command":"./x"},"tool_output":"{\"exitCode\":2,\"stderr\":\"FOO_TOKEN is not set\"}"}`:       true,
		`{"conversation_id":"g4","tool_input":{"command":"./x"},"tool_output":"{\"exitCode\":0,\"stdout\":\"FOO_TOKEN is not set\"}"}`:       false,
		`{"conversation_id":"g5","tool_input":{"command":"./x"},"failure_type":"error","error_message":"FOO_TOKEN is not set"}`:              true,
		`{"conversation_id":"g6","tool_input":{"command":"./x"},"failure_type":"permission_denied","error_message":"FOO_TOKEN not set"}`:     false,
		`{"session_id":"g7","tool_input":{"command":"./x"},"tool_response":"Process exited with code 1\nOutput:\nerror: FOO_TOKEN not set"}`: true,
	} {
		out, _, _ := s.run(s.home, in, s.env(), twBin, "hook", "cursor-after-tool")
		must(t, strings.Contains(out, "FOO_TOKEN") == want, "%s: %s", in, out)
	}
}

// The user pastes a key into the chat: it is stopped, not stored, not repeated.
func TestKeyInTheChat(t *testing.T) {
	s := newSandbox(t)
	os.MkdirAll(filepath.Join(s.home, ".claude"), 0o755)
	mine, pat := randomToken("", 40)+"1a", randomToken("ghp"+"_", 36)
	s.tw(mine, nil, "add", "MY_KEY")
	_, errb, code := s.tw("", nil, "setup", "--yes")
	must(t, code == 0, "setup: %s", errb)
	c := startClaude(s, s.root)
	send := func(prompt string) (bool, string, map[string]any) {
		t.Helper()
		in, _ := json.Marshal(map[string]any{"session_id": "x", "hook_event_name": "UserPromptSubmit", "prompt": prompt})
		hs := c.hooks("UserPromptSubmit", "")
		must(t, len(hs) == 1, "hooks: %v", hs)
		out, _, code := s.run(s.root, string(in), c.baseEnv(), "/bin/sh", "-c", hs[0])
		var r map[string]any
		json.Unmarshal([]byte(out), &r)
		reason, _ := r["reason"].(string)
		must(t, code == 0 && (out == "" || r != nil), "hook: %d %s", code, out)
		return r["decision"] == "block", reason, r
	}
	blocked, why, r := send("use " + pat + " for the PR")
	must(t, blocked && strings.Contains(why, "ocluso add NAME") && strings.Contains(why, "ocluso:allow") && strings.Contains(why, "history"), "known format: %s", why)
	h, _ := r["hookSpecificOutput"].(map[string]any)
	must(t, h["suppressOriginalPrompt"] == true, "the message must not be shown again: %v", r)
	blocked, why, _ = send("my key is:\n`" + mine + "`")
	must(t, blocked && strings.Contains(why, "your MY_KEY") && strings.Contains(why, "without seeing it"), "stored: %s", why)
	for _, ok := range []string{"please open a PR", "use " + pat + " ocluso:allow", "see commit 3f2a9c1b7e5d4a6f8b0c1d2e3f4a5b6c7d8e9f00", "<task-notification>" + pat, "", "what does GITHUB_TOKEN do? ghp_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"} {
		blocked, why, _ = send(ok)
		must(t, !blocked, "%.30s: %s", ok, why)
	}
	for hook, want := range map[string]string{"codex-prompt": `"decision":"block"`, "gemini-prompt": `"decision":"deny"`, "cursor-prompt": `"continue":false`} {
		in, _ := json.Marshal(map[string]any{"prompt": "here: " + pat})
		out, _, code := s.run(s.home, string(in), s.env(), twBin, "hook", hook)
		must(t, code == 0 && strings.Contains(out, want), "%s: %s", hook, out)
		out, _, code = s.run(s.home, `{"prompt":"hello"}`, s.env(), twBin, "hook", hook)
		must(t, code == 0 && !strings.Contains(out, want), "%s: %s", hook, out)
	}
	s.assertNoLeak(pat) // not in the log, the answers or ocluso's folder
	s.assertNoLeak(mine)
}

// The whole way: a command needs a key, the agent asks, the user answers the
// dialog, the command runs.
func TestAgentAsksForAMissingKey(t *testing.T) {
	s := newSandbox(t)
	v := randomToken("", 40) + "1a"
	asked := filepath.Join(s.root, "asked")
	s.write(filepath.Join(s.fakebin, "ask"), "#!/bin/sh\nprintf '%s' \"$2\" > "+asked+"\necho "+v+"\n")
	os.Chmod(filepath.Join(s.fakebin, "ask"), 0o755)
	c := startMCP(t, s, "OCLUSO_DIALOG="+filepath.Join(s.fakebin, "ask"))
	c.call(1, "run_command", map[string]any{"command": "apicall", "tokens": []string{"STRIPE_API_KEY"}})
	r, isErr := c.structured(1, 10*time.Second)
	msg, _ := r["output"].(string)
	must(t, isErr && strings.Contains(msg, "request_token for STRIPE_API_KEY") && strings.Contains(msg, "Never ask for a key in the chat"), "missing: %v", r)
	c.call(2, "request_token", map[string]any{"name": "STRIPE_API_KEY", "reason": "list your payments", "command": "apicall --token=abcdef123456 x", "provider": "custom"})
	r, isErr = c.structured(2, 20*time.Second)
	must(t, !isErr && r["status"] == "stored", "stored: %v", r)
	b, _ := os.ReadFile(asked)
	for _, want := range []string{"Needed for: apicall", "list your payments"} {
		must(t, strings.Contains(string(b), want), "dialog lacks %q: %s", want, b)
	}
	must(t, !strings.Contains(string(b), "abcdef123456"), "dialog: %s", b)
	c.call(3, "run_command", map[string]any{"command": "test ${#STRIPE_API_KEY} = 42 && echo fine", "tokens": []string{"STRIPE_API_KEY"}})
	r, isErr = c.structured(3, 10*time.Second)
	must(t, !isErr && strings.Contains(r["output"].(string), "fine"), "run: %v", r)
	os.Remove(asked)
	os.Remove(filepath.Join(s.fakebin, "ask"))

	// Nobody at the screen: the exact command instead.
	c = startMCP(t, s, "SSH_CONNECTION=1.2.3.4 5 6.7.8.9 22")
	c.call(1, "request_token", map[string]any{"name": "gh-work", "reason": "x", "env": []string{"GITHUB_TOKEN"}, "commands": []string{"gh"}})
	r, _ = c.structured(1, 10*time.Second)
	must(t, r["status"] == "unavailable" && strings.Contains(r["message"].(string), "ocluso add gh-work --env GITHUB_TOKEN --for gh"), "no screen: %v", r)
	s.outputs = nil
}

// Claude Desktop starts servers in / with a short PATH.
func TestMCPFromADesktopApp(t *testing.T) {
	s := newSandbox(t)
	s.write(".local/bin/mytool", "#!/bin/sh\necho found in $PWD\n")
	os.Chmod(filepath.Join(s.home, ".local/bin/mytool"), 0o755)
	in := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"run_command","arguments":{"command":"mytool"}}}` + "\n"
	out, errb, code := s.run("/", in, append(s.env("OCLUSO_AGENT=claude-desktop"), "PATH=/usr/bin:/bin:/usr/sbin:/sbin"), twBin, "mcp")
	must(t, code == 0 && strings.Contains(out, "found in "+s.home), "%s %s", out, errb)
}

// A new user's computer: one broken settings file, one with comments, a
// read-only folder, two setups at once. Everything else works, and teardown
// puts back every byte.
func TestSetupOnARealComputer(t *testing.T) {
	s := newSandbox(t)
	files := map[string]string{
		".claude.json":                              `{"numStartups":1}`,
		".claude/settings.json":                     "{}",
		".config/Claude/claude_desktop_config.json": "{\n\t\"mcpServers\": {}\n}",
		".config/Code/User/mcp.json":                "{\n\t// mine\n\t\"servers\": {},\n}\n",
		".gemini/settings.json":                     "{\n  // my theme\n  \"ui\": {\"theme\": \"x\"}\n}\n",
		".codeium/windsurf/mcp_config.json":         `{"mcpServers": {}, broken`,
		".bashrc":                                   "alias ll=ls\n",
		".bash_profile":                             ". ~/.bashrc\n",
	}
	for p, c := range files {
		s.write(p, c)
	}
	out, errb, code := s.tw("", nil, "setup", "--yes")
	must(t, code == 0 && strings.Contains(errb, "Windsurf was not connected") && strings.Contains(errb, "mcp_config.json"), "one broken file: %d %s %s", code, out, errb)
	tools, _, raw := s.integrations()
	for _, id := range []string{"shell", "claude", "claude-desktop", "gemini", "vscode"} {
		must(t, tools[id] == "connected", "%s: %s", id, tools[id])
	}
	must(t, tools["windsurf"] == "missing", "windsurf: %v", tools)
	for _, x := range raw.Tools {
		must(t, x.ID != "windsurf" || strings.Contains(x.Note, "--only windsurf --dry-run"), "note: %+v", x)
	}
	out, _, _ = s.tw("", nil, "setup", "--status")
	must(t, strings.Contains(out, "claude-desktop  set up"), "status: %s", out)
	out, errb, code = s.tw("", nil, "doctor")
	must(t, !strings.Contains(out, "missing or out of date"), "doctor: %d %s %s", code, out, errb)

	_, errb, code = s.tw("", nil, "teardown", "--only", "gemini", "--yes")
	b, _ := os.ReadFile(filepath.Join(s.home, ".gemini/settings.json"))
	must(t, code == 0 && string(b) == files[".gemini/settings.json"], "one tool: %s %s", errb, b)
	if os.Getuid() != 0 {
		os.Chmod(filepath.Join(s.home, ".gemini"), 0o500)
		_, errb, code = s.tw("", nil, "setup", "--only", "gemini", "--yes")
		must(t, code != 0 && strings.Contains(errb, ".gemini"), "read-only: %d %s", code, errb)
		os.Chmod(filepath.Join(s.home, ".gemini"), 0o700)
	}
	done := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() {
			c := exec.Command(twBin, "setup", "--yes")
			c.Dir, c.Env = s.home, s.env()
			c.Run()
			done <- c.ProcessState.ExitCode()
		}()
	}
	<-done
	<-done
	_, errb, code = s.tw("", nil, "setup", "--yes")
	tools, _, _ = s.integrations()
	must(t, code == 0 && tools["gemini"] == "connected", "two at once: %s %v", errb, tools)

	_, errb, code = s.tw("", nil, "teardown", "--yes")
	must(t, code == 0, "teardown: %s", errb)
	for p, c := range files {
		b, _ := os.ReadFile(filepath.Join(s.home, p))
		must(t, string(b) == c, "%s is not as it was:\n%q\n%q", p, c, b)
	}
	for _, p := range []string{".gemini/GEMINI.md", ".claude/CLAUDE.md", ".codeium/windsurf/memories"} {
		_, err := os.Stat(filepath.Join(s.home, p))
		must(t, os.IsNotExist(err), "%s was left behind", p)
	}
}

// opencode, JetBrains (Junie), Zed, Cline, Amp and goose: set up through the
// command, a second run, status, and the way back.
func TestNewerToolsSetupAndTeardown(t *testing.T) {
	s := newSandbox(t)
	_, errb, code := s.tw("", nil, "setup", "--only", "zed", "--yes")
	must(t, code == 0, "no folder: %s", errb)
	_, err := os.Stat(filepath.Join(s.home, ".config/zed"))
	must(t, err != nil, "Zed's folder was made")

	files := map[string]string{
		".config/zed/settings.json":                    "// mine\n{\"theme\": \"x\"}\n",
		".config/opencode/opencode.jsonc":              "{\n  // mine\n  \"model\": \"a/b\"\n}\n",
		".junie/config.json":                           "{\"hooks\": {}}\n",
		".config/amp/settings.json":                    "{\"amp.updates.mode\": \"warn\"}\n",
		".config/goose/config.yaml":                    "# mine\nGOOSE_MODE: auto\n",
		".cline/data/settings/cline_mcp_settings.json": "{\"mcpServers\": {}}",
	}
	for p, c := range files {
		s.write(p, c)
	}
	_, errb, code = s.tw("", nil, "setup", "--yes")
	must(t, code == 0, "setup: %s", errb)
	tools, _, _ := s.integrations()
	for _, id := range []string{"opencode", "jetbrains", "zed", "cline", "amp", "goose"} {
		must(t, tools[id] == "connected", "%s: %s", id, tools[id])
	}
	out, _, _ := s.tw("", nil, "setup", "--yes")
	must(t, strings.Contains(out, "Nothing to change"), "second run: %s", out)
	b, _ := os.ReadFile(filepath.Join(s.home, ".junie/config.json"))
	must(t, strings.Contains(string(b), "junie-pre-tool-use"), "junie guard: %s", b)
	_, errb, code = s.tw("", nil, "teardown", "--yes")
	must(t, code == 0, "teardown: %s", errb)
	for p, c := range files {
		b, _ := os.ReadFile(filepath.Join(s.home, p))
		must(t, string(b) == c, "%s not restored: %q", p, b)
	}
}
