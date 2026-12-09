package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStart(t *testing.T) {
	s := newSandbox(t)
	gh, llm := randomToken("ghp_", 35)+"1", randomToken("zz", 30)+"2"
	for _, c := range []string{"gh", "mytool"} {
		os.WriteFile(filepath.Join(s.fakebin, c), []byte("#!/bin/sh\necho \"gh=${GITHUB_TOKEN:+set} my=${MY_API_KEY:+set}\"\n"), 0o755)
	}
	rc := filepath.Join(s.home, ".bashrc")
	src := "export EDITOR=vim\nexport GITHUB_TOKEN=" + gh + "\nexport MY_API_KEY=" + llm + "\nexport X_TOKEN=$(cat /x)\n"
	os.WriteFile(rc, []byte(src), 0o644)

	_, errb, code := s.tw("", nil, "start")
	must(t, code != 0 && strings.Contains(errb, "terminal"), "no tty: %s", errb)
	_, errb, code = s.tw("", []string{"CLAUDECODE=1"}, "start", "--yes")
	must(t, code != 0 && strings.Contains(errb, "not available to AI agents"), "agent: %s", errb)
	out, _, code := s.tw("", nil, "start", "--dry-run")
	b, _ := os.ReadFile(rc)
	must(t, code == 0 && string(b) == src && strings.Contains(out, "→ gh") && strings.Contains(out, "no program is linked"), "dry run: %s", out)

	// Without questions, only keys linked to a known program move.
	out, errb, code = s.tw("", nil, "start", "--yes", "--no-check")
	b, _ = os.ReadFile(rc)
	must(t, code == 0 && !strings.Contains(string(b), gh) && strings.Contains(string(b), llm) && strings.Contains(string(b), ">>> ocluso >>>"), "start: %s %s", out, errb)
	out, _ = s.shell(s.home, "gh")
	must(t, strings.Contains(out, "gh=set my=set"), "new terminal: %s", out)
	s.assertNoLeak(gh)

	// What the app sends: leave this one, and who uses that one.
	_, errb, code = s.tw("", nil, "start", "--yes", "--no-check", "--for", "MY_API_KEY=nosuchtool")
	must(t, code != 0 && strings.Contains(errb, "no command called nosuchtool"), "unknown command: %s", errb)
	out, _, _ = s.tw("", nil, "start", "--dry-run", "--for", "MY_API_KEY=mytool", "--skip", "MY_API_KEY")
	must(t, strings.Contains(out, "you chose to leave it") && strings.Contains(out, "Nothing to change"), "skip: %s", out)
	out, _, _ = s.tw("", nil, "start", "--dry-run", "--for", "MY_API_KEY=mytool")
	must(t, strings.Contains(out, "→ mytool"), "for: %s", out)
	out, _, _ = s.tw("", nil, "start", "--dry-run", "--for", "MY_API_KEY=")
	must(t, strings.Contains(out, "→ only `ocluso run`"), "for nobody: %s", out)

	// With a terminal it asks. A typo keeps the good answer.
	onTTY(t, s, s.home, nil, [][2]string{{"leave it where it is: ", "mytool, othr\n"}, {"Not found: othr", "\n"}, {"Go ahead?", "y\n"}, {"Done.", ""}}, "start", "--no-check")
	out, _ = s.shell(s.home, "mytool; gh")
	must(t, strings.Contains(out, "gh= my=set") && strings.Contains(out, "gh=set my="), "each tool gets its own key: %s", out)
	s.assertNoLeak(gh)
	s.assertNoLeak(llm)
}

