package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Tokens stored under the old name are copied, used, and only then removed.
func TestMigrateFromTokenward(t *testing.T) {
	s := newSandbox(t)
	oldDir := filepath.Join(s.home, ".config", "tokenward")
	legacy := []string{"OCLUSO_HOME=" + oldDir, "OCLUSO_SERVICE=tokenward"}
	a, b := randomToken("ghp_", 36), randomToken("sk-", 40)
	for n, v := range map[string]string{"GITHUB_TOKEN": a, "OTHER": b} {
		_, e, code := s.tw(v, legacy, "add", n)
		must(t, code == 0, "seed %s: %s", n, e)
	}

	_, _, code := s.tw("", []string{"CLAUDECODE=1"}, "migrate", "--from-tokenward")
	must(t, code != 0, "agents must not migrate")

	// A token that already exists here is left alone.
	mine := randomToken("sk-", 40)
	_, e, code := s.tw(mine, nil, "add", "OTHER")
	must(t, code == 0, "add: %s", e)

	out, e, code := s.tw("", nil, "migrate", "--from-tokenward")
	must(t, code == 0 && strings.Contains(out, "copied"), "migrate: %s%s", out, e)
	has := func(name, want string) bool {
		_, _, code := s.tw("", []string{"WANT=" + sha(want)}, "run", "-t", name, "--", "sh", "-c",
			`[ "$(printf %s "$`+name+`" | shasum -a 256 | cut -d' ' -f1)" = "$WANT" ]`)
		return code == 0
	}
	must(t, has("GITHUB_TOKEN", a), "copied value differs")
	must(t, has("OTHER", mine), "existing value was overwritten")
	log, _ := os.ReadFile(filepath.Join(s.home, ".config", "ocluso", "audit.log"))
	must(t, strings.Contains(string(log), "copied from tokenward"), "not audited")

	left := func() int {
		d, _ := os.ReadDir(filepath.Join(s.krDir, "tokenward"))
		return len(d)
	}
	must(t, left() == 2, "old values must stay until --remove-old")
	for i := 0; i < 2; i++ { // repeatable
		out, e, code = s.tw("", nil, "migrate", "--from-tokenward", "--remove-old")
		must(t, code == 0, "remove-old: %s%s", out, e)
		must(t, left() == 1, "want only the differing value kept, have %d", left())
	}
	must(t, has("GITHUB_TOKEN", a) && has("OTHER", mine), "values lost")
	for _, v := range []string{a, b, mine} {
		s.assertNoLeak(v)
	}
}
