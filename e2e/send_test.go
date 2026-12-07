package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ghStandIn keeps secrets as files, numbers every change instead of dating
// it, and logs its arguments and login.
const ghStandIn = `#!/bin/sh
d="$FAKE_GH"; echo "$* login=${GH_TOKEN:-none} debug=${GH_DEBUG:-off}" >>"$d/log"
[ -f "$d/down" ] && { echo "error connecting to api.github.com" >&2; exit 1; }
missing() { echo '{"message":"Not Found"}'; echo "gh: Not Found (HTTP 404)" >&2; exit 1; }
case "$1" in
api)
  case "$4" in
  repos/acme/shop|repos/Acme/shop) echo '{"full_name":"acme/shop","private":true,"visibility":"private"}' ;;
  repos/acme/open) echo '{"full_name":"acme/open","private":false,"visibility":"public"}' ;;
  */secrets/*) [ -f "$d/nodate" ] && { echo "gh: Bad Gateway (HTTP 502)" >&2; exit 1; }
    [ -f "$d/denied" ] && { echo "gh: Resource not accessible by personal access token (HTTP 403)" >&2; exit 1; }
    f="$d/$(echo "$4" | tr / _)"; [ -f "$f" ] || missing; echo "{\"name\":\"x\",\"updated_at\":\"$(cat "$f.n")\"}" ;;
  *) missing ;;
  esac ;;
repo) echo '{"nameWithOwner":"acme/open","url":"https://github.com/acme/open"}' ;;
secret)
  r=${5#github.com/}; kind=$7; [ "$6" = --env ] && kind="environments_$7"
  f="$d/repos_$(echo "$r" | tr / _)_${kind}_secrets_$3"
  [ -f "$d/echo" ] && { echo "boom $(cat)" >&2; exit 1; }
  [ -f "$d/losedate" ] && touch "$d/nodate"
  cat >"$f"; echo x >>"$d/count"; echo "2026-01-01T00:00:$(wc -l <"$d/count" | tr -d ' ')Z" >"$f.n" ;;
esac
`

func ghSandbox(t *testing.T) (s *sandbox, dir string, env []string) {
	s = newSandbox(t)
	dir = s.krDir + "-gh" // assertNoLeak skips it
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(s.fakebin, "gh"), []byte(ghStandIn), 0o755)
	return s, dir, []string{"FAKE_GH=" + dir, "GH_DEBUG=api"}
}

