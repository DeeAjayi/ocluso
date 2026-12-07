package e2e

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeApp is the Ocluso app's side: it listens for requests, as the app does
// for as long as it runs.
type fakeApp struct {
	t     *testing.T
	cmd   *exec.Cmd
	in    io.WriteCloser
	lines chan string
}

func startApp(t *testing.T, s *sandbox) *fakeApp {
	t.Helper()
	a := &fakeApp{t: t, cmd: exec.Command(twBin, "_asks", "--listen"), lines: make(chan string, 64)}
	a.cmd.Dir, a.cmd.Env = s.home, s.env()
	a.in, _ = a.cmd.StdinPipe()
	out, _ := a.cmd.StdoutPipe()
	must(t, a.cmd.Start() == nil, "start the listener")
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			a.lines <- s.record(sc.Text())
		}
	}()
	t.Cleanup(a.quit)
	must(t, len(a.next()) == 0, "it starts with no requests")
	return a
}

func (a *fakeApp) quit() { a.in.Close(); a.cmd.Wait() }

// next is the list of requests after its next change.
func (a *fakeApp) next() []map[string]any {
	a.t.Helper()
	select {
	case l := <-a.lines:
		var r struct{ Asks []map[string]any }
		must(a.t, json.Unmarshal([]byte(l), &r) == nil, "a line the app can't read: %s", l)
		return r.Asks
	case <-time.After(10 * time.Second):
		a.t.Fatal("the list of requests did not change")
		return nil
	}
}

func TestAgentAsksInTheApp(t *testing.T) {
	s := newSandbox(t)
	app := startApp(t, s)
	v1, v2 := randomToken("sk_live_", 30), randomToken("sk_live_", 30)
	// With the app open, no dialog may be shown.
	c := startMCP(t, s, "OCLUSO_DIALOG=/usr/bin/false")

	c.call(1, "request_token", map[string]any{"name": "STRIPE_KEY", "commands": []string{"stripe"}, "command": "stripe charges list",
		"reason": "to list\x1b[2J charges‮"})
	asks := app.next()
	must(t, len(asks) == 1, "one request: %v", asks)
	q := asks[0]
	id, _ := q["id"].(string)
	must(t, q["kind"] == "add" && q["name"] == "STRIPE_KEY" && q["agent"] == "test-agent" && q["reason"] == "to list[2J charges" && q["for"] == "stripe charges list" && q["where"] != "", "what the app shows: %v", q)

	// An agent can't answer for the user, and the answer needs a real key.
	_, errb, code := s.tw(v1, []string{"CLAUDECODE=1"}, "_ask", "store", id)
	must(t, code != 0 && strings.Contains(errb, "not available to AI agents"), "an agent answered: %s", errb)
	_, errb, code = s.tw("", []string{"CLAUDECODE=1"}, "_asks")
	must(t, code != 0, "an agent listed the requests: %s", errb)
	_, errb, code = s.tw("\n", nil, "_ask", "store", id)
	must(t, code != 0 && strings.Contains(errb, "empty"), "empty: %s", errb)
	_, errb, code = s.tw(v1, nil, "_ask", "store", "../../etc/passwd")
	must(t, code != 0, "an odd id: %s", errb)
	must(t, !c.has(1), "the agent must still be waiting")

	_, errb, code = s.tw(v1+"\n", nil, "_ask", "store", id)
	must(t, code == 0, "store: %s", errb)
	res, isErr := c.structured(1, 10*time.Second)
	must(t, !isErr && res["status"] == "stored" && res["name"] == "STRIPE_KEY", "the agent's answer: %v", res)
	must(t, len(app.next()) == 0, "the request is gone from the app")
	out, _, code := s.tw("", nil, "run", "-t", "STRIPE_KEY", "--", "sh", "-c", `[ ${#STRIPE_KEY} = 38 ] && echo usable`)
	must(t, code == 0 && strings.Contains(out, "usable"), "the stored key: %s", out)
	out, _, _ = s.tw("", nil, "list", "--json")
	must(t, strings.Contains(out, `"stripe"`), "what the agent asked for is what was stored: %s", out)
	_, errb, code = s.tw(v2, nil, "_ask", "store", id)
	must(t, code != 0 && strings.Contains(errb, "is gone"), "answered twice: %s", errb)

	// Declined: the agent is told, and can't ask again straight away.
	c.call(2, "request_rotation", map[string]any{"name": "STRIPE_KEY", "reason": "401"})
	asks = app.next()
	must(t, len(asks) == 1 && asks[0]["kind"] == "rotate", "rotation: %v", asks)
	_, errb, code = s.tw("", nil, "_ask", "decline", asks[0]["id"].(string))
	must(t, code == 0, "decline: %s", errb)
	res, isErr = c.structured(2, 10*time.Second)
	must(t, isErr && res["status"] == "cancelled", "declined: %v", res)
	app.next()
	c.call(3, "request_rotation", map[string]any{"name": "STRIPE_KEY", "reason": "401 again"})
	res, _ = c.structured(3, 5*time.Second)
	must(t, res["status"] == "declined_recently", "nagging: %v", res)

	// A new value through the app, for another agent session.
	c2 := startMCP(t, s, "OCLUSO_DIALOG=/usr/bin/false")
	c2.call(4, "request_rotation", map[string]any{"name": "STRIPE_KEY", "reason": "401"})
	asks = app.next()
	_, errb, code = s.tw(v1, nil, "_ask", "store", asks[0]["id"].(string))
	must(t, code != 0 && strings.Contains(errb, "identical"), "the same value again: %s", errb)
	_, errb, code = s.tw(v2, nil, "_ask", "store", asks[0]["id"].(string))
	must(t, code == 0, "rotate: %s", errb)
	res, isErr = c2.structured(4, 10*time.Second)
	must(t, !isErr && res["status"] == "rotated", "rotated: %v", res)
	out, _, _ = s.tw("", nil, "log", "STRIPE_KEY")
	must(t, strings.Contains(out, "request/mcp") && strings.Contains(out, "add/app") && strings.Contains(out, "rotate/app"), "log: %s", out)
	app.next()

	// A request nobody waits for any more is not shown.
	dead := exec.Command("/usr/bin/true")
	dead.Run()
	stale, _ := json.Marshal(map[string]any{"id": "00000000000000aa", "kind": "add", "name": "GHOST", "agent": "x", "at": time.Now().UTC(), "pid": dead.Process.Pid})
	os.WriteFile(filepath.Join(s.home, ".config", "ocluso", "asks", "00000000000000aa.json"), stale, 0o600)
	out, _, _ = s.tw("", nil, "_asks")
	must(t, !strings.Contains(out, "GHOST"), "a stale request: %s", out)

	// The app is closed while an agent waits: it is told to ask another way.
	c2.call(5, "request_token", map[string]any{"name": "OTHER_KEY", "reason": "x"})
	app.next()
	app.quit()
	res, isErr = c2.structured(5, 10*time.Second)
	must(t, isErr && res["status"] == "unavailable" && strings.Contains(res["message"].(string), "ocluso add OTHER_KEY"), "app closed: %v", res)

	c.mu.Lock()
	all := strings.Join(c.raw, "\n")
	c.mu.Unlock()
	must(t, !strings.Contains(all, v1) && !strings.Contains(all, v2), "a value reached the agent")
	s.assertNoLeak(v1)
	s.assertNoLeak(v2)
}

