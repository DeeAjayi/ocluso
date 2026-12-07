package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPerAgentAccess(t *testing.T) {
	s := newSandbox(t)
	v := randomToken("val-", 30)
	_, errb, code := s.tw(v, nil, "add", "K", "--agents=codex,mcp:zed")
	must(t, code == 0, "add: %s", errb)
	use := func(env ...string) (string, bool) {
		_, errb, code := s.tw("", env, "run", "-t", "K", "--", "true")
		return errb, code == 0
	}
	for _, env := range [][]string{nil, {"CODEX_SANDBOX=seatbelt"}, {"TOKENWARD_AGENT=mcp:zed"}} {
		msg, ok := use(env...)
		must(t, ok, "%v refused: %s", env, msg)
	}
	for _, env := range []string{"CLAUDECODE=1", "TOKENWARD_AGENT=mcp-client", "TOKENWARD_AGENT=zed"} {
		msg, ok := use(env)
		must(t, !ok && strings.Contains(msg, "not allowed for"), "%s allowed: %s", env, msg)
	}
	log, _, _ := s.tw("", nil, "log", "--event", "denied")
	must(t, strings.Contains(log, "not allowed for claude-code"), "denial not logged: %s", log)
	out, _, _ := s.tw("", []string{"CLAUDECODE=1"}, "check", "K")
	must(t, strings.Contains(out, "not allowed for claude-code"), "check ran: %s", out)
	out, _, _ = s.tw("", nil, "list")
	must(t, strings.Contains(out, "only codex, mcp:zed"), "list: %s", out)

	_, _, code = s.tw("", nil, "edit", "K", "--agents=Not Valid")
	must(t, code != 0, "bad agent name accepted")
	_, _, code = s.tw("", []string{"CLAUDECODE=1"}, "edit", "K", "--agents")
	must(t, code != 0, "an agent widened its own access")
	raw, _ := os.ReadFile(filepath.Join(s.home, ".config", "tokenward", "tokens.json"))
	must(t, strings.Contains(string(raw), `"agent_denied": true`), "an older tokenward would ignore the list: %s", raw)
	for _, empty := range []string{"--agents=", "--agents=,"} {
		_, _, code = s.tw("", nil, "edit", "K", empty)
		must(t, code != 0, "%s opened the token to everyone", empty)
	}
	brief, _, _ := s.tw("{}", nil, "hook", "claude-session-start")
	must(t, strings.Contains(brief, "not allowed for claude-code"), "briefing: %s", brief)
	_, _, code = s.tw("x-12345678", []string{"CLAUDECODE=1"}, "add", "EVIL", "--check-cmd", "true", "--with", "K")
	must(t, code != 0, "an agent planted a check")
	s.tw("y-12345678", nil, "add", "CHK", "--check-cmd", twBin+" run -t K -- true")
	out, _, _ = s.tw("", []string{"TOKENWARD_AGENT=mcp:other"}, "check", "CHK")
	must(t, strings.Contains(out, "not allowed for mcp:other"), "a check command lost the agent's identity: %s", out)
	s.tw("", nil, "edit", "K", "--no-agents")
	_, ok := use("CODEX_SANDBOX=seatbelt")
	must(t, !ok, "--no-agents did not replace the list")
	s.tw("", nil, "edit", "K", "--agents")
	_, ok = use("CLAUDECODE=1")
	must(t, ok, "--agents did not allow everyone")
}

func TestMCPClientIdentity(t *testing.T) {
	for _, c := range []struct{ env, want string }{{"", `"actor": "mcp:visual-studio-code"`}, {"TOKENWARD_AGENT=codex", `"actor": "codex"`}} {
		s := newSandbox(t)
		s.tw("value-12345678", nil, "add", "K")
		var env []string
		if c.env != "" {
			env = append(env, c.env)
		}
		in := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"Visual Studio Code","version":"1.9\u001b[31m"}}}` + "\n" +
			`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"run_command","arguments":{"command":"true","tokens":["K"]}}}` + "\n"
		_, errb, code := s.tw(in, env, "mcp")
		must(t, code == 0, "mcp: %s", errb)
		log, _, _ := s.tw("", nil, "log", "--json", "--event", "access")
		must(t, strings.Contains(log, c.want) && strings.Contains(log, `"client": "Visual Studio Code 1.9[31m"`), "log: %s", log)
	}
}

func TestCodexOutsideSandboxIsAnAgent(t *testing.T) {
	s := newSandbox(t)
	s.tw("value-12345678", nil, "add", "K", "--no-agents")
	for _, env := range []string{"CODEX_CI=1", "CODEX_THREAD_ID=x"} {
		_, _, code := s.tw("", []string{env}, "run", "-t", "K", "--", "true")
		must(t, code != 0, "%s treated as human", env)
	}
}

func TestProjectInitAgentsMD(t *testing.T) {
	s := newSandbox(t)
	repo := filepath.Join(s.root, "repo")
	os.MkdirAll(repo, 0o755)
	read := func(f string) string { b, _ := os.ReadFile(filepath.Join(repo, f)); return string(b) }
	os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("# Mine\n"), 0o644)
	os.Symlink("AGENTS.md", filepath.Join(repo, "CLAUDE.md"))
	initRepo := func(names ...string) {
		_, errb, code := s.run(repo, "", s.env(), twBin, append([]string{"project", "init", "--force", "--agents-md"}, names...)...)
		must(t, code == 0, "init: %s", errb)
	}
	initRepo("A_TOKEN")
	initRepo("B_TOKEN")
	md := read("AGENTS.md")
	must(t, strings.HasPrefix(md, "# Mine\n") && strings.Contains(md, "B_TOKEN") && !strings.Contains(md, "A_TOKEN") && strings.Count(md, "## API tokens") == 1, "AGENTS.md: %s", md)
	damaged := strings.Replace(md, "<!-- <<< tokenward-project <<< -->", "", 1) + "# Keep me\n"
	os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte(damaged), 0o644)
	_, _, code := s.run(repo, "", s.env(), twBin, "project", "init", "--force", "--agents-md", "B_TOKEN")
	must(t, code != 0 && read("AGENTS.md") == damaged, "damaged section rewritten")
	crlf := strings.ReplaceAll(md, "\n", "\r\n")
	os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte(crlf), 0o644)
	initRepo("B_TOKEN")
	must(t, read("AGENTS.md") == crlf, "CRLF file changed: %q", read("AGENTS.md"))
	fi, _ := os.Lstat(filepath.Join(repo, "CLAUDE.md"))
	must(t, fi.Mode()&os.ModeSymlink != 0, "symlink replaced")
	os.Remove(filepath.Join(repo, "CLAUDE.md"))
	for content, want := range map[string]bool{"@AGENTS.md\n": false, "notes\n": true} {
		os.WriteFile(filepath.Join(repo, "CLAUDE.md"), []byte(content), 0o644)
		initRepo("B_TOKEN")
		must(t, strings.Contains(read("CLAUDE.md"), "B_TOKEN") == want, "CLAUDE.md %q", content)
	}
}
