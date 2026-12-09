package e2e

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// mcpClient drives `ocluso mcp` like an agent would.
type mcpClient struct {
	t      *testing.T
	cmd    *exec.Cmd
	in     io.WriteCloser
	mu     sync.Mutex
	resp   map[int]json.RawMessage
	order  []int
	notifs []json.RawMessage
	raw    []string
}

func startMCP(t *testing.T, s *sandbox, extraEnv ...string) *mcpClient {
	t.Helper()
	c := &mcpClient{t: t, resp: map[int]json.RawMessage{}}
	c.cmd = exec.Command(twBin, "mcp")
	c.cmd.Dir = s.root
	c.cmd.Env = s.env(append([]string{"OCLUSO_AGENT=test-agent"}, extraEnv...)...)
	c.in, _ = c.cmd.StdinPipe()
	out, _ := c.cmd.StdoutPipe()
	c.cmd.Stderr = os.Stderr
	must(t, c.cmd.Start() == nil, "start mcp")
	go func() {
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 1<<20), 8<<20)
		for sc.Scan() {
			line := sc.Text()
			s.record(line)
			var m struct {
				ID     *int   `json:"id"`
				Method string `json:"method"`
			}
			json.Unmarshal([]byte(line), &m)
			c.mu.Lock()
			c.raw = append(c.raw, line)
			if m.Method != "" {
				c.notifs = append(c.notifs, json.RawMessage(line))
			} else if m.ID != nil {
				c.resp[*m.ID] = json.RawMessage(line)
				c.order = append(c.order, *m.ID)
			}
			c.mu.Unlock()
		}
	}()
	info := `{"name":"t","version":"1"}`
	for _, kv := range extraEnv {
		if v, ok := strings.CutPrefix(kv, "MCP_CLIENT_INFO="); ok {
			info = v
		}
	}
	c.send(`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":` + info + `}}`)
	c.wait(0, 5*time.Second)
	c.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	t.Cleanup(func() { c.in.Close(); c.cmd.Wait() })
	return c
}

func (c *mcpClient) send(line string) { io.WriteString(c.in, line+"\n") }

func (c *mcpClient) call(id int, tool string, args any, meta ...string) {
	b, _ := json.Marshal(args)
	m := ""
	if len(meta) > 0 {
		m = `,"_meta":{"progressToken":"` + meta[0] + `"}`
	}
	c.send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":%s%s}}`, id, tool, b, m))
}

func (c *mcpClient) wait(id int, d time.Duration) json.RawMessage {
	c.t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		r, ok := c.resp[id]
		c.mu.Unlock()
		if ok {
			return r
		}
		time.Sleep(20 * time.Millisecond)
	}
	c.t.Fatalf("no response for id %d within %v", id, d)
	return nil
}

func (c *mcpClient) has(id int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.resp[id]
	return ok
}

// structured returns result.structuredContent and isError.
func (c *mcpClient) structured(id int, d time.Duration) (map[string]any, bool) {
	var r struct {
		Result struct {
			IsError    bool           `json:"isError"`
			Structured map[string]any `json:"structuredContent"`
		} `json:"result"`
	}
	json.Unmarshal(c.wait(id, d), &r)
	return r.Result.Structured, r.Result.IsError
}

