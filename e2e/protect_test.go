package e2e

import (
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

// typed runs ocluso in a terminal, where a person types the key.
func (b *touchBox) typed(value string, args ...string) (string, int) {
	b.t.Helper()
	cmd := exec.Command(twBin, args...)
	cmd.Dir, cmd.Env = b.home, b.sandbox.env(b.env...)
	tty, err := pty.Start(cmd)
	must(b.t, err == nil, "pty: %v", err)
	defer tty.Close()
	var out strings.Builder
	sent := false
	buf := make([]byte, 4096)
	stop := time.AfterFunc(20*time.Second, func() { cmd.Process.Kill() })
	defer stop.Stop()
	for {
		n, err := tty.Read(buf)
		out.Write(buf[:n])
		if !sent && strings.Contains(out.String(), "input hidden") {
			time.Sleep(50 * time.Millisecond) // echo goes off after the question
			io.WriteString(tty, value+"\n")
			sent = true
		}
		if err != nil {
			break
		}
	}
	cmd.Wait()
	return b.record(out.String()), cmd.ProcessState.ExitCode()
}

func TestSensitiveKeysAreProtected(t *testing.T) {
	b := newTouchBox(t)
	b.person("yes")
	live := randomToken("sk_live_", 40)
	out, code := b.typed(live, "add", "STRIPE_KEY")
	must(t, code == 0 && b.stored("ocluso-touch-id", "STRIPE_KEY") && !b.stored("ocluso", "STRIPE_KEY") && strings.Contains(out, "a live Stripe key"), "live key: %d %s", code, out)
	must(t, b.gives("STRIPE_KEY", live), "it must work")

	// Saying no to the prompt never loses the key that was typed.
	b.person("cancelled")
	prod := randomToken("zz", 40)
	out, code = b.typed(prod, "add", "DB_PROD")
	must(t, code == 0 && b.stored("ocluso", "DB_PROD") && strings.Contains(out, "off-limits to AI agents") && strings.Contains(out, "Touch ID was not set up"), "declined: %d %s", code, out)
	_, code = b.agent("run", "-t", "DB_PROD", "--", "true")
	must(t, code != 0, "agents must not get it")
	b.person("yes")

	// An ordinary key, or a choice of your own, changes nothing.
	b.prompts()
	out, _ = b.typed(randomToken("sk_test_", 40), "add", "STRIPE_TEST")
	must(t, b.stored("ocluso", "STRIPE_TEST") && !strings.Contains(out, "sensitive"), "ordinary: %s", out)
	out, code = b.typed(randomToken("zz", 40), "add", "API_PROD", "--no-touch-id")
	must(t, code == 0 && b.stored("ocluso", "API_PROD") && len(b.prompts()) == 0 && !strings.Contains(out, "off-limits"), "opt out: %s", out)

	// Without a Touch ID helper an AI key gets a stand-in.
	s := &touchBox{sandbox: newSandbox(t), env: []string{"OCLUSO_TEST_TOUCHID=/nonexistent"}}
	out, code = s.typed(randomToken("sk-proj-", 60), "add", "OPENAI_PROD", "--env", "OPENAI_API_KEY")
	list, _, _ := s.tw("", nil, "list", "--json")
	must(t, code == 0 && strings.Contains(out, "stand-in") && strings.Contains(list, `"stand_in": true`), "stand-in: %s %s", out, list)

	// From a pipe (the app, scripts) nothing asks; there is only a hint.
	out, _ = b.do(randomToken("zz", 40), "add", "MAIL_PROD")
	must(t, b.stored("ocluso", "MAIL_PROD") && len(b.prompts()) == 0 && strings.Contains(out, "ocluso protect MAIL_PROD"), "pipe: %s", out)
	out, code = b.do("", "protect")
	must(t, code != 0 && strings.Contains(out, "API_PROD") && strings.Contains(out, "MAIL_PROD") && !strings.Contains(out, "STRIPE_TEST") && b.stored("ocluso", "MAIL_PROD"), "must ask: %s", out)
	_, code = b.agent("protect", "--yes")
	must(t, code != 0 && b.stored("ocluso", "MAIL_PROD"), "not for agents")
	out, code = b.do("", "protect", "--yes")
	must(t, code == 0 && b.stored("ocluso-touch-id", "MAIL_PROD") && b.stored("ocluso-touch-id", "API_PROD"), "protect: %s", out)
	out, _ = b.do("", "protect", "STRIPE_TEST", "STRIPE_KEY", "--yes")
	must(t, b.stored("ocluso-touch-id", "STRIPE_TEST") && strings.Contains(out, "STRIPE_KEY is protected already"), "by name: %s", out)
	b.assertNoLeak(live)
	b.assertNoLeak(prod)
}
