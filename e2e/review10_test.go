package e2e

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What a review of logins, short-lived keys and `hacked --cancel` found.

// gh can delete its token and then fail.
func TestLoginsGHFailsHalfway(t *testing.T) {
	s := newSandbox(t)
	tok := randomToken("ghp_", 36)
	os.WriteFile(filepath.Join(s.fakebin, "gh"), []byte(strings.Replace(fakeGH, `[ -n "$FAILOUT" ] && exit 1; rm "$HOME/gh-keychain" "$d/hosts.yml"`, `rm "$HOME/gh-keychain"; exit 1`, 1)), 0o755)
	os.MkdirAll(filepath.Join(s.home, ".config", "gh"), 0o755)
	os.WriteFile(filepath.Join(s.home, ".config", "gh", "hosts.yml"), []byte("github.com:\n    users:\n        me:\n    user: me\n"), 0o600)
	os.WriteFile(filepath.Join(s.home, "gh-keychain"), []byte(tok+"\n"), 0o600)
	out, errb, code := s.tw("", s.withShims(), "logins", "move", "gh", "--yes")
	list, _, _ := s.tw("", nil, "list", "--quiet")
	must(t, code == 0 && strings.Contains(list, "GH_LOGIN") && strings.Contains(errb, "no longer has the token"), "the only copy is gone: %s%s%s", out, errb, list)
}

// Two computers with one 1Password vault must not overwrite each other.
func TestLoginsStayOnThisMachine(t *testing.T) {
	b := newTouchBox(t)
	b.do("", "backend", "1password")
	tok := randomToken("npm_", 36)
	os.WriteFile(filepath.Join(b.home, ".npmrc"), []byte("//registry.npmjs.org/:_authToken="+tok+"\n"), 0o600)
	out, errb, code := b.tw("", append(b.withShims(), b.env...), "logins", "move", "npm", "--yes")
	must(t, code == 0 && b.stored("ocluso", "NPM_LOGIN"), "in the keychain: %s%s", out, errb)
	b.assertNoLeak(tok)
	out, errb, code = b.tw("", append(b.withShims(), b.env...), "logins", "restore", "npm", "--yes")
	must(t, code == 0 && strings.Contains(b.read(".npmrc"), tok) && !b.stored("ocluso", "NPM_LOGIN"), "restore: %s%s", out, errb)
}

func TestNPMCommandBehindOptions(t *testing.T) {
	s := newSandbox(t)
	os.WriteFile(filepath.Join(s.home, ".npmrc"), []byte("//registry.npmjs.org/:_authToken="+randomToken("npm_", 36)+"\n"), 0o600)
	os.WriteFile(filepath.Join(s.fakebin, "npm"), []byte("#!/usr/bin/perl\nprint $ENV{'npm_config_//registry.npmjs.org/:_authToken'} ? \"HAS\\n\" : \"none\\n\";\n"), 0o755)
	s.tw("", s.withShims(), "logins", "move", "npm", "--yes")
	npm := func(cmd string) string {
		out, _, _ := s.run(s.home, "", s.env(s.withShims()...), "/bin/sh", "-c", "npm "+cmd)
		return strings.TrimSpace(out)
	}
	for cmd, want := range map[string]string{"--prefix stage ci": "none", "-w team install": "none", "--what team install": "none", "-w packages/a publish": "HAS", "--loglevel verbose publish": "HAS", "--tag=next publish": "HAS", "owner add me pkg": "HAS"} {
		must(t, npm(cmd) == want, "npm %s: %s, want %s", cmd, npm(cmd), want)
	}
	// A newer `npm login` is the one that counts.
	os.WriteFile(filepath.Join(s.home, ".npmrc"), []byte("//registry.npmjs.org/:_authToken="+randomToken("npm_", 36)+"\n"), 0o600)
	must(t, npm("publish") == "none", "the old token must not win")
	out, _, _ := s.tw("", nil, "move", "--save", filepath.Join(s.home, "keys.json"))
	must(t, strings.Contains(out, "login of another program") || !strings.Contains(s.read("keys.json"), "NPM_LOGIN"), "move: %s", out)
}

