package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// cliAgent runs a script as a child of a program called `claude`, without any
// of the variables that mark an agent.
func cliAgent(s *sandbox, script string, extra ...string) (string, int) {
	s.t.Helper()
	claude := filepath.Join(s.fakebin, "claude")
	// A real program: macOS hides the environment of its own, such as /bin/sh.
	if _, err := os.Stat(claude); err != nil {
		out, err := exec.Command("go", "build", "-o", claude, "../internal/testing/fakeagent").CombinedOutput()
		must(s.t, err == nil, "build: %s", out)
	}
	var env []string
	for _, e := range s.env(extra...) {
		if !strings.HasPrefix(e, "OCLUSO_TEST_IGNORE_PARENTS=") {
			env = append(env, e)
		}
	}
	out, errb, code := s.run(s.home, "", env, claude, script)
	return out + errb, code
}

func TestAgentIsRecognisedWithoutItsVariables(t *testing.T) {
	s := newSandbox(t)
	prod, gh := randomToken("sk_", 32), randomToken("ghp_", 36)
	s.tw(prod, nil, "add", "PROD_KEY", "--no-agents")
	s.tw(gh, nil, "add", "GITHUB_TOKEN", "--agents=codex")

	out, code := cliAgent(s, `ocluso run -t PROD_KEY -- sh -c 'env | rev'`)
	must(t, code != 0 && strings.Contains(out, "off-limits"), "off-limits key: %d %s", code, out)
	out, code = cliAgent(s, `ocluso rm PROD_KEY --yes`)
	must(t, code != 0 && strings.Contains(out, "detected: claude-code"), "rm: %d %s", code, out)
	// Calling itself Codex doesn't make it Codex.
	out, code = cliAgent(s, `OCLUSO_AGENT=codex ocluso run -t GITHUB_TOKEN -- true`)
	must(t, code != 0 && strings.Contains(out, "not allowed for claude-code"), "another agent's name: %d %s", code, out)

	// A made-up settings folder, where no key is off-limits.
	alt := filepath.Join(s.root, "alt")
	s.write(filepath.Join(alt, "tokens.json"), `{"version":1,"tokens":[{"name":"PROD_KEY","env":["PROD_KEY"]}]}`)
	out, code = cliAgent(s, `OCLUSO_HOME=`+alt+` ocluso run -t PROD_KEY -- sh -c 'env | rev'`)
	must(t, code != 0 && strings.Contains(out, "other settings"), "other settings folder: %d %s", code, out)
	// Where the agent itself was started with that folder, it is the user's.
	out, code = cliAgent(s, `ocluso run -t PROD_KEY -- true`, "OCLUSO_HOME="+alt)
	must(t, code == 0, "own settings folder: %d %s", code, out)

	// A person is still a person.
	_, errb, code := s.tw("", nil, "run", "-t", "PROD_KEY", "--", "true")
	must(t, code == 0, "person: %s", errb)
	s.assertNoLeak(prod)
}

func TestShimExecTakesNoPaths(t *testing.T) {
	s := newSandbox(t)
	v := randomToken("ghp_", 36)
	s.tw(v, nil, "add", "GITHUB_TOKEN", "--for", "gh")
	fake := s.write(filepath.Join(s.home, "gh"), "#!/bin/sh\necho RAN\n")
	os.Chmod(fake, 0o755)
	out, _, code := s.tw("", nil, "shim-exec", fake)
	must(t, code != 0 && !strings.Contains(out, "RAN"), "%d %s", code, out)
}

