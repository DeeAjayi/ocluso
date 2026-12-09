package broker

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// The entries say who asked, not who started the daemon.
func TestEntriesNameTheCaller(t *testing.T) {
	const session = "0b7f9c9e-3a55-4b7e-9a51-6f1f0d6f2f11"
	if path := os.Getenv("BROKER_TEST_CALL"); path != "" { // the caller, see below
		_, s, err := Open(path, Request{Op: "http", Token: "GH", Host: "api.github.com"})
		if err != nil {
			t.Fatal(err)
		}
		s.Close()
		Open(path, Request{Op: "http", Token: "GONE", Host: "api.github.com"})
		return
	}
	t.Setenv("CLAUDE_CODE_SESSION_ID", "the-daemons-own-session")
	allow := TokenPolicy{Hosts: []string{"api.github.com"}, AgentAllowed: true}
	path, events := startTest(t, map[string]TokenPolicy{"GH": allow, "GONE": allow}, map[string]string{"GH": "ghp_secretvalue123456"})
	c := exec.Command(os.Args[0], "-test.run=TestEntriesNameTheCaller$")
	c.Env = append(os.Environ(), "BROKER_TEST_CALL="+path, "CODEX_THREAD_ID="+session, "CLAUDE_CODE_SESSION_ID=", "CLAUDECODE=1")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for end := time.Now().Add(5 * time.Second); len(events()) < 3 && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
	}
	id := map[string]string{}
	for _, e := range events() {
		id[e.Event] = e.ID
		if e.Session != session || e.Actor == "human" || !strings.HasPrefix(e.Parent, "broker.test[") || e.Command != "http -> api.github.com" || e.Extra != (e.Event == "failed") {
			t.Errorf("%+v", e)
		}
	}
	if len(id) != 3 || id["access"] == "" || id["access"] != id["end"] || id["failed"] != "" {
		t.Errorf("%v", id)
	}
}