func TestAWSConfigureAfterMove(t *testing.T) {
	s := newSandbox(t)
	id, secret := "AKIAABCDEFGHIJ234567", randomToken("zz", 38)
	sts, _ := fakeSTS(t, id)
	env := []string{"OCLUSO_TEST_AWS=" + sts.URL}
	p := filepath.Join(s.home, ".aws", "credentials")
	os.MkdirAll(filepath.Dir(p), 0o700)
	// A dead profile first must not keep the others from moving.
	os.WriteFile(p, []byte("[dead]\naws_access_key_id = AKIAZZZZZZZZZZ234567\naws_secret_access_key = "+randomToken("zz", 38)+"\n[default]\naws_access_key_id = "+id+"\naws_secret_access_key = "+secret+"\n"), 0o600)
	_, _, code := s.tw("", env, "logins", "move", "aws", "--yes")
	must(t, code != 0 && strings.Contains(s.read(".aws/credentials"), " aws-login default"), "default must move: %s", s.read(".aws/credentials"))
	moved := s.read(".aws/credentials")
	os.WriteFile(p, []byte(moved+"aws_access_key_id = AKIANEWNEWNEWN234567\naws_secret_access_key = "+randomToken("zz", 38)+"\n"), 0o600)
	out, _, _ := s.tw("", env, "logins")
	must(t, strings.Contains(out, "a plain key stands next to"), "list: %s", out)
	before := s.read(".aws/credentials")
	_, errb, code := s.tw("", env, "logins", "restore", "aws", "--yes")
	must(t, code != 0 && strings.Contains(errb, "has another key") && s.read(".aws/credentials") == before, "restore would break the file: %s", errb)
	// Our line is gone, the section isn't.
	os.WriteFile(p, []byte("[default]\nregion = eu-west-1\n"), 0o600)
	_, errb, code = s.tw("", env, "logins", "restore", "aws", "--yes")
	must(t, code == 0 && s.read(".aws/credentials") == "[default]\naws_access_key_id = "+id+"\naws_secret_access_key = "+secret+"\nregion = eu-west-1\n", "restore: %s%s", errb, s.read(".aws/credentials"))
}

// One marked half protects both, also where a single value is asked for.
func TestShortLivedEverywhere(t *testing.T) {
	b := newTouchBox(t)
	b.person("yes")
	id, secret := "AKIAABCDEFGHIJ234567", randomToken("zz", 38)
	sts, _ := fakeSTS(t, id)
	b.env = append(b.env, "OCLUSO_TEST_AWS="+sts.URL)
	b.do(id, "add", "AWS_ACCESS_KEY_ID")
	b.do(secret, "add", "AWS_SECRET_ACCESS_KEY")
	b.do("", "edit", "AWS_ACCESS_KEY_ID", "--short-lived")
	repo := filepath.Join(b.home, "app")
	os.MkdirAll(repo, 0o755)
	os.WriteFile(filepath.Join(repo, ".env"), []byte("S3_SECRET=ocluso://AWS_SECRET_ACCESS_KEY\n"), 0o644)
	b.run(repo, "", b.sandbox.env(b.env...), twBin, "trust", "--yes")
	look := `[ "$S3_SECRET" = "` + secret + `" ] && echo REAL; echo done`
	for _, lock := range []bool{false, true} {
		if lock {
			out, code := b.do("", "edit", "AWS_SECRET_ACCESS_KEY", "--touch-id")
			must(t, code == 0, "lock: %s", out)
		}
		for _, names := range [][]string{{}, {"-t", "AWS_ACCESS_KEY_ID", "-t", "AWS_SECRET_ACCESS_KEY"}} {
			out, errb, _ := b.run(repo, "", b.sandbox.env(b.env...), twBin, append(append([]string{"run"}, names...), "--", "sh", "-c", look)...)
			must(t, !strings.Contains(out, "REAL") && strings.Contains(errb, "short-lived"), "touch id %v, %v: %s%s", lock, names, out, errb)
		}
	}
	out, code := b.do("", "send", "AWS_SECRET_ACCESS_KEY", "github:acme/shop")
	must(t, code != 0 && strings.Contains(out, "temporary keys"), "send: %s", out)

	// One half behind Touch ID: the key as a whole is left alone.
	out, _ = b.do("", "hacked", "--cancel", "--dry-run")
	must(t, !strings.Contains(out, "stop working at once") && strings.Contains(out, "Behind Touch ID"), "cancel: %s", out)
	b.do("", "edit", "AWS_ACCESS_KEY_ID", "--no-short-lived")
	list, _ := b.do("", "list", "--json")
	must(t, !strings.Contains(list, "short_lived"), "both halves: %s", list)
}

