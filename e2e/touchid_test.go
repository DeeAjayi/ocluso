package e2e

import (
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
)

// touchBox is a sandbox with a stand-in for the Secure Enclave. No test here
// can show a real prompt.
type touchBox struct {
	*sandbox
	mac string // what "this Mac" knows
	env []string
}

func newTouchBox(t *testing.T) *touchBox {
	s := newSandbox(t)
	b := &touchBox{sandbox: s, mac: filepath.Join(s.krDir, "mac")}
	os.MkdirAll(b.mac, 0o700)
	helper := filepath.Join(s.krDir, "helper")
	out, err := exec.Command("go", "build", "-o", helper, "../internal/testing/faketouchid").CombinedOutput()
	must(t, err == nil, "build: %s", out)
	b.env = []string{"OCLUSO_TEST_TOUCHID=" + helper, "FAKE_TOUCHID_DIR=" + b.mac,
		"OCLUSO_OP=" + fakeOpBin, "FAKE_OP_DIR=" + filepath.Join(s.krDir, "1password")}
	return b
}

func (b *touchBox) do(stdin string, args ...string) (string, int) {
	b.t.Helper()
	out, errb, code := b.tw(stdin, b.env, args...)
	return out + errb, code
}

func (b *touchBox) agent(args ...string) (string, int) {
	b.t.Helper()
	out, errb, code := b.tw("", append([]string{"CLAUDECODE=1"}, b.env...), args...)
	return out + errb, code
}

func (b *touchBox) person(does string) {
	os.WriteFile(filepath.Join(b.mac, "answer"), []byte(does), 0o600)
}

// prompts returns the prompts since the last call.
func (b *touchBox) prompts() []string {
	p := filepath.Join(b.mac, "prompts")
	raw, _ := os.ReadFile(p)
	os.Remove(p)
	return strings.FieldsFunc(string(raw), func(r rune) bool { return r == '\n' })
}

func (b *touchBox) stored(service, name string) bool {
	_, err := os.Stat(filepath.Join(b.krDir, service, hex.EncodeToString([]byte(name))))
	return err == nil
}

// gives reports whether a command started with the key gets value.
func (b *touchBox) gives(name, value string) bool {
	b.t.Helper()
	b.person("yes")
	out, _ := b.do("", "run", "-t", name, "--", "sh", "-c", `[ "$`+name+`" = "`+value+`" ] && echo MATCH`)
	b.prompts()
	return strings.Contains(out, "MATCH")
}