func TestSend(t *testing.T) {
	s, dir, env := ghSandbox(t)
	key, login := randomToken("zz_", 36), randomToken("ghp_", 36)
	_, errb, code := s.tw(key, nil, "add", "SHOP_KEY")
	must(t, code == 0, "add: %s", errb)
	_, errb, code = s.tw(login, nil, "add", "GITHUB_TOKEN", "--for", "gh", "--command-env", "gh=GH_TOKEN")
	must(t, code == 0, "add: %s", errb)
	at := func(f string) string { b, _ := os.ReadFile(filepath.Join(dir, f)); return string(b) }
	const actions = "repos_acme_shop_actions_secrets_SHOP_KEY"

	// Not for agents, and not without a yes.
	_, errb, code = s.tw("", append(env, "CLAUDECODE=1"), "send", "SHOP_KEY", "github:acme/shop", "--yes")
	must(t, code != 0 && strings.Contains(errb, "not available to AI agents"), "agent: %s", errb)
	_, errb, code = s.tw("", env, "send", "SHOP_KEY", "github:acme/shop")
	must(t, code != 0 && strings.Contains(errb, "nothing was sent") && at("log") == "", "no yes: %s", errb)
	out := onTTY(t, s, s.home, env, [][2]string{{"Send it? [y/N] ", "n\n"}}, "send", "SHOP_KEY", "github:Acme/shop")
	must(t, strings.Contains(out, "a private repository") && strings.Contains(out, "Nothing was sent") && at(actions) == "", "no: %s", out)

	out = onTTY(t, s, s.home, env, [][2]string{{"Send it? [y/N] ", "y\n"}}, "send", "SHOP_KEY", "github:Acme/shop")
	must(t, strings.Contains(out, "Sent SHOP_KEY to github:acme/shop (SHOP_KEY)") && at(actions) == key, "send: %s", out)
	must(t, strings.Contains(at("log"), "login="+login) && strings.Contains(at("log"), "debug=off") && !strings.Contains(at("log"), key), "the key must not be an argument, gh gets its login, and no debugging")

	for _, c := range [][]string{{"send", "GITHUB_TOKEN", "github:acme/shop", "--yes"}, {"send", "SHOP_KEY", "gitlab:acme/shop", "--yes"}, {"send", "SHOP_KEY", "github:acme/../x", "--yes"},
		{"send", "SHOP_KEY", "github:acme/none", "--yes"}, {"send", "SHOP_KEY", "github:acme/shop", "--app", "pages", "--yes"}, {"send", "SHOP_KEY", "--by-hand", randomToken("ghp_", 36)}, {"send", "SHOP_KEY", "--by-hand", "github:a/b"}} {
		_, errb, code = s.tw("", env, c...)
		must(t, code != 0, "%v must fail: %s", c[:3], errb)
	}

	// A secret ocluso didn't put there needs more than --yes.
	os.WriteFile(filepath.Join(dir, "repos_acme_open_actions_secrets_SHOP_KEY"), []byte("theirs"), 0o600)
	os.WriteFile(filepath.Join(dir, "repos_acme_open_actions_secrets_SHOP_KEY.n"), []byte("2025-05-05T00:00:00Z"), 0o600)
	out, errb, code = s.tw("", env, "send", "SHOP_KEY", "github:acme/open", "--yes")
	must(t, code != 0 && strings.Contains(out, "changed on 2025-05-05") && strings.Contains(errb, "--force") && at("repos_acme_open_actions_secrets_SHOP_KEY") == "theirs", "overwrite: %s %s", out, errb)

	_, errb, code = s.tw("", env, "send", "SHOP_KEY", "github", "--yes")
	must(t, code != 0 && strings.Contains(errb, "name the repository"), "this folder with --yes: %s", errb)
	out = onTTY(t, s, s.home, env, [][2]string{{"Send it? [y/N] ", "n\n"}}, "send", "SHOP_KEY", "github")
	must(t, strings.Contains(out, "github:acme/open (SHOP_KEY), a public repository"), "this folder: %s", out)
	out, errb, code = s.tw("", env, "send", "SHOP_KEY", "github:acme/shop", "--env", "prod", "--as", "other", "--yes")
	must(t, code == 0 && at("repos_acme_shop_environments_prod_secrets_OTHER") == key, "environment: %s %s", out, errb)
	_, errb, code = s.tw("", env, "send", "SHOP_KEY", "--by-hand", "Cursor")
	must(t, code == 0, "by hand: %s", errb)
	out, _, _ = s.tw("", env, "hacked")
	must(t, strings.Contains(out, "Copies in github:acme/shop (SHOP_KEY), github:acme/shop (OTHER, environment prod), Cursor"), "hacked: %s", out)

	// Replacing the key replaces the copies, except one somebody else changed.
	os.WriteFile(filepath.Join(dir, "repos_acme_shop_environments_prod_secrets_OTHER"), []byte("theirs"), 0o600)
	os.WriteFile(filepath.Join(dir, "repos_acme_shop_environments_prod_secrets_OTHER.n"), []byte("2026-06-06T00:00:00Z"), 0o600)
	key2 := randomToken("zz_", 36)
	out, errb, code = s.tw(key2, env, "rotate", "SHOP_KEY", "--stdin")
	must(t, code == 0 && at(actions) == key2 && strings.Contains(out, "Updated the copy in github:acme/shop (SHOP_KEY)"), "rotate: %s %s", out, errb)
	must(t, at("repos_acme_shop_environments_prod_secrets_OTHER") == "theirs" && strings.Contains(errb, "it was changed on GitHub since") && strings.Contains(out, "Cursor still has the old value"), "left alone: %s %s", out, errb)
	out, _, code = s.tw("", env, "list")
	must(t, strings.Contains(out, "an old value is still in Cursor") && strings.Contains(out, "environment prod"), "list: %s", out)
	_, errb, code = s.tw("", env, "send", "SHOP_KEY", "--forget", "github:acme/shop", "--env", "prod")
	must(t, code == 0, "forget: %s", errb)

	// GitHub is down: the rotation stands, and `send NAME` catches up.
	os.WriteFile(filepath.Join(dir, "down"), nil, 0o600)
	key3 := randomToken("zz_", 36)
	out, errb, code = s.tw(key3, env, "rotate", "SHOP_KEY", "--stdin")
	must(t, code == 0 && strings.Contains(errb, "was not updated") && at(actions) == key2, "down: %s %s", out, errb)
	os.Remove(filepath.Join(dir, "down"))
	out = onTTY(t, s, s.home, env, [][2]string{{"have you put the current SHOP_KEY there? [y/N] ", "y\n"}}, "send", "SHOP_KEY")
	must(t, at(actions) == key3 && strings.Contains(out, "Cursor has the current SHOP_KEY"), "catch up: %s", out)
	out, _, _ = s.tw("", env, "send")
	must(t, strings.Count(out, "up to date") == 2 && !strings.Contains(out, "OLD"), "table: %s", out)

	// Without GitHub's date, ocluso can't tell whose value is there, so it asks.
	os.WriteFile(filepath.Join(dir, "losedate"), nil, 0o600)
	s.tw(randomToken("zz_", 36), env, "rotate", "SHOP_KEY", "--stdin")
	os.Remove(filepath.Join(dir, "losedate"))
	os.Remove(filepath.Join(dir, "nodate"))
	was := at(actions)
	_, errb, _ = s.tw(key3, env, "rotate", "SHOP_KEY", "--stdin", "--force")
	must(t, at(actions) == was && strings.Contains(errb, "can't tell whether somebody else changed it") && strings.Contains(errb, "ocluso send SHOP_KEY github:acme/shop --as SHOP_KEY --app actions"), "no date: %s", errb)
	out, errb, code = s.tw("", env, "send", "SHOP_KEY", "github:acme/shop", "--as", "SHOP_KEY", "--app", "actions", "--yes", "--force")
	must(t, code == 0 && at(actions) == key3, "by hand: %s %s", out, errb)
	s.tw("", env, "send", "SHOP_KEY", "--by-hand", "Cursor")

	// --no-send, and what gh prints never shows the key.
	key4 := randomToken("zz_", 36)
	out, _, _ = s.tw(key4, env, "rotate", "SHOP_KEY", "--stdin", "--no-send")
	must(t, at(actions) == key3 && strings.Contains(out, "The old value is still in 2 copies elsewhere"), "--no-send: %s", out)
	os.WriteFile(filepath.Join(dir, "echo"), nil, 0o600)
	_, errb, code = s.tw("", env, "send", "SHOP_KEY")
	must(t, code == 1 && strings.Contains(errb, "boom [REDACTED:key]"), "echo: %s", errb)
	os.Remove(filepath.Join(dir, "echo"))
	os.WriteFile(filepath.Join(dir, "denied"), nil, 0o600)
	_, errb, code = s.tw("", env, "send", "SHOP_KEY", "github:acme/shop", "--yes")
	must(t, code != 0 && strings.Contains(errb, "Secrets permission"), "403: %s", errb)

	out, _, _ = s.tw("", env, "rm", "SHOP_KEY", "--yes")
	must(t, strings.Contains(out, "Copies of SHOP_KEY stay in"), "rm: %s", out)
	for _, k := range []string{key, key2, key3, key4, login} {
		s.assertNoLeak(k)
	}
}

