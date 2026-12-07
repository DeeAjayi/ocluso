package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The app must not say an app gets its keys while its file waits for approval.
func TestConvertJSONSaysWhatIsLeft(t *testing.T) {
	s := newSandbox(t)
	key := randomToken("p", 30)
	s.tw(randomToken("q", 30), nil, "add", "OTHER_KEY")
	dir := filepath.Join(s.home, "proj")
	os.MkdirAll(dir, 0o755)
	env := filepath.Join(dir, ".env")

	os.WriteFile(env, []byte("PAY_API_KEY="+key+"\n"), 0o600)
	out, errb, code := s.run("/", "", s.env(), twBin, "convert", env, "--yes", "--json") // where the app runs it
	must(t, code == 0 && strings.Contains(out, `"trust":"trusted"`) && strings.Contains(out, `cd ~/proj \u0026\u0026 ocluso run -- COMMAND`), "converted: %s %s", out, errb)

	// Somebody else's reference is still in it.
	os.WriteFile(env, []byte("OTHER_KEY=ocluso://OTHER_KEY\nPAY_API_KEY="+key+"\n"), 0o600)
	out, errb, code = s.run("/", "", s.env(), twBin, "convert", env, "--yes", "--json")
	must(t, code == 0 && !strings.Contains(out, `"trust":"trusted"`) && strings.Contains(out, "approve the references: ocluso trust ~/proj/.env"), "unapproved: %s %s", out, errb)
	must(t, !strings.Contains(out, "ocluso run"), "says it can start: %s", out)
	s.assertNoLeak(key)
}

func TestKeyAsNameIsRefused(t *testing.T) {
	s := newSandbox(t)
	key := randomToken("ghp_", 35) + "1"
	for _, args := range [][]string{{"add", key}, {"add", "OK", "--env", key}, {"add", "OK", "--command-env", "gh=" + key}, {"add", key, "--from", "op://a/b/c"}} {
		out, errb, code := s.tw("value-"+randomToken("", 20), nil, args...)
		must(t, code != 0 && strings.Contains(errb, "looks like a key") && !strings.Contains(out+errb, key), "%v: %s", args[0], strings.ReplaceAll(errb, key, "<key>"))
	}
	s.tw(randomToken("v", 20), nil, "add", "OK")
	_, errb, code := s.tw("", nil, "map", "OK", key)
	must(t, code != 0 && !strings.Contains(errb, key), "map")
	s.assertNoLeak(key)
}