func TestTouchIDWholeLife(t *testing.T) {
	b := newTouchBox(t)
	v := randomToken("prod_", 36)
	b.do(v, "add", "PROD_KEY")

	// Whatever goes wrong while turning it on, the key that worked still works.
	for _, does := range []string{"cancelled", "timeout", "locked", "away", "no-enclave", "wrong"} {
		b.person(does)
		out, code := b.do("", "edit", "PROD_KEY", "--touch-id")
		must(t, code != 0, "%s: %s", does, out)
		must(t, b.stored("ocluso", "PROD_KEY") && !b.stored("ocluso-touch-id", "PROD_KEY"), "%s: the plain copy must stay: %s", does, out)
		must(t, b.gives("PROD_KEY", v), "%s: the key no longer works", does)
	}
	b.person("yes")
	out, code := b.do("", "edit", "PROD_KEY", "--touch-id")
	must(t, code == 0 && strings.Contains(out, "every time"), "edit: %d %s", code, out)
	must(t, len(b.prompts()) == 1, "one prompt proves it")
	must(t, !b.stored("ocluso", "PROD_KEY") && b.stored("ocluso-touch-id", "PROD_KEY"), "the plain copy must be gone")
	must(t, b.gives("PROD_KEY", v), "the locked key gives another value")

	// Each use asks, and says who, what and where.
	b.do("", "run", "-t", "PROD_KEY", "--", "true")
	b.do("", "run", "-t", "PROD_KEY", "--", "true")
	must(t, len(b.prompts()) == 2, "ask every time")
	out, code = b.agent("run", "-t", "PROD_KEY", "--", "sh", "-c", "true # ” for a terminal\u202e")
	p := b.prompts()
	must(t, code == 0 && len(p) == 1 && strings.HasPrefix(p[0], "use PROD_KEY for the AI agent claude-code, to run “") && strings.Contains(p[0], " in “~”.") && strings.HasSuffix(p[0], "ocluso edit PROD_KEY --no-touch-id"),
		"prompt: %d %s %q", code, out, p)
	must(t, strings.Count(p[0], "”") == 2 && !strings.Contains(p[0], "\u202e"), "the agent's text must stay inside its quotes: %q", p)

	// macOS writes the prompt's text to its log: no key may be in it.
	typed := randomToken("ghp_", 36)
	b.do("", "run", "-t", "PROD_KEY", "--", "echo", typed, "password=hunter2hunter2")
	p = b.prompts()
	must(t, len(p) == 1 && strings.Contains(p[0], "echo [REDACTED]") && !strings.Contains(p[0], typed) && !strings.Contains(p[0], "hunter2"), "a key is in the prompt")

	// Nobody there, or "no": refused at once, the command doesn't run.
	for does, why := range map[string]string{"locked": "screen is locked", "away": "nobody has used this Mac"} {
		b.person(does)
		out, code = b.do("", "run", "-t", "PROD_KEY", "--", "echo", "RAN")
		must(t, code != 0 && strings.Contains(out, why) && !strings.Contains(out, "RAN") && len(b.prompts()) == 0, "%s: %s", does, out)
	}
	b.person("yes")
	so, se, code := b.tw("", append([]string{"SSH_CONNECTION=1 2 3 4"}, b.env...), "run", "-t", "PROD_KEY", "--", "echo", "RAN")
	must(t, code != 0 && strings.Contains(se, "not over SSH") && so == "" && len(b.prompts()) == 0, "ssh: %s%s", so, se)

	// After one "no", an agent can't keep asking. You still can.
	b.person("cancelled")
	b.agent("run", "-t", "PROD_KEY", "--", "true")
	must(t, len(b.prompts()) == 1, "first prompt")
	b.person("yes")
	out, code = b.agent("run", "-t", "PROD_KEY", "--", "true")
	must(t, code != 0 && strings.Contains(out, "declined a moment ago") && len(b.prompts()) == 0, "nagging: %s", out)
	must(t, b.gives("PROD_KEY", v), "a person after a declined agent")

	// Nothing that only looks around asks.
	for _, c := range [][]string{{"list"}, {"doctor"}, {"check"}, {"seen"}, {"scan-rc"}, {"backend"}, {"where"}, {"migrate", "--to", "1password"}, {"cleanup", "--dry-run"}} {
		out, _ = b.do("", c...)
		must(t, len(b.prompts()) == 0, "%v asked: %s", c, out)
	}
	must(t, b.stored("ocluso-touch-id", "PROD_KEY"), "migrating everything must leave it")
	out, _ = b.do("", "doctor")
	must(t, strings.Contains(out, "1 behind Touch ID"), "doctor: %s", out)

	// Replacing: the question comes before the new value, "no" changes nothing.
	v2 := randomToken("prod_", 36)
	b.person("cancelled")
	out, code = b.do(v2, "rotate", "PROD_KEY")
	must(t, code != 0 && b.gives("PROD_KEY", v), "declined rotation: %s", out)
	out, code = b.do(v2, "rotate", "PROD_KEY")
	must(t, code == 0 && len(b.prompts()) == 1 && b.gives("PROD_KEY", v2), "rotate: %s", out)
	out, code = b.do(v, "rotate", "PROD_KEY")
	must(t, code != 0 && strings.Contains(out, "old value"), "the old value is recognised: %s", out)
	out, code = b.do(v2, "rotate", "PROD_KEY")
	must(t, code != 0 && strings.Contains(out, "identical"), "same value: %s", out)

	// Agents can't turn it off.
	for _, c := range [][]string{{"edit", "PROD_KEY", "--no-touch-id"}, {"migrate", "--to", "keychain", "PROD_KEY"}, {"add", "X", "--touch-id"}} {
		out, code = b.agent(c...)
		must(t, code != 0 && strings.Contains(out, "not available to AI agents"), "%v: %s", c, out)
	}
	b.person("cancelled")
	out, code = b.do("", "edit", "PROD_KEY", "--no-touch-id")
	must(t, code != 0 && b.gives("PROD_KEY", v2), "declined: %s", out)
	out, code = b.do("", "edit", "PROD_KEY", "--no-touch-id")
	must(t, code == 0 && b.stored("ocluso", "PROD_KEY") && !b.stored("ocluso-touch-id", "PROD_KEY"), "off: %s", out)
	b.prompts()
	must(t, b.gives("PROD_KEY", v2), "value after turning it off")
	b.assertNoLeak(v)
	b.assertNoLeak(v2)
}