func TestMove(t *testing.T) {
	s := newSandbox(t)
	a, b, c := randomToken("zz_", 36), randomToken("zz_", 36), randomToken("zz_", 36)
	opDir := filepath.Join(s.krDir+"-op", "op")
	env := []string{"OCLUSO_OP=" + fakeOpBin, "FAKE_OP_DIR=" + opDir}
	add := func(v string, args ...string) {
		t.Helper()
		_, errb, code := s.tw(v, env, append([]string{"add"}, args...)...)
		must(t, code == 0, "add %s: %s", args[0], errb)
	}
	add(a, "PASTED_KEY", "--for", "tofu", "--rotate-every", "30d", "--expires", "90d", "--no-agents", "--check-cmd", "true", "--note", "mine "+randomToken("ghp_", 36))
	add(b, "OP_KEY", "--store", "1password", "--for", "gh")
	add(c, "OTHER_KEY")
	s.tw("", env, "send", "PASTED_KEY", "--by-hand", "Cursor")
	_, _, code := s.tw("", append(env, "CLAUDECODE=1"), "move", "--save")
	must(t, code != 0, "not for agents")
	list := filepath.Join(s.root, "list.json")
	out, errb, code := s.tw("", env, "move", "--save", list)
	must(t, code == 0 && strings.Contains(out, "Only on this computer: OTHER_KEY, PASTED_KEY") && strings.Contains(out, "The note of PASTED_KEY was left out"), "save: %s %s", out, errb)
	_, errb, code = s.tw("", env, "move", "--save", list)
	must(t, code != 0 && strings.Contains(errb, "exists already"), "overwrite: %s", errb)

	// A new computer: the same 1Password, nothing else.
	n := newSandbox(t)
	out, _, code = n.tw("", env, "move", list, "--dry-run")
	must(t, code == 0 && strings.Contains(out, "3 to set up here") && strings.Contains(out, "Nothing was changed"), "dry run: %s", out)
	_, errb, code = n.tw("", env, "move", list)
	must(t, code != 0 && strings.Contains(errb, "in a terminal"), "pipe: %s", errb)
	fresh := randomToken("zz_", 36)
	out = onTTY(t, n, n.home, env, [][2]string{{"set these up? [y/N] ", "y\n"}, {"OTHER_KEY: ", "\n"}, {"PASTED_KEY: ", fresh + "\n"}}, "move", list)
	must(t, strings.Contains(out, "2 of 3 keys set up") && strings.Contains(out, "Still missing: OTHER_KEY") && strings.Contains(out, "had an end date") && strings.Contains(out, "PASTED_KEY --check-cmd"), "move: %s", out)
	out, _, _ = n.tw("", env, "list", "--json")
	var v struct {
		Tokens []struct {
			Name, Store  string
			Commands     []string
			Agent_denied bool
			Rotate       int `json:"rotate_every_days"`
			Expires_at   *string
			Health       struct{ Reasons []string }
		}
	}
	must(t, json.Unmarshal([]byte(out), &v) == nil && len(v.Tokens) == 2, "list: %s", out)
	op, pasted := v.Tokens[0], v.Tokens[1]
	must(t, op.Store == "1password" && op.Commands[0] == "gh", "1Password key: %+v", op)
	must(t, pasted.Agent_denied && pasted.Rotate == 30 && pasted.Expires_at == nil && strings.Contains(strings.Join(pasted.Health.Reasons, " "), "an old value is still in Cursor"), "pasted key: %+v", pasted)
	out, _, code = n.tw("", env, "run", "-t", "OP_KEY,PASTED_KEY", "--", "sh", "-c", `[ ${#OP_KEY}${#PASTED_KEY} = 3939 ] && echo both`)
	must(t, code == 0 && strings.Contains(out, "both"), "use: %s", out)
	out, _, _ = n.tw("", env, "move", list, "--dry-run")
	must(t, strings.Contains(out, "1 to set up here, 2 already here"), "again: %s", out)

	// A list somebody tampered with.
	raw, _ := os.ReadFile(list)
	x := newSandbox(t)
	for what, r := range map[string][3]string{
		"name":     {`"OTHER_KEY"`, `"--x"`, "Left out: "},
		"own name": {`"name": "OTHER_KEY"`, `"name": "_ocluso.log-token"`, "ocluso's own"},
		"command":  {`"tofu"`, `"../tofu"`, "Left out: PASTED_KEY"},
		"copy":     {`"Cursor"`, `"a\u001b[2Jb"`, "Left out: PASTED_KEY"},
		"variable": {`"OTHER_KEY"
      ]`, `"GIT_SSH_COMMAND"
      ]`, "$GIT_SSH_COMMAND decides what programs run"},
		"odd variable": {`"OTHER_KEY"
      ]`, `"MY_VAR"
      ]`, "you paste it, as $MY_VAR"},
		"vault": {`"keys": [`, `"backend": "1password", "op_vault": "Eve", "keys": [`, "CHECK: keys in 1Password are kept in the vault Eve, and every key you add from now on goes there"},
	} {
		text := strings.Replace(string(raw), r[0], r[1], 1)
		must(t, text != string(raw), "%s: nothing to tamper with in %s", what, raw)
		os.WriteFile(list+".x", []byte(text), 0o600)
		out, errb, code = x.tw("", env, "move", list+".x", "--dry-run")
		must(t, code == 0 && strings.Contains(out, r[2]) && !strings.Contains(out, "\x1b"), "%s: %s %s", what, out, errb)
	}
	os.WriteFile(list+".x", []byte(strings.Replace(string(raw), `"ocluso_move": 1`, `"ocluso_move": 2`, 1)), 0o600)
	_, errb, code = x.tw("", env, "move", list+".x")
	must(t, code != 0 && strings.Contains(errb, "newer ocluso"), "format: %s", errb)
	for _, k := range []string{a, b, c, fresh} {
		s.assertNoLeak(k)
		n.assertNoLeak(k)
	}
}