func TestMCPConcurrencyCancellationProgress(t *testing.T) {
	s := newSandbox(t)
	s.tw(randomToken("ghp_", 36), nil, "add", "GITHUB_TOKEN")
	c := startMCP(t, s)

	// A slow call must not block a fast one.
	c.call(10, "run_command", map[string]any{"command": "sleep 3; echo slow", "tokens": []string{"GITHUB_TOKEN"}})
	c.call(11, "run_command", map[string]any{"command": "echo fast"})
	out, _ := c.structured(11, 2*time.Second)
	must(t, strings.Contains(fmt.Sprint(out["output"]), "fast") && !c.has(10), "fast call blocked behind slow one")
	out, _ = c.structured(10, 6*time.Second)
	must(t, out["exit_code"] == float64(0) && fmt.Sprint(out["tokens_injected"]) == "[GITHUB_TOKEN]", "slow: %v", out)

	// Cancellation kills the process group and suppresses the response.
	running := func() bool {
		ps, _ := exec.Command("pgrep", "-f", "sleep 31.7").Output()
		return strings.TrimSpace(string(ps)) != ""
	}
	waitUntil := func(cond func() bool, d time.Duration) bool {
		for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if cond() {
				return true
			}
		}
		return false
	}
	c.call(12, "run_command", map[string]any{"command": "sleep 31.7"})
	must(t, waitUntil(running, 5*time.Second), "command never started")
	c.send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":12,"reason":"user pressed Esc"}}`)
	must(t, waitUntil(func() bool { return !running() }, 3*time.Second), "cancelled command still running")
	time.Sleep(300 * time.Millisecond)
	must(t, !c.has(12), "a cancelled request must not get a response")

	// Progress notifications when the client asks for them.
	c.call(13, "run_command", map[string]any{"command": "sleep 5.5; echo done"}, "tok-13")
	c.wait(13, 10*time.Second)
	c.mu.Lock()
	got := false
	for _, n := range c.notifs {
		got = got || (strings.Contains(string(n), "notifications/progress") && strings.Contains(string(n), "tok-13"))
	}
	c.mu.Unlock()
	must(t, got, "no progress notification")
}

func TestMCPProtocolRobustness(t *testing.T) {
	s := newSandbox(t)
	c := startMCP(t, s)
	c.send(`{not json`)
	c.send(`[{"jsonrpc":"2.0","id":1,"method":"ping"}]`)
	c.send(`{"jsonrpc":"2.0","id":20,"method":"nope"}`)
	c.send(`{"jsonrpc":"2.0","id":21,"method":"tools/call","params":{"name":"read_secret","arguments":{}}}`)
	c.send(`{"jsonrpc":"2.0","id":22,"method":"tools/call","params":{}}`)
	c.send(`{"jsonrpc":"2.0","id":23,"method":"ping"}`)
	c.send(`{"jsonrpc":"2.0","id":24,"method":"resources/list"}`)
	c.send(`{"jsonrpc":"2.0","id":25,"method":"tools/call","params":{"name":"run_command","arguments":{"command":"pwd","cwd":"/definitely/missing"}}}`)
	c.send(`{"jsonrpc":"2.0","id":26,"method":"tools/call","params":{"name":"run_command"}}`)
	must(t, strings.Contains(string(c.wait(20, 3*time.Second)), "-32601"), "unknown method")
	must(t, strings.Contains(string(c.wait(21, 3*time.Second)), "-32602"), "unknown tool")
	must(t, strings.Contains(string(c.wait(22, 3*time.Second)), "-32602"), "missing name")
	must(t, strings.Contains(string(c.wait(23, 3*time.Second)), `"result":{}`), "ping")
	must(t, strings.Contains(string(c.wait(24, 3*time.Second)), `"resources":[]`), "resources/list")
	_, isErr := c.structured(25, 3*time.Second)
	must(t, isErr, "bad cwd must be a tool error")
	_, isErr = c.structured(26, 3*time.Second)
	must(t, isErr, "missing command must be a tool error")
	c.mu.Lock()
	all := strings.Join(c.raw, "\n")
	c.mu.Unlock()
	must(t, strings.Contains(all, "-32700") && strings.Contains(all, "-32600"), "parse/batch errors: %s", all)

	// Older protocol versions are negotiated; tools are annotated.
	c.send(`{"jsonrpc":"2.0","id":27,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`)
	must(t, strings.Contains(string(c.wait(27, 3*time.Second)), `"protocolVersion":"2024-11-05"`), "version negotiation")
	c.send(`{"jsonrpc":"2.0","id":28,"method":"tools/list"}`)
	tl := string(c.wait(28, 3*time.Second))
	for _, want := range []string{`"readOnlyHint":true`, `"destructiveHint":true`, `"outputSchema"`, "request_token", "request_rotation", "set_reminder", "project_init"} {
		must(t, strings.Contains(tl, want), "tools/list missing %s", want)
	}
	must(t, !strings.Contains(tl, `"name":"get_`) && !strings.Contains(tl, "reveal_"), "no tool may return values")
}

