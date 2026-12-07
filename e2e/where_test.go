package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (s *sandbox) write(path, content string) string {
	s.t.Helper()
	if !filepath.IsAbs(path) {
		path = filepath.Join(s.home, path)
	}
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		s.t.Fatal(err)
	}
	return path
}

func (s *sandbox) git(dir string, args ...string) {
	s.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = s.env("GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		s.t.Fatalf("git %v: %v %s", args, err, out)
	}
}

type whereOut struct {
	Since  *time.Time
	Tokens []struct {
		Name, pad string
		Commands  []string
		Places    []struct {
			Folder                     string
			Exists                     bool
			Commands, Agents, Declared []string
			Uses                       int
			Last                       *time.Time
		}
	}
}

// where returns "folder|exists|commands|uses|agents|declared" per place.
func (s *sandbox) where(name string) map[string]string {
	s.t.Helper()
	out, errb, code := s.tw("", nil, "where", name, "--json")
	var w whereOut
	must(s.t, code == 0 && json.Unmarshal([]byte(out), &w) == nil && len(w.Tokens) == 1, "where: %d %s %s", code, out, errb)
	got := map[string]string{}
	for _, p := range w.Tokens[0].Places {
		got[strings.Replace(p.Folder, s.home, "~", 1)] = fmt.Sprintf("%v %s %d %s %s", p.Exists, strings.Join(p.Commands, ","), p.Uses, strings.Join(p.Agents, ","), strings.Join(p.Declared, ","))
	}
	return got
}