// Settings that only some keys have.
func TestMoveSettings(t *testing.T) {
	s := newSandbox(t)
	for _, c := range [][]string{{"LAB", "--api-url", "https://bob:hunter22pass@git.example.com"}, {"LAB2", "--api-url", "git.example.com"},
		{"OPENAI_API_KEY", "--provider", "openai", "--stand-in", "--header", "Openai-Organization: acme"}} {
		_, errb, code := s.tw(randomToken("zz_", 30), nil, append([]string{"add"}, c...)...)
		must(t, code == 0, "add: %s", errb)
	}
	list := filepath.Join(s.root, "l.json")
	out, errb, code := s.tw("", nil, "move", "--save", list)
	b, _ := os.ReadFile(list)
	must(t, code == 0 && strings.Count(out, "The --api-url of") == 2 && !strings.Contains(string(b), "hunter22") && strings.Contains(string(b), "Openai-Organization: acme"), "save: %s %s %s", out, errb, b)

	n := newSandbox(t)
	out = onTTY(t, n, n.home, nil, [][2]string{{"set these up? [y/N] ", "y\n"}, {"LAB: ", "\n"}, {"LAB2: ", "\n"}, {"OPENAI_API_KEY: ", randomToken("sk-", 40) + "\n"}}, "move", list)
	must(t, strings.Contains(out, "1 of 3 keys set up"), "move: %s", out)
	out, _, _ = n.tw("", nil, "list", "--json")
	must(t, strings.Contains(out, "Openai-Organization: acme"), "header: %s", out)
}