const fakeDialog = `#!/bin/sh
printf 'TITLE=%s\nMSG=%s\n---\n' "$1" "$2" >> "$DIALOG_LOG"
case "$DIALOG_MODE" in cancel) exit 1;; timeout) exit 2;; esac
printf '%s' "$DIALOG_VALUE"
`

func TestMCPRequestTokenAndRotation(t *testing.T) {
	s := newSandbox(t)
	dlg := filepath.Join(s.fakebin, "fake-dialog")
	os.WriteFile(dlg, []byte(fakeDialog), 0o755)
	logf := filepath.Join(s.root, "dialog.log")
	v1, v2 := randomToken("ghp_", 36), randomToken("ghp_", 36)
	env := []string{"OCLUSO_DIALOG=" + dlg, "DIALOG_LOG=" + logf, "DIALOG_VALUE=" + v1}
	c := startMCP(t, s, env...)

	// The agent asks; the "user" types the value into the dialog.
	c.call(30, "request_token", map[string]any{"name": "GITHUB_TOKEN", "commands": []string{"tofu"},
		"reason": "tofu plan needs a GitHub token\u202e\x07 to read repos"})
	res, isErr := c.structured(30, 10*time.Second)
	must(t, !isErr && res["status"] == "stored" && res["provider"] == "github", "request_token: %v", res)
	log, _ := os.ReadFile(logf)
	must(t, strings.Contains(string(log), "An AI agent (test-agent) is asking you to add a token") &&
		strings.Contains(string(log), "tofu plan needs a GitHub token") && !strings.Contains(string(log), "\u202e") &&
		!strings.Contains(string(log), "\x07"), "dialog text: %s", log)
	out, _, _ := s.tw("", []string{"WANT=" + sha(v1)}, "run", "-t", "GITHUB_TOKEN", "--", "sh", "-c",
		`[ "$( (printf %s "$GITHUB_TOKEN" | sha256sum 2>/dev/null || printf %s "$GITHUB_TOKEN" | shasum -a 256) | cut -d' ' -f1)" = "$WANT" ] && echo MATCH`)
	must(t, strings.Contains(out, "MATCH"), "stored value not usable")

	// Asking again for an existing token is refused (use rotation).
	c.call(31, "request_token", map[string]any{"name": "GITHUB_TOKEN", "reason": "again"})
	res, _ = c.structured(31, 5*time.Second)
	must(t, res["status"] == "exists", "exists: %v", res)

	// Rotation: new MCP server with a different dialog answer.
	c2 := startMCP(t, s, "OCLUSO_DIALOG="+dlg, "DIALOG_LOG="+logf, "DIALOG_VALUE="+v2)
	c2.call(32, "request_rotation", map[string]any{"name": "GITHUB_TOKEN", "reason": "gh returned 401"})
	res, isErr = c2.structured(32, 10*time.Second)
	must(t, !isErr && res["status"] == "rotated", "rotation: %v", res)
	lj, _, _ := s.tw("", nil, "list", "--json")
	must(t, strings.Contains(lj, `"rotated_at"`), "rotation not recorded")

	// A declined dialog: reported, and not re-shown straight away.
	c3 := startMCP(t, s, "OCLUSO_DIALOG="+dlg, "DIALOG_LOG="+logf, "DIALOG_MODE=cancel")
	c3.call(33, "request_token", map[string]any{"name": "OPENAI_API_KEY", "reason": "evals"})
	res, isErr = c3.structured(33, 5*time.Second)
	must(t, isErr && res["status"] == "cancelled", "cancel: %v", res)
	before, _ := os.ReadFile(logf)
	c3.call(34, "request_token", map[string]any{"name": "OPENAI_API_KEY", "reason": "evals please"})
	res, _ = c3.structured(34, 5*time.Second)
	after, _ := os.ReadFile(logf)
	must(t, res["status"] == "declined_recently" && len(after) == len(before), "nagging: %v", res)

	// Audit trail: requested by the agent, completed via the dialog.
	out, _, _ = s.tw("", nil, "log", "GITHUB_TOKEN")
	must(t, strings.Contains(out, "request/mcp") && strings.Contains(out, "add/dialog") && strings.Contains(out, "rotate/dialog"), "audit: %s", out)

	// The values never went back to the agent.
	c.mu.Lock()
	all := strings.Join(c.raw, "\n")
	c.mu.Unlock()
	c2.mu.Lock()
	all += strings.Join(c2.raw, "\n")
	c2.mu.Unlock()
	must(t, !strings.Contains(all, v1) && !strings.Contains(all, v2), "value in MCP responses")
	os.Remove(logf) // the fake dialog log holds no values but keep the sandbox clean
	s.assertNoLeak(v1)
	s.assertNoLeak(v2)
}

