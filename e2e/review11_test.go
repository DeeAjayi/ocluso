package e2e

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A 403 says nothing about the key: it must not stand in the way of cancelling
// it, and must never make it look dead.
func TestCancelBehindProxy(t *testing.T) {
	s := newSandbox(t)
	mode, dead, asked := "ok", false, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" {
			asked++
		}
		switch {
		case mode == "proxy", mode == "checks" && r.Method == "GET" && !dead:
			w.WriteHeader(403)
		case dead:
			w.WriteHeader(401)
		case r.Method == "DELETE":
			dead = true
			w.WriteHeader(204)
		default:
			w.Write([]byte(`{"name":"t","active":true,"username":"me"}`))
		}
	}))
	defer srv.Close()
	s.tw(randomToken("zz", 30), nil, "add", "LAB", "--provider", "gitlab", "--api-url", srv.URL)
	out, _, code := s.tw("", nil, "check", "LAB")
	must(t, code == 0, "check: %s", out)

	mode = "proxy"
	s.tw("", nil, "check", "LAB")
	out, _, code = s.tw("", nil, "hacked", "--cancel", "--yes")
	must(t, code != 0 && asked == 1 && strings.Contains(out, "STILL LIVE LAB"), "everything blocked: %d %s", asked, out)
	out, _, _ = s.tw("", nil, "hacked", "--json")
	must(t, !strings.Contains(out, "cancelled_at") && !strings.Contains(out, `"rejected"`), "looks dead: %s", out)

	mode = "checks"
	out, _, code = s.tw("", nil, "hacked", "--cancel", "--yes")
	must(t, code == 0 && dead && strings.Contains(out, "it no longer works"), "only the check was blocked: %s", out)

	// It worked once, so a clear no means that it is dead, also after a 403.
	s2 := newSandbox(t)
	mode, dead = "ok", false
	s2.tw(randomToken("zz", 30), nil, "add", "LAB", "--provider", "gitlab", "--api-url", srv.URL)
	s2.tw("", nil, "check", "LAB")
	mode = "proxy"
	s2.tw("", nil, "check", "LAB")
	mode, dead = "ok", true
	out, _, _ = s2.tw("", nil, "check", "LAB", "--json")
	must(t, strings.Contains(out, `"dead": true`), "check: %s", out)
	out, _, _ = s2.tw("", nil, "hacked", "--json")
	must(t, strings.Contains(out, `"rejected":true`), "rejected: %s", out)
}

// A new login of gh itself: gh can make it, and it wins.
func TestLoginsGHAgain(t *testing.T) {
	s := newSandbox(t)
	old, fresh := randomToken("gho_", 36), randomToken("gho_", 36)
	gh := strings.Replace(fakeGH, `case "$*" in`, `case "$*" in
"auth login"|"auth refresh"*) if [ -n "$GH_TOKEN" ]; then echo "GH_TOKEN is being used" >&2; exit 1; fi; printf '%s' "$FRESH" > "$HOME/gh-keychain"; printf 'github.com:\n    users:\n        me:\n    user: me\n' > "$d/hosts.yml";;
"who") if [ "$GH_TOKEN" = "$OLD" ]; then echo ours; else echo "own$GH_TOKEN"; fi;;`, 1)
	os.WriteFile(filepath.Join(s.fakebin, "gh"), []byte(gh), 0o755)
	os.MkdirAll(filepath.Join(s.home, ".config", "gh"), 0o755)
	os.WriteFile(filepath.Join(s.home, ".config", "gh", "hosts.yml"), []byte("github.com:\n    users:\n        me:\n    user: me\n"), 0o600)
	os.WriteFile(filepath.Join(s.home, "gh-keychain"), []byte(old+"\n"), 0o600)
	env := append(s.withShims(), "GH_TOKEN=", "OLD="+old, "FRESH="+fresh)
	out, errb, code := s.tw("", env, "logins", "move", "gh", "--yes")
	must(t, code == 0, "move: %s%s", out, errb)
	sh := s.env(env...)
	out, _, _ = s.run(s.home, "", sh, "/bin/sh", "-c", "gh who")
	must(t, strings.TrimSpace(out) == "ours", "before: %s", out)
	_, errb, code = s.run(s.home, "", sh, "/bin/sh", "-c", "gh auth login")
	must(t, code == 0 && strings.Contains(errb, "logins drop gh"), "gh auth login: %d %s", code, errb)
	out, errb, _ = s.run(s.home, "", sh, "/bin/sh", "-c", "gh who")
	must(t, strings.TrimSpace(out) == "own" && strings.Contains(errb, "signed in to gh again"), "after: %s%s", out, errb)

	// What can't be deleted must not be called deleted.
	if os.Getuid() != 0 {
		kr := filepath.Join(s.krDir, "ocluso")
		os.Chmod(kr, 0o555)
		out, errb, code = s.tw("", env, "logins", "drop", "gh", "--yes")
		os.Chmod(kr, 0o755)
		list, _, _ := s.tw("", env, "list", "--quiet")
		must(t, code != 0 && strings.Contains(errb, "still in the keychain") && strings.Contains(list, "GH_LOGIN"), "drop: %s%s%s", out, errb, list)
	}
	_, errb, code = s.tw("", env, "logins", "drop", "gh", "--yes")
	must(t, code == 0, "drop: %s", errb)
	out, errb, code = s.tw("", env, "logins", "move", "gh", "--yes")
	must(t, code == 0 && strings.Contains(out, "GH_LOGIN") && s.read("gh-keychain") == "", "move again: %s%s", out, errb)
	s.assertNoLeak(fresh)
	s.assertNoLeak(old)
}