// A key kept in 1Password and replaced there, not through ocluso.
func TestSendNoticesReplacedKey(t *testing.T) {
	s, dir, env := ghSandbox(t)
	env = append(env, "OCLUSO_OP="+fakeOpBin, "FAKE_OP_DIR="+filepath.Join(s.krDir+"-op", "op"))
	old, now := randomToken("zz_", 36), randomToken("zz_", 36)
	_, errb, code := s.tw(old, env, "add", "SHOP_KEY", "--store", "1password")
	must(t, code == 0, "add: %s", errb)
	_, errb, code = s.tw("", env, "send", "SHOP_KEY", "github:acme/shop", "--yes")
	must(t, code == 0, "send: %s", errb)
	filepath.WalkDir(s.krDir+"-op", func(p string, d os.DirEntry, err error) error {
		if b, _ := os.ReadFile(p); strings.Contains(string(b), old) {
			os.WriteFile(p, []byte(strings.ReplaceAll(string(b), old, now)), 0o600)
		}
		return nil
	})
	out, errb, code := s.tw("", env, "send", "SHOP_KEY")
	b, _ := os.ReadFile(filepath.Join(dir, "repos_acme_shop_actions_secrets_SHOP_KEY"))
	must(t, code == 0 && string(b) == now && strings.Contains(out, "Updated the copy"), "replaced in 1Password: %s %s", out, errb)
}

// gh signs in with the key this folder uses, and the company's rules hold.
func TestSendLogin(t *testing.T) {
	s, dir, env := ghSandbox(t)
	client := randomToken("ghp_", 36)
	s.tw(randomToken("zz_", 36), nil, "add", "SHOP_KEY")
	s.tw(randomToken("ghp_", 36), nil, "add", "GITHUB_TOKEN", "--for", "gh", "--command-env", "gh=GH_TOKEN")
	s.tw(client, nil, "add", "github-client")
	repo := filepath.Join(s.root, "client")
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	_, errb, code := s.run(repo, "", s.env(env...), twBin, "use", "GITHUB_TOKEN=github-client")
	must(t, code == 0, "use: %s", errb)
	_, errb, code = s.run(repo, "", s.env(append(env, "GH_TOKEN=from-the-shell")...), twBin, "send", "SHOP_KEY", "github:acme/shop", "--yes")
	log, _ := os.ReadFile(filepath.Join(dir, "log"))
	must(t, code == 0 && strings.Contains(string(log), "login="+client) && !strings.Contains(string(log), "from-the-shell"), "login: %s", errb)
	out, _, _ := s.tw("", nil, "log")
	must(t, strings.Contains(out, "github-client"), "the login is in the log: %s", out)
	rules := filepath.Join(s.root, "policy.json")
	os.WriteFile(rules, []byte(`{"version":1,"require_stand_in":["github"]}`), 0o644)
	_, errb, code = s.tw("", append(env, "OCLUSO_TEST_POLICY="+rules), "send", "SHOP_KEY", "github:acme/shop", "--yes")
	must(t, code != 0 && strings.Contains(errb, "may only be used through a stand-in"), "policy: %s", errb)
}