func TestMCPRemindersProjectAndChecks(t *testing.T) {
	s := newSandbox(t)
	s.tw(randomToken("tok_", 30), nil, "add", "VENDOR", "--check-cmd", `[ -n "$VENDOR" ]`)
	c := startMCP(t, s)
	step := func(id int, tool string, args map[string]any, wantStatus string) {
		t.Helper()
		c.call(id, tool, args)
		res, _ := c.structured(id, 10*time.Second)
		must(t, res["status"] == wantStatus, "%s %v: got %v", tool, args, res)
	}
	step(40, "set_reminder", map[string]any{"name": "VENDOR", "expires": "2027-06-01", "rotate_every_days": 90}, "ok")
	step(41, "set_reminder", map[string]any{"name": "VENDOR", "expires": "2028-01-01"}, "rejected")  // later = weaker
	step(42, "set_reminder", map[string]any{"name": "VENDOR", "expires": "2027-03-01"}, "ok")        // earlier = stricter
	step(43, "set_reminder", map[string]any{"name": "VENDOR", "rotate_every_days": 120}, "rejected") // longer = weaker
	step(44, "set_reminder", map[string]any{"name": "VENDOR", "rotate_every_days": 30}, "ok")
	step(45, "set_reminder", map[string]any{"name": "VENDOR", "warn_days": 3}, "rejected") // narrower window = weaker
	step(46, "set_reminder", map[string]any{"name": "VENDOR", "warn_days": 30}, "ok")
	out, _, _ := s.tw("", nil, "list", "--all")
	must(t, strings.Contains(out, "2027-03-01") && strings.Contains(out, "/30d"), "reminders not applied: %s", out)

	repo := filepath.Join(s.root, "svc")
	os.MkdirAll(repo, 0o755)
	step(47, "project_init", map[string]any{"dir": repo, "tokens": []string{"VENDOR"}}, "ok")
	step(48, "project_init", map[string]any{"dir": repo, "tokens": []string{"GITHUB_TOKEN"}}, "ok")
	step(49, "project_init", map[string]any{"dir": repo, "tokens": []string{"ghp_notaname value"}}, "error")
	b, _ := os.ReadFile(filepath.Join(repo, ".ocluso.toml"))
	must(t, strings.Contains(string(b), `tokens = ["VENDOR", "GITHUB_TOKEN"]`), "project file: %s", b)

	c.call(50, "check_tokens", map[string]any{"names": []string{"VENDOR"}})
	res, _ := c.structured(50, 15*time.Second)
	must(t, strings.Contains(fmt.Sprint(res["results"]), "valid"), "check_tokens: %v", res)
	c.call(51, "list_tokens", map[string]any{})
	res, _ = c.structured(51, 5*time.Second)
	must(t, res["worst"] != nil && len(res["tokens"].([]any)) == 1, "list_tokens structured: %v", res)
}