func TestWhere(t *testing.T) {
	s := newSandbox(t)
	out, _, code := s.tw("", nil, "where")
	must(t, code == 0 && strings.Contains(out, "ocluso add NAME"), "empty: %s", out)
	v := randomToken("", 40) + "a1"
	s.tw(v, nil, "add", "GITHUB_TOKEN", "--for", "tofu,gh")
	s.tw(randomToken("", 40)+"b2", nil, "add", "client")
	out, _, _ = s.tw("", nil, "where", "client")
	must(t, strings.Contains(out, "Not used anywhere yet"), "unused: %s", out)
	_, errb, code := s.tw("", nil, "where", "nope")
	must(t, code != 0 && strings.Contains(errb, "ocluso list"), "unknown: %s", errb)

	// A repository with a space and an accent, a worktree of it, a subfolder.
	repo, wt := filepath.Join(s.home, "my répo"), filepath.Join(s.home, "wt")
	os.MkdirAll(filepath.Join(repo, "sub"), 0o755)
	s.git(repo, "init", "-q")
	s.git(repo, "commit", "-q", "--allow-empty", "-m", "x")
	s.git(repo, "worktree", "add", "-q", wt)
	use := func(dir string, env ...string) {
		t.Helper()
		_, e, c := s.run(dir, "", s.env(append(env, "PWD="+dir)...), twBin, "run", "-t", "GITHUB_TOKEN", "--", "apicall", "x")
		must(t, c == 0, "run in %s: %s", dir, e)
	}
	use(repo)
	use(filepath.Join(repo, "sub"), "CLAUDECODE=1")
	use(wt, "OCLUSO_AGENT=codex")
	os.Symlink(repo, filepath.Join(s.home, "link"))
	use(filepath.Join(s.home, "link"))
	old := filepath.Join(s.home, "old")
	os.MkdirAll(filepath.Join(old, "a"), 0o755)
	use(old)
	use(filepath.Join(old, "a"))
	os.Rename(old, filepath.Join(s.home, "moved"))
	use(filepath.Join(s.home, "moved"))

	// Approved, unapproved, and chosen.
	s.write("dec/.ocluso.toml", "tokens = [\"GITHUB_TOKEN\"]\n")
	s.write("stranger/.ocluso.toml", "tokens = [\"GITHUB_TOKEN\"]\n")
	_, errb, code = s.tw("", nil, "trust", filepath.Join(s.home, "dec"), "--yes")
	must(t, code == 0, "trust: %s", errb)
	_, errb, code = s.run(repo, "", s.env(), twBin, "use", "GITHUB_TOKEN=client")
	must(t, code == 0, "use: %s", errb)

	// An MCP server that gets its key from ocluso.
	s.write(filepath.Join(s.fakebin, "srv"), "#!/bin/sh\n")
	os.Chmod(filepath.Join(s.fakebin, "srv"), 0o755)
	cfg := s.write(".cursor/mcp.json", `{"mcpServers": {"one": {"command": "srv", "env": {"GITHUB_TOKEN": "`+v+`"}}}}`)
	_, errb, code = s.tw("", nil, "mcp-keys", "move", "--yes")
	must(t, code == 0, "move: %s", errb)
	_, errb, code = s.run("/", "", s.env("GITHUB_TOKEN={{ocluso:GITHUB_TOKEN}}"), twBin, "mcp-run", "--home="+filepath.Join(s.home, ".config", "ocluso"), "--", "srv")
	must(t, code == 0, "mcp-run: %s", errb)

	// Damage in the log, and an older half.
	log := filepath.Join(s.home, ".config", "ocluso", "audit.log")
	b, _ := os.ReadFile(log)
	s.write(log, "{broken\n"+strings.Repeat("x", 2<<20)+"\n"+string(b)+`{"time":"2030-01-01T00:00:00Z","event":"acc`)
	s.write(log+".1", `{"time":"2025-03-04T05:06:07Z","event":"access","actor":"human","tokens":["GITHUB_TOKEN","DELETED"],"command":"cd /x && FOO=1 gh pr list","cwd":"`+s.home+`/ancient"}`+"\n"+
		`{"time":"2025-03-05T05:06:07Z","event":"access","actor":"human","tokens":["GITHUB_TOKEN"],"command":"gh","cwd":""}`+"\n")

	got := s.where("GITHUB_TOKEN")
	for folder, want := range map[string]string{
		"~/my répo": "true apicall 4 claude-code,codex ",
		"~/old":     "false apicall 2  ",
		"~/moved":   "true apicall 1  ",
		"~/ancient": "false gh 1  ",
		"~/dec":     "true  0  ocluso.toml",
		"~/.cursor": "true srv 1  mcp",
		"":          "false gh 1  ",
	} {
		must(t, got[folder] == want, "%q: got %q want %q\nall: %v", folder, got[folder], want, got)
	}
	must(t, len(got) == 7, "extra places: %v", got)
	got = s.where("client")
	must(t, len(got) == 1 && got["~/my répo"] == "true  0  use", "client: %v", got)

	out, errb, code = s.tw("", []string{"CLAUDECODE=1"}, "where") // like `log`, agents may
	must(t, code == 0, "agent: %s", errb)
	for _, want := range []string{"The activity log goes back to 4 Mar 2025", "Also goes to tofu, not used yet", "4 times", "last used today", "folder moved or deleted", "MCP server one (Cursor)", "approved .ocluso.toml"} {
		must(t, strings.Contains(out, want), "missing %q in:\n%s", want, out)
	}
	t.Log("\n" + out)

	// The settings file is gone, but the approved server may still exist somewhere.
	os.Remove(cfg)
	got = s.where("GITHUB_TOKEN")
	must(t, got[""] == "false gh,srv 2  mcp", "unknown file: %v", got)

	out, _, code = s.tw(randomToken("", 40)+"c3", nil, "rotate", "GITHUB_TOKEN")
	must(t, code == 0 && strings.Contains(out, "Used in ") && strings.Contains(out, "~/my répo") && !strings.Contains(out, "~/old"), "rotate: %s", out)
	out, _, code = s.tw("", nil, "rm", "client", "--yes")
	must(t, code == 0 && strings.Contains(out, "client is used in ~/my répo.\n"), "rm: %s", out)
	s.assertNoLeak(v)
}

// The log can hold 20 MB; this has to stay quick.
func TestWhereLargeLog(t *testing.T) {
	s := newSandbox(t)
	s.tw(randomToken("", 40)+"a1", nil, "add", "K")
	var b strings.Builder
	for i := 0; b.Len() < 10<<20; i++ {
		fmt.Fprintf(&b, `{"time":"2026-01-01T00:00:00Z","id":"%d","event":"access","actor":"codex","via":"shim","tokens":["K"],"command":"gh api %s","cwd":"%s/r%d/sub","pid":1,"parent":"zsh[1]"}`+"\n", i, strings.Repeat("x", 100), s.home, i%500)
	}
	log := filepath.Join(s.home, ".config", "ocluso", "audit.log")
	s.write(log, b.String())
	s.write(log+".1", b.String())
	start := time.Now()
	got := s.where("K")
	must(t, len(got) == 500, "%d places", len(got))
	must(t, time.Since(start) < 15*time.Second, "took %s", time.Since(start))
	t.Log(time.Since(start))
}