// Whenever it is unclear which value a program should get, start changes nothing.
func TestStartLeavesUnclearKeysAlone(t *testing.T) {
	a, b := randomToken("ghp_", 35)+"1", randomToken("ghp_", 35)+"2"
	for name, files := range map[string]map[string]string{
		"two values":      {".bashrc": "export GITHUB_TOKEN=" + a + "\nexport GITHUB_TOKEN=" + b + "\n"},
		"then computed":   {".bashrc": "export GITHUB_TOKEN=" + a + "\nexport GITHUB_TOKEN=$(cat x)\n"},
		"functions":       {".bashrc": "work() {\nexport GITHUB_TOKEN=" + a + "\n}\n"},
		"condition":       {".bashrc": "if [ -n \"$W\" ]; then\n  export GITHUB_TOKEN=" + a + "\nfi\n"},
		"other shell":     {".zshrc": "export GITHUB_TOKEN=" + a + "\n"},
		"env file":        {".bashrc": "set -a; . ~/p/.env\n. ~/p/.env\n", "p/.env": "GITHUB_TOKEN=" + a + "\n"},
		"half an AWS key": {".bashrc": "export AWS_ACCESS_KEY_ID=AKIAABCDEFGHIJKLMNOP\nexport AWS_SECRET_ACCESS_KEY=$(x)\n"},
		"author":          {".bashrc": "export GIT_AUTHOR_EMAIL=me@example1.com\n"},
	} {
		s := newSandbox(t)
		for _, c := range []string{"gh", "aws"} {
			os.WriteFile(filepath.Join(s.fakebin, c), []byte("#!/bin/sh\n"), 0o755)
		}
		for f, c := range files {
			os.MkdirAll(filepath.Dir(filepath.Join(s.home, f)), 0o755)
			os.WriteFile(filepath.Join(s.home, f), []byte(c), 0o644)
		}
		out, errb, code := s.tw("", nil, "start", "--yes", "--no-check")
		must(t, code == 0, "%s: %s %s", name, out, errb)
		for f, c := range files {
			got, _ := os.ReadFile(filepath.Join(s.home, f))
			must(t, strings.HasPrefix(string(got), c), "%s: %s changed", name, f)
		}
		out, _, _ = s.tw("", nil, "list", "--json")
		must(t, strings.Contains(out, `"tokens": []`), "%s: something was stored: %s", name, out)
	}
}