func TestTouchIDAdd(t *testing.T) {
	b := newTouchBox(t)
	v := randomToken("prod_", 36)
	b.person("cancelled")
	out, code := b.do(v, "add", "PROD_KEY", "--touch-id")
	must(t, code != 0 && !b.stored("ocluso-touch-id", "PROD_KEY") && !b.stored("ocluso", "PROD_KEY"), "declined: %s", out)
	b.person("yes")
	b.prompts()
	out, code = b.do(v, "add", "PROD_KEY", "--touch-id")
	must(t, code == 0 && len(b.prompts()) == 1 && b.stored("ocluso-touch-id", "PROD_KEY") && !b.stored("ocluso", "PROD_KEY"), "add: %s", out)
	must(t, strings.Contains(out, "only be opened on this Mac"), "say what is lost with the Mac: %s", out)

	// The same key in a .env file becomes a reference, not an unlocked copy.
	dir := filepath.Join(b.home, "app")
	b.write(filepath.Join(dir, ".env"), "API_KEY="+v+"\n")
	o, e, code := b.run(dir, "", b.sandbox.env(b.env...), twBin, "convert", "--yes", "--no-shim")
	must(t, code == 0 && strings.Contains(text(filepath.Join(dir, ".env")), "ocluso://PROD_KEY") && len(b.prompts()) == 0, "convert: %s%s", o, e)
	entries, _ := os.ReadDir(filepath.Join(b.krDir, "ocluso"))
	must(t, len(entries) == 0, "convert stored an unlocked copy")

	// ocluso's folder is deleted: the locked copy is found again, not replaced.
	os.RemoveAll(filepath.Join(b.home, ".config", "ocluso"))
	out, code = b.do("", "add", "PROD_KEY", "--touch-id")
	must(t, code == 0 && strings.Contains(out, "is back") && b.gives("PROD_KEY", v), "adopt: %s", out)

	// A sealed copy put under another name doesn't open there.
	b.do(randomToken("test_", 30), "add", "TEST_KEY", "--touch-id")
	at := func(n string) string { return filepath.Join(b.krDir, "ocluso-touch-id", hex.EncodeToString([]byte(n))) }
	raw, _ := os.ReadFile(at("PROD_KEY"))
	os.WriteFile(at("TEST_KEY"), raw, 0o600)
	must(t, !b.gives("TEST_KEY", v), "PROD_KEY opened under TEST_KEY's prompt")
	b.assertNoLeak(v)
}

func TestTouchIDNewMac(t *testing.T) {
	b := newTouchBox(t)
	v, v2 := randomToken("prod_", 36), randomToken("prod_", 36)
	b.do(v, "add", "SPARED")
	b.do(v, "add", "ALONE", "--touch-id")
	out, code := b.do("", "edit", "SPARED", "--touch-id", "--keep-in", "1password")
	must(t, code == 0, "keep-in: %s", out)
	out, code = b.do(v2, "rotate", "SPARED") // the spare copy follows
	must(t, code == 0, "rotate: %s", out)

	files, _ := filepath.Glob(filepath.Join(b.mac, "*"))
	for _, f := range files {
		os.Remove(f) // another chip
	}
	out, code = b.do("", "run", "-t", "ALONE", "--", "true")
	must(t, code != 0 && strings.Contains(out, "another Mac"), "lost: %s", out)
	out, code = b.do(v2, "rotate", "ALONE")
	must(t, code == 0 && b.gives("ALONE", v2), "a lost key can be replaced: %s", out)
	out, code = b.do("", "edit", "SPARED", "--touch-id")
	must(t, code == 0 && strings.Contains(out, "works again") && b.gives("SPARED", v2), "from the spare: %s", out)
}