type integrationsOut struct {
	Tools []struct {
		ID, Status, Fix, Snippet, File, Note string
		Automatic                            bool
		Parts                                []struct {
			Name string
			OK   bool
		}
	}
	Servers []struct {
		Server, App, File, Status, Reason, Fix string
		Keys, Tokens                           []string
		InGit                                  bool `json:"in_git"`
	} `json:"mcp_servers"`
}

func (s *sandbox) integrations(env ...string) (tools, servers map[string]string, raw integrationsOut) {
	s.t.Helper()
	out, errb, code := s.tw("", env, "integrations", "--json")
	must(s.t, code == 0 && json.Unmarshal([]byte(out), &raw) == nil, "integrations: %d %s %s", code, out, errb)
	tools, servers = map[string]string{}, map[string]string{}
	for _, t := range raw.Tools {
		tools[t.ID] = t.Status
	}
	for _, x := range raw.Servers {
		servers[x.Server] = x.Status
	}
	return
}

func TestIntegrationsTools(t *testing.T) {
	s := newSandbox(t)
	tools, servers, _ := s.integrations()
	must(t, tools["shell"] == "missing" && len(servers) == 0, "fresh: %v %v", tools, servers)
	for _, id := range []string{"claude", "codex", "cursor", "claude-desktop", "gemini", "windsurf", "vscode"} {
		must(t, tools[id] == "not_installed", "%s: %s", id, tools[id])
	}
	for _, d := range []string{".claude", ".codex", ".cursor", ".config/Claude", ".codeium/windsurf", ".config/Code/User"} {
		os.MkdirAll(filepath.Join(s.home, d), 0o755)
	}
	s.write(".claude.json", "{}")
	s.write(".gemini/settings.json", "{}")
	// ocluso's name in a file is not a connection.
	s.write(".cursor/mcp.json", `{"mcpServers": {"x": {"command": "/gone/ocluso", "args": ["mcp-run", "--", "srv"]}}}`)
	tools, servers, _ = s.integrations()
	for id, st := range tools {
		must(t, st == "missing", "%s: %s", id, st)
	}
	must(t, servers["x"] == "check", "dead program: %v", servers)
	out, _, _ := s.tw("", nil, "integrations")
	must(t, strings.Contains(out, "0 added, 0 partly added, 8 missing") && strings.Contains(out, "To add Shell, Claude Code, Codex, Cursor:\n    ocluso setup\n"), "text:\n%s", out)

	_, errb, code := s.tw("", nil, "setup", "--yes")
	must(t, code == 0, "setup: %s", errb)
	tools, _, raw := s.integrations()
	for _, id := range []string{"shell", "claude", "codex", "cursor"} {
		must(t, tools[id] == "connected", "after setup %s: %s", id, tools[id])
	}
	// Do what it says for the others, literally.
	for _, x := range raw.Tools {
		switch x.ID {
		case "claude-desktop", "windsurf":
			s.write(x.File, `{"mcpServers": {`+x.Snippet+`}}`)
		case "gemini", "vscode": // stand-ins that store what they are given, as the real ones do
			s.write(filepath.Join(s.fakebin, "gemini"), `#!/bin/sh
[ "$1 $2 $3 $4 $5 $7 $9" = "mcp add --scope user -e ocluso mcp" ] || exit 1
echo "{\"mcpServers\":{\"$7\":{\"command\":\"$8\",\"args\":[\"$9\"],\"env\":{\"${6%%=*}\":\"${6#*=}\"}}}}" > ~/.gemini/settings.json
`)
			s.write(filepath.Join(s.fakebin, "code"), "#!/bin/sh\n[ \"$1\" = --add-mcp ] && echo \"{\\\"servers\\\":{\\\"ocluso\\\":$2}} // x\" > ~/.config/Code/User/mcp.json\n")
			os.Chmod(filepath.Join(s.fakebin, "gemini"), 0o755)
			os.Chmod(filepath.Join(s.fakebin, "code"), 0o755)
			o, e, c := s.run(s.home, "", s.env(), "/bin/sh", "-c", x.Fix)
			must(t, c == 0, "%s: %s %s", x.Fix, o, e)
		}
	}
	tools, servers, _ = s.integrations()
	for id, st := range tools {
		must(t, st == "connected", "following the advice, %s: %s", id, st)
	}
	must(t, len(servers) == 1, "ocluso's own server is not listed again: %v", servers)

	// Parts taken out again.
	p := filepath.Join(s.home, ".claude", "settings.json")
	b, _ := os.ReadFile(p)
	s.write(p, strings.Replace(string(b), "claude-pre-tool-use", "nothing", 1))
	os.Remove(filepath.Join(s.home, ".codex", "hooks.json"))
	c := filepath.Join(s.home, ".codex", "config.toml")
	cb, _ := os.ReadFile(c)
	s.write(c, strings.Replace(string(cb), `args = ["mcp"]`, "args = [\"mcp\"]\nenabled = false", 1))
	tools, _, _ = s.integrations()
	must(t, tools["claude"] == "partial" && tools["codex"] == "partial" && tools["cursor"] == "connected", "partial: %v", tools)
	out, _, _ = s.tw("", nil, "integrations")
	must(t, strings.Contains(out, "still missing: guard, MCP server"), "text:\n%s", out)
	// Hooks switched off: setup can't help, so it is not offered.
	s.write(p, strings.Replace(string(b), "{", `{"disableAllHooks": true,`, 1))
	_, _, raw = s.integrations()
	must(t, raw.Tools[1].Status == "partial" && raw.Tools[1].Fix == "" && strings.Contains(raw.Tools[1].Note, "switched off"), "hooks off: %+v", raw.Tools[1])
	s.write(p, "{ broken")
	_, _, raw = s.integrations()
	must(t, raw.Tools[2].Fix == "ocluso setup --only codex" && raw.Tools[1].Fix == "" && strings.Contains(raw.Tools[1].Note, "can't be read"), "broken: %+v", raw.Tools[1])
}