func TestUseAnotherTokenInOneRepo(t *testing.T) {
	s := newSandbox(t)
	os.WriteFile(filepath.Join(s.fakebin, "gh"), []byte(`#!/bin/sh
w() { case "$1" in work*) echo work;; client*) echo client;; "") echo none;; *) echo other;; esac; }
echo "GITHUB_TOKEN:$(w "$GITHUB_TOKEN") GH_TOKEN:$(w "$GH_TOKEN")"
`), 0o755)
	s.tw("work-"+randomToken("", 24)+"1", nil, "add", "GITHUB_TOKEN", "--for", "gh", "--command-env", "gh=GH_TOKEN")
	s.tw("client-"+randomToken("", 24)+"2", nil, "add", "github-client")
	s.tw("other-"+randomToken("", 24)+"3", nil, "add", "github-other")
	client, work := filepath.Join(s.root, "client"), filepath.Join(s.root, "work")
	sub := filepath.Join(client, "a", "b")
	os.MkdirAll(filepath.Join(client, ".git"), 0o755)
	os.MkdirAll(sub, 0o755)
	os.MkdirAll(work, 0o755)
	in := func(dir string, env []string, args ...string) (string, string, int) {
		return s.run(dir, "", s.env(env...), twBin, args...)
	}
	_, errb, code := in(sub, []string{"CLAUDECODE=1"}, "use", "GITHUB_TOKEN=github-client")
	must(t, code != 0, "agent: %s", errb)
	_, errb, code = in(sub, nil, "use", "GITHUB_TOKEN=nope")
	must(t, code != 0 && strings.Contains(errb, "unknown token nope"), "unknown: %s", errb)
	out, errb, code := in(sub, nil, "use", "GITHUB_TOKEN=github-client") // from a subfolder: applies to the repo
	must(t, code == 0 && strings.Contains(out, "GITHUB_TOKEN = github-client"), "use: %s %s", out, errb)

	const both = "GITHUB_TOKEN:client GH_TOKEN:client"
	for _, args := range [][]string{{"shim-exec", "gh"}, {"run", "--", "gh"}, {"run", "-t", "GITHUB_TOKEN", "--", "gh"}} {
		for _, dir := range []string{client, sub} {
			out, errb, _ = in(dir, nil, args...)
			must(t, strings.Contains(out, both), "%v in %s: %s %s", args, dir, out, errb)
		}
		out, _, _ = in(work, nil, args...)
		must(t, strings.Contains(out, "GITHUB_TOKEN:work GH_TOKEN:work"), "%v elsewhere: %s", args, out)
	}
	out, _, _ = in(client, nil, "run", "-e", "GITHUB_TOKEN=github-other", "--", "gh")
	must(t, strings.Contains(out, "GITHUB_TOKEN:other"), "-e is the user's word: %s", out)
	// It beats the repo's shared file.
	os.WriteFile(filepath.Join(client, ".ocluso.toml"), []byte("tokens = [\"GITHUB_TOKEN\"]\n[env]\nGITHUB_TOKEN = \"github-other\"\n"), 0o644)
	in(client, nil, "trust", "--yes")
	out, _, _ = in(client, nil, "shim-exec", "gh")
	must(t, strings.Contains(out, both), "with a project file: %s", out)
	// Same choice through a linked worktree, and over an inherited variable.
	wt := filepath.Join(s.root, "wt")
	os.MkdirAll(wt, 0o755)
	os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+client+"/.git/worktrees/wt\n"), 0o644)
	out, _, _ = in(wt, []string{"GH_TOKEN=work-inherited"}, "shim-exec", "gh")
	must(t, strings.Contains(out, both), "worktree: %s", out)
	// GH_TOKEN as a separate token must not win over the choice.
	s.tw("", nil, "unmap", "GITHUB_TOKEN", "GH_TOKEN", "--for", "gh")
	s.tw("work-"+randomToken("", 24)+"4", nil, "add", "GH_TOKEN", "--for", "gh")
	out, _, _ = in(client, nil, "shim-exec", "gh")
	must(t, strings.Contains(out, both), "separate GH_TOKEN: %s", out)
	// A subfolder can go back to the usual token.
	in(sub, nil, "use", "--remove", "none")
	plain := filepath.Join(s.root, "client", "plain")
	os.MkdirAll(filepath.Join(plain, ".git"), 0o755)
	_, errb, code = in(plain, nil, "use", "GITHUB_TOKEN=GITHUB_TOKEN")
	out, _, _ = in(plain, nil, "shim-exec", "gh")
	must(t, code == 0 && strings.Contains(out, "GITHUB_TOKEN:work"), "back to usual: %s %s", out, errb)
	// The usual token never steps in when the chosen one can't be used.
	s.tw("", nil, "edit", "github-client", "--no-agents")
	out, errb, _ = in(client, []string{"CLAUDECODE=1"}, "shim-exec", "gh")
	must(t, out == "" && strings.Contains(errb, "not run: this folder uses the token github-client"), "agent, off-limits: %s %s", out, errb)
	s.tw("", nil, "rm", "github-client", "--yes")
	out, errb, _ = in(client, []string{"GITHUB_TOKEN=work-inherited"}, "shim-exec", "gh")
	must(t, out == "" && strings.Contains(errb, "not run"), "deleted: %s %s", out, errb)
	out, _, code = in(client, nil, "use", "--remove", "GITHUB_TOKEN")
	must(t, code == 0 && strings.Contains(out, "usual tokens"), "remove: %s", out)
	os.Remove(filepath.Join(client, ".ocluso.toml"))
	out, _, _ = in(client, nil, "shim-exec", "gh")
	must(t, strings.Contains(out, "GITHUB_TOKEN:work"), "after removal: %s", out)
}