// Two servers on one Host line: only the one with the new key may change.
func TestSSHReplaceOnSharedLine(t *testing.T) {
	s, env := sshBox(t)
	h := newSSHHost(t)
	h.home = filepath.Join(s.root, "server")
	os.MkdirAll(filepath.Join(h.home, ".ssh"), 0o700)
	dir := filepath.Join(s.home, ".ssh")
	old, conf := filepath.Join(dir, "old"), filepath.Join(dir, "config")
	keygen(t, old, "ed25519", "")
	do := func(args ...string) string {
		t.Helper()
		out, errb, code := s.tw("", env, append([]string{"ssh"}, args...)...)
		must(t, code == 0, "%v: %s%s", args, out, errb)
		return out
	}
	do("new", "web")
	os.WriteFile(conf, []byte("Host web db !dbx\n  User me\n  IdentityFile "+old+"\n\nHost *\n  ServerAliveInterval 60\n"), 0o600)
	out := do("use", "web", "web", "--instead-of", old, "--yes", "--json")
	got := readAll(t, conf)
	must(t, strings.HasPrefix(got, "Host web\n  User me\n  IdentityFile ~/.ssh/ocluso-web\n\nHost db !dbx\n  User me\n  IdentityFile "+old+"\n\nHost *\n"), "split: %s", got)
	must(t, strings.Contains(out, `"db"`) && strings.Contains(out, `"still"`), "who still uses it: %s", out)

	// Two names for one server stay together.
	ip, port, _ := net.SplitHostPort(h.addr)
	os.WriteFile(conf, []byte("Host web w\n  HostName "+ip+"\n  Port "+port+"\n  IdentityFile "+old+"\n"), 0o600)
	do("use", "web", "web", "--instead-of", old, "--yes")
	got = readAll(t, conf)
	must(t, strings.HasPrefix(got, "Host web w\n") && !strings.Contains(got, old), "one server: %s", got)

	// --dry-run either previews or is refused.
	was := readAll(t, conf)
	for _, a := range [][]string{{"off", "--yes"}, {"on"}, {"new", "x"}, {"add", "web", "web"}, {"unadd", "web", "web", "--key", old, "--yes"}} {
		_, _, code := s.tw("", env, append(append([]string{"ssh"}, a...), "--dry-run")...)
		must(t, code != 0 && readAll(t, conf) == was, "%v --dry-run", a)
	}
}

// Found by review: after a takeover, gh and npm must choose the way they did before.
func TestLoginsChooseAsBefore(t *testing.T) {
	s := newSandbox(t)
	tok := randomToken("gho_", 36)
	gh := strings.Replace(fakeGH, `case "$*" in`, `case "$*" in
"who") if [ "$GH_TOKEN" = "$OLD" ]; then echo ours; else echo "other $GH_TOKEN$GITHUB_TOKEN"; fi;;`, 1)
	os.WriteFile(filepath.Join(s.fakebin, "gh"), []byte(gh), 0o755)
	hosts := filepath.Join(s.home, ".config", "gh", "hosts.yml")
	os.MkdirAll(filepath.Dir(hosts), 0o755)
	const mine = "github.com:\n    users:\n        me:\n    user: me\n"
	os.WriteFile(hosts, []byte(mine+"acme.ghe.com:\n    users:\n        me:\n"), 0o600)
	os.WriteFile(filepath.Join(s.home, "gh-keychain"), []byte(tok+"\n"), 0o600)
	env := append(s.withShims(), "GH_TOKEN=", "OLD="+tok)
	out, _, _ := s.tw("", env, "logins", "move", "gh", "--yes")
	must(t, strings.Contains(out, "acme.ghe.com") && s.read("gh-keychain") != "", "its token would go to ghe.com: %s", out)
	os.WriteFile(hosts, []byte(mine), 0o600)

	// The real gh comes first on PATH: it would be signed out.
	late := "PATH=" + filepath.Join(s.home, ".local", "bin") + ":" + s.fakebin + ":" + filepath.Join(s.home, ".config", "ocluso", "shims") + ":/usr/bin:/bin"
	out, _, _ = s.tw("", append(env, late), "logins", "move", "gh", "--yes")
	must(t, strings.Contains(out, "come after the program") && s.read("gh-keychain") != "", "shims too late: %s", out)

	out, errb, code := s.tw("", env, "logins", "move", "gh", "--yes")
	must(t, code == 0, "move: %s%s", out, errb)
	out, _, _ = s.run(s.home, "", s.env(env...), "/bin/sh", "-c", "gh who; GITHUB_TOKEN=chosen gh who; GH_TOKEN=chosen gh who")
	must(t, out == "ours\nother chosen\nother chosen\n", "the user's own choice must win: %s", out)
	out, errb, _ = s.tw("", env, "migrate", "--to", "testfile", "GH_LOGIN")
	must(t, strings.Contains(errb, "own login"), "migrate: %s%s", out, errb)

	// To 0.9, an entry with rules it doesn't know is incomplete.
	b := text(filepath.Join(s.home, ".config", "ocluso", "tokens.json"))
	must(t, strings.Contains(b, `"store": "needs-ocluso-0.4:`), "0.9 would hand it out: %s", b)
	s.assertNoLeak(tok)
}
