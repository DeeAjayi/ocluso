package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Commands the desktop app relies on.

const matchScript = `[ "$( (printf %s "$K" | sha256sum 2>/dev/null || printf %s "$K" | shasum -a 256) | cut -d' ' -f1)" = "$WANT" ] && echo MATCH`

func (s *sandbox) holds(name, value string) bool {
	out, _, _ := s.tw("", []string{"WANT=" + sha(value)}, "run", "-t", name, "--", "sh", "-c", matchScript)
	return strings.Contains(out, "MATCH")
}

func TestRotateCheckKeepsOldValueWhenRejected(t *testing.T) {
	s := newSandbox(t)
	old, bad, good := randomToken("old-", 30), randomToken("bad-", 30), randomToken("good-", 30)
	_, errb, code := s.tw(old, nil, "add", "K", "--expires", "2030-01-01", "--check-cmd", `case "$K" in bad-*) exit 1;; esac`)
	must(t, code == 0, "add: %s", errb)

	_, errb, code = s.tw(bad, nil, "rotate", "K", "--check")
	must(t, code != 0 && strings.Contains(errb, "was not changed"), "rejected value accepted: %d %s", code, errb)
	must(t, s.holds("K", old), "the working value was overwritten")

	out, errb, code := s.tw(good, nil, "rotate", "K", "--check")
	must(t, code == 0 && strings.Contains(out, "valid") && strings.Contains(out, "2030-01-01"), "rotate: %s %s", out, errb)
	must(t, s.holds("K", good), "the new value was not stored")
	lj, _, _ := s.tw("", nil, "list", "--json")
	must(t, strings.Contains(lj, `"status": "valid"`), "check result not recorded: %s", lj)
	for _, v := range []string{old, bad, good} {
		s.assertNoLeak(v)
	}
}

// The check command may be a shim, which injects the stored value.
func TestRotateCheckTestsTheNewValueNotTheShims(t *testing.T) {
	s := newSandbox(t)
	os.WriteFile(filepath.Join(s.fakebin, "vendorcli"), []byte("#!/bin/sh\ncase \"$K\" in good-*) exit 0;; esac; exit 1\n"), 0o755)
	_, errb, code := s.tw(randomToken("expired-", 30), nil, "add", "K", "--for", "vendorcli", "--check-cmd", "vendorcli whoami")
	must(t, code == 0, "add: %s", errb)
	shims := filepath.Join(s.home, ".config", "tokenward", "shims")
	_, err := os.Stat(filepath.Join(shims, "vendorcli"))
	must(t, err == nil, "no shim: %v", err)
	path := "PATH=" + shims + ":" + s.fakebin + ":/usr/bin:/bin"
	good := randomToken("good-", 30)
	_, errb, code = s.tw(good, []string{path}, "rotate", "K", "--check")
	must(t, code == 0, "good value refused: %s", errb)
	_, _, code = s.tw(randomToken("bad-", 30), []string{path}, "rotate", "K", "--check")
	must(t, code != 0 && s.holds("K", good), "bad value accepted")
}

// Half of a key pair can't pass its check until the other half is rotated.
func TestRotateCheckDoesNotBlockKeyPairs(t *testing.T) {
	s := newSandbox(t)
	s.tw("id-1-aaaaaaaa", nil, "add", "KID")
	_, errb, code := s.tw("secret-1-aaaaaaaa", nil, "add", "K", "--with", "KID", "--check-cmd", "exit 1")
	must(t, code == 0, "add: %s", errb)
	_, errb, code = s.tw("secret-2-aaaaaaaa", nil, "rotate", "K", "--check")
	must(t, code == 0 && s.holds("K", "secret-2-aaaaaaaa"), "pair blocked: %s", errb)
}

func TestAddFromRC(t *testing.T) {
	s := newSandbox(t)
	v := randomToken("ghp_", 36)
	rc := filepath.Join(s.home, ".zshrc")
	content := "export EDITOR=vim\nexport GITHUB_TOKEN=\"" + v + "\"\nexport API_TOKEN=$(cat secret)\nexport GH2=ghp_abcdefgh;export X=1\nexport S_TOKEN=\"abcd1234efgh\"$SUFFIX\n"
	os.WriteFile(rc, []byte(content), 0o644)

	_, _, code := s.tw("", []string{"CLAUDECODE=1"}, "add", "GITHUB_TOKEN", "--from-rc", rc+":2")
	must(t, code != 0, "an agent imported a value")
	for _, ref := range []string{rc + ":1", rc + ":3", rc + ":4", rc + ":5", "/etc/passwd:1", rc, "x:y"} {
		_, _, code := s.tw("", nil, "add", "NOPE", "--from-rc", ref)
		must(t, code != 0, "imported from %s", ref)
	}
	_, errb, code := s.tw("", nil, "add", "GITHUB_TOKEN", "--from-rc", rc+":2")
	must(t, code == 0, "import: %s", errb)
	out, _, _ := s.tw("", []string{"WANT=" + sha(v)}, "run", "-t", "GITHUB_TOKEN", "--", "sh", "-c", strings.ReplaceAll(matchScript, "$K", "$GITHUB_TOKEN"))
	must(t, strings.Contains(out, "MATCH"), "wrong value imported")
	b, _ := os.ReadFile(rc)
	must(t, string(b) == content, "rc file was modified")
	out, _, _ = s.tw("", nil, "scan-rc", "--json", "--no-compare")
	must(t, strings.Contains(out, `"match":"unknown"`) && strings.Contains(out, `"stored_as":"GITHUB_TOKEN"`), "scan: %s", out)
	os.Remove(rc) // the only legitimate plaintext copy
	s.assertNoLeak(v)
}

func TestBackendJSON(t *testing.T) {
	s := newSandbox(t)
	out, errb, code := s.tw("", nil, "backend", "--json")
	must(t, code == 0 && strings.Contains(out, `"default":`) && strings.Contains(out, `"label":`), "backend: %s %s", out, errb)
}