// An agent's own id for its session is kept with what it did, so that two
// sessions can be told apart. Yours is never recorded, and odd values are dropped.
func TestActivityNamesTheSession(t *testing.T) {
	s := newSandbox(t)
	_, errb, code := s.tw(randomToken("zz_", 30), nil, "add", "SHOP_KEY")
	must(t, code == 0, "add: %s", errb)
	id := "4cf974f7-4cb3-4fb4-9067-b96f06f8f83d"
	s.tw("", []string{"CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID=" + id}, "run", "-t", "SHOP_KEY", "--", "true")
	s.tw("", []string{"CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID=../../etc/passwd\x1b[2J"}, "run", "-t", "SHOP_KEY", "--", "true")
	s.tw("", []string{"CLAUDE_CODE_SESSION_ID=" + id}, "run", "-t", "SHOP_KEY", "--", "true")
	out, _, _ := s.tw("", nil, "log", "--json")
	var l struct {
		Entries []struct{ Actor, Event, Session string }
	}
	must(t, json.Unmarshal([]byte(out), &l) == nil, "log: %s", out)
	with, without := 0, 0
	for _, e := range l.Entries {
		if e.Event != "access" {
			continue
		}
		must(t, e.Session == "" || e.Session == id && e.Actor != "human", "session of %s: %q", e.Actor, e.Session)
		if e.Session == id {
			with++
		} else {
			without++
		}
	}
	must(t, with == 1 && without == 2, "sessions: %d with, %d without: %s", with, without, out)
}
