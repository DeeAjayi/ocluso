package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOrigin(t *testing.T) {
	p := func(exe string, argv ...string) step { return stepOf(exe, argv) }
	zsh, term := p("/bin/zsh", "-zsh"), p("/System/Applications/Utilities/Terminal.app/Contents/MacOS/Terminal")
	tmp := filepath.Join(t.TempDir(), "updater")
	for _, c := range []struct {
		chain        []step
		from         string
		window, look bool
	}{
		{[]step{zsh, term}, "Terminal", true, false},
		{[]step{zsh, p("/usr/bin/login"), term}, "Terminal", true, false},
		{[]step{p("/bin/sh"), p("/usr/bin/make", "make", "deploy"), zsh, term}, "make", false, false},
		{[]step{p("/opt/homebrew/bin/terragrunt-0.99.1"), zsh, term}, "terragrunt", false, false},
		{[]step{p("/opt/homebrew/bin/node", "node", "server.js"), zsh, term}, "node in ~/shop", false, false},
		{[]step{p("/opt/homebrew/Frameworks/Python.framework/Versions/3.14/Resources/Python.app/Contents/MacOS/Python", "python3", "x.py"), zsh, term}, "python in ~/shop", false, false},
		{[]step{p("/bin/sh"), p("/opt/homebrew/bin/node", "node", "/opt/homebrew/bin/npm", "install", "left-pad"), zsh, term}, "npm install in ~/shop", false, true},
		{[]step{p("/bin/sh"), p("/opt/homebrew/bin/node", "npm install left-pad", "", ""), zsh, term}, "npm install in ~/shop", false, true},
		{[]step{p("/opt/homebrew/bin/node", "node", "setup.js"), p("/bin/sh"), p("/opt/homebrew/bin/node", "node", "/opt/homebrew/lib/node_modules/pnpm/bin/pnpm.cjs", "i"), zsh}, "pnpm i in ~/shop", false, true},
		{[]step{p("/bin/sh"), p("/opt/homebrew/bin/node", "npm run dev"), zsh, term}, "npm run", false, false},
		{[]step{p("/usr/libexec/git-core/git-remote-https"), p("/usr/bin/git"), zsh, term}, "Terminal", true, false},
		{[]step{p(tmp), zsh, term}, "updater", false, true},
		{[]step{p(filepath.Join(os.TempDir(), "go-build123", "b001", "exe", "main")), zsh, term}, "go in ~/shop", false, false},
		{[]step{zsh}, "the background", false, false},
		{nil, "the background", false, false},
	} {
		from, window, why := origin(c.chain, "~/shop")
		if from != c.from || window != c.window || (why != "") != c.look {
			t.Errorf("%v: %q %v %q, want %q", chainNames(c.chain), from, window, why, c.from)
		}
	}
	// What is installed may have a key in its address.
	if s := p("/x/node", "node", "/x/npm", "ghp_abcdefghijklmnopqrstuvwxyz0123456789"); strings.Contains(s.name, "ghp_") {
		t.Error(s.name)
	}
}