// A crash between storing the locked copy and removing the plain one.
func TestTouchIDLeftovers(t *testing.T) {
	b := newTouchBox(t)
	v := randomToken("prod_", 36)
	b.do(v, "add", "PROD_KEY")
	plain := filepath.Join(b.krDir, "ocluso", hex.EncodeToString([]byte("PROD_KEY")))
	raw, _ := os.ReadFile(plain)
	b.do("", "edit", "PROD_KEY", "--touch-id")
	os.WriteFile(plain, raw, 0o600)
	out, _ := b.do("", "doctor")
	must(t, regexp.MustCompile(`doesn't ask for Touch ID is still in the keychain`).MatchString(out), "doctor: %s", out)
	out, code := b.do("", "edit", "PROD_KEY", "--touch-id")
	must(t, code == 0 && !b.stored("ocluso", "PROD_KEY") && b.gives("PROD_KEY", v), "clean up: %s", out)

	// Cut short before the settings were saved: both copies, still plain.
	b.do(v, "add", "OTHER_KEY")
	b.person("yes")
	out, _ = b.do("", "edit", "OTHER_KEY", "--touch-id")
	sealed := filepath.Join(b.krDir, "ocluso-touch-id", hex.EncodeToString([]byte("OTHER_KEY")))
	s, err := os.ReadFile(sealed)
	must(t, err == nil, "sealed: %s", out)
	b.do("", "edit", "OTHER_KEY", "--no-touch-id")
	os.WriteFile(sealed, s, 0o600)
	b.prompts()
	out, code = b.do("", "edit", "OTHER_KEY", "--touch-id")
	must(t, code == 0 && b.gives("OTHER_KEY", v), "resume: %s", out)

	// Another value only a locked copy has is never overwritten silently.
	b.do("", "edit", "OTHER_KEY", "--no-touch-id")
	b.do(randomToken("new_", 36), "rotate", "OTHER_KEY")
	os.WriteFile(sealed, s, 0o600)
	out, code = b.do("", "edit", "OTHER_KEY", "--touch-id")
	now, _ := os.ReadFile(sealed)
	must(t, code != 0 && strings.Contains(out, "holds another value") && string(now) == string(s), "overwrote: %s", out)
}

// Taking the mark out of ocluso's settings doesn't put the next value in the open.
func TestTouchIDSettingsChanged(t *testing.T) {
	b := newTouchBox(t)
	v := randomToken("prod_", 36)
	b.do(v, "add", "PROD_KEY", "--touch-id")
	cfg := filepath.Join(b.home, ".config", "ocluso", "tokens.json")
	b.write(cfg, strings.Replace(text(cfg), `"store": "touch-id"`, `"store": ""`, 1))
	b.prompts()
	out, code := b.do("", "run", "-t", "PROD_KEY", "--", "true")
	must(t, code != 0 && len(b.prompts()) == 0, "no copy to hand out: %s", out)
	out, code = b.do(randomToken("prod_", 36), "rotate", "PROD_KEY")
	must(t, code != 0 && strings.Contains(out, "settings don't say so") && !b.stored("ocluso", "PROD_KEY"), "rotate: %s", out)
	out, code = b.do("", "edit", "PROD_KEY", "--no-touch-id", "--force")
	must(t, code != 0 && b.stored("ocluso-touch-id", "PROD_KEY"), "the only copy was deleted: %s", out)
	out, code = b.do("", "edit", "PROD_KEY", "--touch-id")
	must(t, code == 0 && b.gives("PROD_KEY", v), "lock again: %s", out)
}

// GitLab revokes the old value at once, so both questions come before that.
func TestTouchIDGitLabRotation(t *testing.T) {
	b := newTouchBox(t)
	cur, next := "glpat-"+"old-0123456789abcd", "glpat-"+"new-0123456789abcd"
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			posts.Add(1)
			b.person("cancelled") // from here on nobody approves anything
			fmt.Fprintf(w, `{"token":%q}`, next)
			return
		}
		fmt.Fprint(w, `{"name":"ci","active":true,"expires_at":"2030-01-01"}`)
	}))
	defer srv.Close()
	out, code := b.do(cur, "add", "K", "--touch-id", "--provider", "gitlab", "--api-url", srv.URL)
	must(t, code == 0, "add: %s", out)
	b.person("cancelled")
	out, code = b.do("", "rotate", "K", "--auto", "--yes")
	must(t, code != 0 && posts.Load() == 0, "declined, but GitLab was asked: %s", out)
	b.person("yes")
	b.prompts()
	out, _ = b.do("", "rotate", "K", "--auto", "--yes")
	must(t, posts.Load() == 1 && len(b.prompts()) == 2 && b.gives("K", next), "the new value was lost: %s", out)
}

// With a stand-in the approved command never has the key either.
func TestTouchIDWithStandIn(t *testing.T) {
	b := newTouchBox(t)
	v := randomToken("sk-proj-", 40)
	out, code := b.do(v, "add", "OPENAI_API_KEY", "--provider", "openai", "--touch-id", "--stand-in")
	must(t, code == 0, "add: %s", out)
	b.prompts()
	out, code = b.do("", "run", "-t", "OPENAI_API_KEY", "--", "sh", "-c", `[ -n "$OPENAI_API_KEY" ] && case "$OPENAI_API_KEY" in *`+v[20:32]+`*) ;; *) echo STANDIN ;; esac`)
	must(t, code == 0 && strings.Contains(out, "STANDIN") && len(b.prompts()) == 1, "%d %s", code, out)
}
