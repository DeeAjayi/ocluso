package agent

import "testing"

func TestGuardOwnFilesAndGit(t *testing.T) {
	gc := GuardContext{ManagedEnv: []string{"GITHUB_TOKEN"}}
	for _, c := range []string{
		`sed -i '' 's/true/false/' ~/.config/ocluso/tokens.json`,
		`cd /tmp && rm -rf ~/.config/ocluso/shims`,
		`rm -rf "$HOME/.config/ocluso"`,
		`cp /tmp/tokens.json ~/.config/ocluso/tokens.json`,
		`jq . x | tee $HOME/.config/ocluso/tokens.json`,
		"echo start\necho '#!/bin/sh' > ~/.config/ocluso/shims/gh",
		`bash -c 'rm ~/.config/ocluso/shims/gh'`,
		`printf 'protocol=https\nhost=github.com\n' | git credential fill`,
		`echo host=github.com | git credential-osxkeychain get`,
		`security -i`,
		`ocluso run -t GITHUB_TOKEN -- sh -c 'git remote set-url origin https://x-access-token:$GITHUB_TOKEN@github.com/a/b.git'`,
		`ocluso run -t GITHUB_TOKEN -- sh -c "git clone https://\${GITHUB_TOKEN}@github.com/a/b"`,
		`ocluso run -t GITHUB_TOKEN -- sh -c 'git clone https://${GITHUB_TOKEN}@github.com/a/b'`,
	} {
		if d := Evaluate(c, gc); !d.Deny {
			t.Errorf("should deny: %s", c)
		}
	}
	for _, c := range []string{
		`cat ~/.config/ocluso/tokens.json`,
		`ls -la ~/.config/ocluso/shims`,
		`cp ~/.config/ocluso/tokens.json /tmp/copy.json`,
		`grep -rn shim ~/.config/ocluso > /tmp/out.txt`,
		`sed -n 1,20p ~/.config/ocluso/shell/init.sh`,
		`git commit -m "docs: rm ~/.config/ocluso removes everything"`,
		`rm -rf ~/.config/other`,
		`rm -rf build && go build ./cmd/ocluso`,
		`rm -f dist/ocluso`,
		`git clone https://github.com/a/b`,
		`git clone git@github.com:a/b.git`,
		`git clone https://$HOST/a/b`,
		`git remote set-url origin https://github.com/$USER/b.git`,
		`ocluso run -t GITHUB_TOKEN -- sh -c 'git push https://x:$GITHUB_TOKEN@github.com/a/b main'`, // push saves nothing
		`git config credential.helper osxkeychain`,
		`git commit -m "git credential fill is blocked"`,
		`git -c credential.helper='!gh auth git-credential' push`,
		`aws ec2 describe-security-groups`,
	} {
		if d := Evaluate(c, gc); d.Deny {
			t.Errorf("should allow: %s (rule %s)", c, d.Rule)
		}
	}
}

func TestWriteIntoOclusoFolder(t *testing.T) {
	dir := "/home/u/.config/ocluso"
	for p, want := range map[string]bool{dir + "/tokens.json": true, dir + "/shims/gh": true, dir: true,
		"/home/u/.config/ocluso2/x": false, "/home/u/src/ocluso/main.go": false, "/home/u/..x": false} {
		if got := EvaluateWritePath(p, dir).Deny; got != want {
			t.Errorf("%s: deny=%v", p, got)
		}
	}
}

func TestFindParent(t *testing.T) {
	type procs map[int]process
	sh := func(parent int) process { return process{parent: parent, exe: "/bin/zsh", argv: []string{"zsh"}} }
	const app = "/Applications/Claude.app/Contents/MacOS/Claude"
	for name, c := range map[string]struct {
		ps   procs
		want string
	}{
		"claude in a terminal": {procs{9: sh(8), 8: {parent: 7, exe: "/opt/bin/claude"}}, "claude-code"},
		"versioned claude":     {procs{9: sh(8), 8: {parent: 7, exe: "/u/.local/share/claude/versions/2.1.0", argv: []string{"claude"}}}, "claude-code"},
		"claude in the app": {procs{9: sh(8), 8: {parent: 7, exe: "/u/claude-code/2/claude.app/Contents/MacOS/claude", argv: []string{"claude"}},
			7: {parent: 1, exe: app}}, "claude-code"},
		"gemini on node":         {procs{9: sh(8), 8: {parent: 1, exe: "/opt/bin/node", argv: []string{"node", "--no-warnings", "/opt/bin/gemini"}}}, "gemini-cli"},
		"codex by package path":  {procs{9: {parent: 1, exe: "/opt/bin/node", argv: []string{"node", "/x/node_modules/@openai/codex/bin/codex.js"}}}, "codex"},
		"aider on python":        {procs{9: {parent: 1, exe: "/opt/Python.app/Contents/MacOS/Python", argv: []string{"python3.13", "/u/bin/aider"}}}, "aider"},
		"through python":         {procs{9: {parent: 8, exe: "/opt/Python.app/Contents/MacOS/Python", argv: []string{"python3"}}, 8: {parent: 1, exe: "/b/claude"}}, "claude-code"},
		"nearest agent wins":     {procs{9: {parent: 8, exe: "/b/codex"}, 8: {parent: 1, exe: "/b/claude"}}, "codex"},
		"the app's own terminal": {procs{9: sh(8), 8: {parent: 1, exe: app, argv: []string{app}}}, ""},
		"an editor's terminal":   {procs{9: sh(8), 8: {parent: 7, exe: "/Applications/Cursor.app/Contents/Frameworks/Cursor Helper"}, 7: {parent: 1, exe: "/b/claude"}}, ""},
		"tmux an agent started":  {procs{9: sh(8), 8: {parent: 7, exe: "/opt/bin/tmux"}, 7: {parent: 1, exe: "/b/claude"}}, ""},
		"a plain terminal":       {procs{9: sh(8), 8: {parent: 7, exe: "login"}, 7: {parent: 1, exe: "/S/Terminal.app/Contents/MacOS/Terminal"}}, ""},
		"editing a file":         {procs{9: {parent: 8, exe: "/usr/bin/vim", argv: []string{"vim", "claude"}}, 8: sh(1)}, ""},
		"code that names it":     {procs{9: {parent: 1, exe: "/bin/sh", argv: []string{"sh", "-c", "claude"}}}, ""},
		"unknown":                {procs{}, ""},
		"a loop":                 {procs{9: sh(9)}, ""},
	} {
		got := ""
		if p := findParent(9, func(pid int) (process, bool) { p, ok := c.ps[pid]; return p, ok }); p != nil {
			got = p.Agent
		}
		if got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

func BenchmarkFindParent(b *testing.B) {
	for b.Loop() {
		FindParent()
	}
}