// A provider that never knew the key has not cancelled it.
func TestCancelUnknownKey(t *testing.T) {
	s := newSandbox(t)
	asked := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = asked || r.Method == "DELETE"
		w.WriteHeader(401)
	}))
	defer srv.Close()
	s.tw(randomToken("gldt-", 30), nil, "add", "DEPLOY", "--provider", "gitlab", "--api-url", srv.URL)
	out, _, code := s.tw("", nil, "hacked", "--cancel", "--yes")
	must(t, code != 0 && strings.Contains(out, "NOT SURE") && !asked, "unknown: %s", out)
	out, _, _ = s.tw("", nil, "hacked", "--json", "--since", "30d")
	must(t, !strings.Contains(out, "cancelled_at"), "marked as cancelled: %s", out)
	out, _, _ = s.tw("", nil, "hacked", "--since", "30d")
	must(t, strings.Contains(out, "hacked --cancel --since 30d"), "the hint must keep the time: %s", out)
}

// What the app reads.
func TestAppReports(t *testing.T) {
	s := newSandbox(t)
	os.WriteFile(filepath.Join(s.fakebin, "gh"), []byte("#!/bin/sh\necho \"$*\" >> \"$HOME/gh-asked\"\n"), 0o755)
	os.MkdirAll(filepath.Join(s.home, ".config", "gh"), 0o755)
	os.WriteFile(filepath.Join(s.home, ".config", "gh", "hosts.yml"), []byte("github.com:\n    users:\n        me:\n"), 0o600)
	out, _, _ := s.tw("", nil, "logins", "--json")
	must(t, strings.Contains(out, "shims are not on PATH"), "no terminal is connected: %s", out)
	s.tw("", nil, "setup", "--yes", "--only", "shell")
	out, _, _ = s.tw("", nil, "logins", "--json")
	must(t, strings.Contains(out, `"state":"open"`) && s.read("gh-asked") == "", "a list must not read the token: %s %s", out, s.read("gh-asked"))

	// gh has the account but can't give the token: that must not look like success.
	_, errb, code := s.tw("", nil, "logins", "move", "gh", "--yes")
	must(t, code != 0 && strings.Contains(errb, "gh gave no token"), "silent: %d %s", code, errb)

	gone := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k := r.Header.Get("PRIVATE-TOKEN")
		if gone[k] {
			w.WriteHeader(401)
		} else if r.Method == "DELETE" {
			gone[k] = true
			w.WriteHeader(204)
		} else {
			w.Write([]byte(`{"name":"t","active":true,"username":"me"}`))
		}
	}))
	defer srv.Close()
	for _, n := range []string{"LAB_PROD", "LAB_TWO"} {
		s.tw(randomToken("zz", 30), nil, "add", n, "--provider", "gitlab", "--api-url", srv.URL)
	}
	out, _, code = s.tw("", nil, "protect", "--json")
	must(t, code == 0 && strings.Contains(out, `{"name":"LAB_PROD","how":"`) && !strings.Contains(out, "LAB_TWO"), "protect: %s", out)
	_, _, code = s.tw("", nil, "hacked", "--cancel", "LAB_TWO", "--json")
	must(t, code != 0 && len(gone) == 0, "--json alone must not cancel")
	out, _, code = s.tw("", nil, "hacked", "--cancel", "LAB_TWO", "--yes", "--json")
	must(t, code == 0 && strings.HasPrefix(out, `{"results":[{"name":"LAB_TWO","status":"cancelled"`) && len(gone) == 1, "cancel: %s", out)
}