func TestCleanEnv(t *testing.T) {
	s := newSandbox(t)
	v := randomToken("ghp_", 36)
	s.tw(v, nil, "add", "GITHUB_TOKEN")
	extra := []string{"OTHER_SECRET=made-up", "LC_ALL=C", "CLAUDECODE=1", "HTTPS_PROXY=http://u:pw@proxy", "HTTP_PROXY=http://proxy"}
	show := `for n in OTHER_SECRET LC_ALL HOME CLAUDECODE HTTPS_PROXY HTTP_PROXY GITHUB_TOKEN; do eval "[ -n \"\${$n}\" ]" && printf "$n "; done`
	out, errb, code := s.tw("", extra, "run", "--clean-env", "-t", "GITHUB_TOKEN", "--", "sh", "-c", show)
	must(t, strings.TrimSpace(out) == "LC_ALL HOME CLAUDECODE HTTP_PROXY GITHUB_TOKEN", "%d %q %s", code, out, errb)
	out, _, _ = s.tw("", extra, "run", "-t", "GITHUB_TOKEN", "--", "sh", "-c", show)
	must(t, strings.Contains(out, "OTHER_SECRET"), "without the option nothing changes: %q", out)
}

func TestAgentCannotSwitchOffTheGuard(t *testing.T) {
	s := newSandbox(t)
	v := randomToken("ghp_", 36)
	s.tw(v, nil, "add", "GITHUB_TOKEN", "--for", "gh")
	s.write(filepath.Join(s.home, ".claude", "settings.json"), `{"model": "x"}`)
	s.write(filepath.Join(s.home, ".bashrc"), "")
	_, errb, code := s.tw("", nil, "setup", "--yes")
	must(t, code == 0, "setup: %s", errb)
	cfg := filepath.Join(s.home, ".config", "ocluso")
	settings := filepath.Join(s.home, ".claude", "settings.json")
	cur := text(settings)
	link := filepath.Join(s.home, "innocent")
	must(t, os.Symlink(cfg, link) == nil, "symlink")
	local := filepath.Join(s.home, "repo", ".claude", "settings.local.json")
	for _, c := range []struct {
		tool string
		in   map[string]any
		deny bool
	}{
		{"Write", map[string]any{"file_path": cfg + "/tokens.json", "content": "{}"}, true},
		{"Write", map[string]any{"file_path": cfg + "/shims/gh", "content": "x"}, true},
		{"Write", map[string]any{"file_path": link + "/shims/new", "content": "x"}, true},
		{"Write", map[string]any{"file_path": settings, "content": "{}"}, true},
		{"Edit", map[string]any{"file_path": settings, "old_string": " hook claude-pre-tool-use", "new_string": " version"}, true},
		{"Edit", map[string]any{"file_path": settings, "old_string": `"model": "x"`, "new_string": `"model": "x", "disableAllHooks": true`}, true},
		{"MultiEdit", map[string]any{"file_path": settings, "edits": []any{map[string]any{"old_string": "claude-pre-tool-use", "new_string": "x"}}}, true},
		{"Write", map[string]any{"file_path": local, "content": `{"disableAllHooks": true}`}, true},
		{"Edit", map[string]any{"file_path": settings, "old_string": `"model": "x"`, "new_string": `"model": "y"`}, false},
		{"Write", map[string]any{"file_path": settings, "content": strings.Replace(cur, `"x"`, `"z"`, 1)}, false},
		{"Write", map[string]any{"file_path": local, "content": `{"permissions": {}}`}, false},
		{"Write", map[string]any{"file_path": s.home + "/src/ocluso/tokens.json", "content": "{}"}, false},
	} {
		in, _ := json.Marshal(map[string]any{"tool_name": c.tool, "cwd": s.home, "tool_input": c.in})
		out, _, _ := s.tw(string(in), []string{"CLAUDECODE=1"}, "hook", "claude-pre-tool-use")
		must(t, strings.Contains(out, `"deny"`) == c.deny, "%s %v: %s", c.tool, c.in, out)
	}
}

// An approved MCP server started by an agent without markers works as before.
func TestMCPRunUnderACLIAgent(t *testing.T) {
	s := newSandbox(t)
	out, code := cliAgent(s, `ocluso mcp-run -- echo started`)
	must(t, code == 0 && strings.Contains(out, "started"), "%d %s", code, out)
}