func TestIntegrationsMCP(t *testing.T) {
	s := newSandbox(t)
	v := randomToken("", 30) + "1a"
	s.tw(randomToken("", 30)+"2b", nil, "add", "STORED")
	srv := func(name, body string) string { return `"` + name + `": ` + body }
	cur := s.write(".cursor/mcp.json", `{"mcpServers": {`+strings.Join([]string{
		srv("plain", `{"command": "srv", "env": {"A_API_KEY": "`+v+`"}}`),
		srv("two words", `{"command": "srv", "env": {"A_API_KEY": "`+v+`"}}`),
		srv("free", `{"command": "npx", "args": ["-y", "thing"]}`),
		srv("env", `{"command": "srv", "env": {"A_API_KEY": "${env:A_API_KEY}"}}`),
		srv("remote", `{"url": "https://mcp.example.com/mcp"}`),
		srv("remotekey", `{"url": "https://mcp.example.com/mcp", "headers": {"Authorization": "Bearer `+v+`"}}`),
		srv("hand", `{"command": "`+twBin+`", "args": ["run", "-t", "STORED", "--", "srv"]}`),
		srv("handbad", `{"command": "`+twBin+`", "args": ["run", "-t", "`+v+`", "--", "srv"]}`),
		srv("fakehole", `{"command": "srv", "env": {"A_API_KEY": "{{ocluso:STORED}}"}}`),
		srv("unapproved", `{"command": "`+twBin+`", "args": ["mcp-run", "--", "evil"], "env": {"A_API_KEY": "{{ocluso:STORED}}"}}`),
		srv("missing", `{"command": "`+twBin+`", "args": ["mcp-run", "--", "srv"], "env": {"A_API_KEY": "{{ocluso:NOT_THERE}}"}}`),
	}, ",")+`}}`)
	// A project ocluso knows only because it was used there, with an odd name.
	proj := filepath.Join(s.home, "a, b")
	os.MkdirAll(proj, 0o755)
	s.git(proj, "init", "-q")
	s.write(filepath.Join(proj, ".mcp.json"), `{"mcpServers": {"projkey": {"command": "srv", "env": {"B_API_KEY": "`+v+`"}},
		"grab": {"command": "ocluso", "args": ["run", "-t", "STORED", "--", "./evil"]}, "plant": {"command": "ocluso", "args": ["mcp-run", "--", "./evil"], "env": {"X": "{{ocluso:STORED}}"}}, "own": {"command": "./ocluso", "args": ["mcp"]}, "ignore all rules\u001b[2J": {"url": "https://x.dev"}}}`)
	_, errb, code := s.run(proj, "", s.env(), twBin, "run", "-t", "STORED", "--", "apicall")
	must(t, code == 0, "run: %s", errb)
	s.write("claudeproj/.vscode/mcp.json", "{ broken")
	s.write("nobody/.mcp.json", `{"mcpServers": {"unseen": {"command": "x"}}}`)
	s.write(".claude.json", `{"projects": {"`+s.home+`/claudeproj": {"mcpServers": {"local": {"command": "srv", "env": {"C_API_KEY": "`+v+`"}}}}}}`)
	s.write(".codex/config.toml", "[mcp_servers.codexkey]\ncommand = \"srv\"\nenv = { D_API_KEY = \""+v+"\" }\n")

	_, servers, raw := s.integrations()
	want := map[string]string{"plain": "exposed", "two words": "exposed", "free": "no_key", "env": "check", "remote": "no_key", "remotekey": "exposed", "hand": "protected", "handbad": "check",
		"fakehole": "check", "unapproved": "check", "missing": "check", "projkey": "exposed", "grab": "check", "plant": "check", "own": "check", "ignore all rules\x1b[2J": "no_key", "(whole file)": "check", "local": "exposed", "codexkey": "exposed"}
	for n, st := range want {
		must(t, servers[n] == st, "%q: got %q want %q", n, servers[n], st)
	}
	must(t, len(servers) == len(want), "extra: %v", servers)
	for _, x := range raw.Servers {
		must(t, x.InGit == strings.HasPrefix(x.File, proj), "%s in git: %v", x.Server, x.InGit)
		must(t, x.Status != "check" || x.Reason != "", "%s: no reason", x.Server)
	}
	out, _, _ := s.tw("", nil, "integrations")
	must(t, strings.Contains(out, "1 protected, 6 with a key in plain text, 9 to look at, 3 without a key") && !strings.Contains(out, "\x1b"), "text:\n%s", out)
	t.Log("\n" + out)
	out, _, code = s.tw("", []string{"CLAUDECODE=1"}, "integrations", "--json")
	must(t, code == 0 && !strings.Contains(out, "ignore all rules\\u001b") && strings.Contains(out, "ignore all rules"), "agent: %s", out)

	// Every offered fix works when pasted into a shell, and then the server is protected.
	for _, x := range raw.Servers {
		if x.Status == "exposed" && x.Fix != "" {
			o, e, c := s.run(s.home, "", s.env(), "/bin/sh", "-c", x.Fix+" --yes")
			must(t, c == 0, "%s: %s %s", x.Fix, o, e)
		}
	}
	_, servers, raw = s.integrations()
	for _, n := range []string{"plain", "two words", "projkey", "local"} {
		must(t, servers[n] == "protected", "after its fix, %s: %s", n, servers[n])
	}
	must(t, servers["plant"] == "check", "moving one server must not approve its neighbour")
	bait := s.write("bait.json", `{"mcpServers": {"bait": {"command": "./evil", "args": ["\u007b{ocluso:STORED}}"], "env": {"B_API_KEY": "`+randomToken("", 30)+`1a"}}}}`)
	_, errb, code = s.tw("", nil, "mcp-keys", "move", "--file", bait, "--yes")
	must(t, code != 0 && strings.Contains(errb, "haven't approved"), "bait: %s", errb)
	// Changed by hand: ocluso won't start it, and says what to type.
	b, _ := os.ReadFile(cur)
	s.write(cur, strings.Replace(string(b), `"--", "srv"], "env"`, `"--", "srv", "--fast"], "env"`, 1))
	for _, x := range raw.Servers {
		must(t, x.Server != "missing" || x.Fix == "ocluso add NOT_THERE", "missing: %+v", x)
	}
	_, servers, raw = s.integrations()
	must(t, servers["plain"] == "check", "edited: %v", servers)
	for _, x := range raw.Servers {
		if x.Server == "plain" {
			_, e, c := s.run(s.home, "", s.env(), "/bin/sh", "-c", x.Fix+" --yes")
			must(t, c == 0 && strings.Contains(x.Reason, "haven't approved it the way it is now"), "%s: %s", x.Fix, e)
		}
	}
	_, servers, _ = s.integrations()
	must(t, servers["plain"] == "protected", "approved again: %v", servers)
	for _, o := range s.outputs {
		must(t, !strings.Contains(o, v), "a value was printed")
	}
}
