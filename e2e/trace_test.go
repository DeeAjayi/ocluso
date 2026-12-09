package e2e

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const traceSession = "0b7f9c9e-3a55-4b7e-9a51-6f1f0d6f2f11"

func printOf(v string) string {
	h := sha256.Sum256([]byte(v))
	return "sha256:" + base64.StdEncoding.EncodeToString(h[:])
}

// traced switches level trace on and returns a way to find the received lines
// that have all of the given texts.
func traced(t *testing.T, s *sandbox) (api []string, find func(texts ...string) []map[string]any, all func() string) {
	token := randomToken("wr-", 30)
	api, lines, _ := logReceiver(t, s, token)
	out, errb, code := s.tw(token, api, "log", "--to", "https://logs.corp.example/in", "--level", "trace", "--stdin", "--yes")
	must(t, code == 0 && strings.Contains(out, "your user name, this computer's name") && strings.Contains(out, "fingerprint of each key"), "what trace sends must be said: %s %s", out, errb)
	all = func() string {
		for range 100 { // another sender may be at work
			out, errb, code := s.tw("", api, "log", "--to", "--send", "--json")
			must(t, code == 0, "send: %s", errb)
			if strings.Contains(out, `"backlog":0,`) {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		b, _ := json.Marshal(lines(0))
		return string(b)
	}
	return api, func(texts ...string) (out []map[string]any) {
		all()
	next:
		for _, m := range lines(0) {
			b, _ := json.Marshal(m)
			for _, x := range texts {
				if !strings.Contains(string(b), x) {
					continue next
				}
			}
			out = append(out, m)
		}
		return out
	}, all
}

func TestTraceLevel(t *testing.T) {
	s, _, gh := ghSandbox(t)
	api, find, all := traced(t, s)
	env := append(append([]string{}, api...), "CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID="+traceSession)
	v, shop := randomToken("ghp_", 36), randomToken("npm_", 36)
	s.tw(v, api, "add", "GITHUB_TOKEN")
	s.tw(shop, api, "add", "NPM_TOKEN")
	s.tw("hunter2-hunter2", api, "add", "DB_PASSWORD")
	s.tw(randomToken("zz_", 30), api, "add", "PROD", "--no-agents")

	one := func(texts ...string) map[string]any {
		t.Helper()
		got := find(texts...)
		must(t, len(got) == 1, "%v: %d lines: %v\n%s", texts, len(got), got, all())
		m := got[0]
		must(t, m["user"] != nil && m["host"] != nil, "who and where: %v", m)
		return m
	}
	// run: start and end are linked, and the key is recognisable.
	_, errb, code := s.tw("", env, "run", "-t", "GITHUB_TOKEN", "-t", "DB_PASSWORD", "--", "true", "typed")
	must(t, code == 0, "run: %s", errb)
	use, end := one(`"access"`, `"run"`), one(`"end"`, `"run"`)
	must(t, use["id"] != nil && use["id"] == end["id"] && use["session"] == traceSession && use["program"] == "true" && end["result"] == "exit 0", "run: %v %v", use, end)
	ks, _ := json.Marshal(use["keys"])
	must(t, string(ks) == `[{"name":"GITHUB_TOKEN","print":"`+printOf(v)+`","provider":"github"}]`, "a password gets no print: %s", ks)

	// MCP.
	c := startMCP(t, s, append(api, "CODEX_THREAD_ID="+traceSession, `MCP_CLIENT_INFO={"name":"Zed","version":"1.2"}`)...)
	c.call(2, "run_command", map[string]any{"command": "env typed-secretly", "tokens": []string{"GITHUB_TOKEN"}})
	c.wait(2, 20*time.Second)
	c.call(3, "run_command", map[string]any{"command": "true", "tokens": []string{"PROD"}})
	c.wait(3, 20*time.Second)
	m := one(`"access"`, `"via":"mcp"`)
	must(t, m["client"] == "Zed" && m["program"] == "env" && m["session"] == traceSession && len(find(`"end"`, `"via":"mcp"`, m["id"].(string))) == 1, "mcp: %v", m)
	must(t, one(`"denied"`, "PROD")["reason"] == "off-limits", "refused: %s", all())

	// send: where the key went.
	_, errb, code = s.tw("", append(gh, api...), "send", "NPM_TOKEN", "github:acme/shop", "--yes")
	must(t, code == 0, "send: %s", errb)
	m = one(`"event":"send"`)
	ks, _ = json.Marshal(m["keys"])
	must(t, m["to"] == "github:acme/shop" && m["result"] == "sent" && strings.Contains(string(ks), printOf(shop)), "send: %v", m)

	// git-login, for git only.
	os.WriteFile(filepath.Join(s.fakebin, "gh"), []byte(fakeGH), 0o755)
	os.MkdirAll(filepath.Join(s.home, ".config", "gh"), 0o755)
	os.WriteFile(filepath.Join(s.home, ".config", "gh", "hosts.yml"), []byte("github.com:\n    users:\n        me:\n    user: me\n"), 0o600)
	login := randomToken("gho_", 36)
	os.WriteFile(filepath.Join(s.home, "gh-keychain"), []byte(login+"\n"), 0o600)
	out, errb, code := s.tw("", append(append(s.withShims(), api...), "GH_TOKEN="), "logins", "move", "gh", "--yes")
	must(t, code == 0, "move: %s%s", out, errb)
	bin := filepath.Join(s.root, "git-core")
	os.MkdirAll(bin, 0o755)
	remote := filepath.Join(bin, "git-remote-https")
	b, err := exec.Command("go", "build", "-o", remote, "../internal/testing/fakekube").CombinedOutput()
	must(t, err == nil, "build: %s", b)
	g := exec.Command(remote, "/bin/sh", "-c", "printf 'protocol=https\\nhost=github.com\\n\\n' > ask; '"+twBin+"' git-login get < ask")
	g.Dir, g.Env = s.home, s.env(append(append(s.withShims(), env...), "OCLUSO_TEST_KUBE_CLIENTS="+bin)...)
	o, _ := g.Output()
	must(t, strings.Contains(string(o), login), "git-login gave nothing")
	m = one(`"via":"git"`)
	ks, _ = json.Marshal(m["keys"])
	must(t, m["to"] == "github.com" && m["program"] == "git" && m["session"] == traceSession && strings.Contains(string(ks), printOf(login)), "git: %v", m)
	s.run(s.home, "protocol=https\nhost=github.com\n\n", s.env(env...), twBin, "git-login", "get")
	must(t, len(find(`"denied"`, `"via":"git"`, `"asking-program"`)) == 1, "git-login asked directly: %s", all())

	// A use that fails leaves a line too.
	files, _ := filepath.Glob(filepath.Join(s.krDir, "*", hex.EncodeToString([]byte("NPM_TOKEN"))))
	must(t, len(files) == 1 && os.Remove(files[0]) == nil, "keyring: %v", files)
	s.tw("", env, "run", "-t", "NPM_TOKEN", "--", "true")
	must(t, len(find(`"failed"`, "NPM_TOKEN", `"not-readable"`)) == 1, "failed: %s", all())
	got := all()
	for _, x := range []string{v, shop, login, "hunter2", "typed"} {
		must(t, !strings.Contains(got, x), "sent too much")
	}

	// The level is shown everywhere.
	for _, c := range [][]string{{"log", "--to"}, {"doctor"}} {
		out, _, _ := s.tw("", api, c...)
		must(t, strings.Contains(out, "level trace") && strings.Contains(out, "computer name"), "%v: %s", c, out)
	}

	// The same trail on this computer.
	out, _, _ = s.tw("", api, "log", "--session", traceSession[:8], "--json")
	must(t, strings.Contains(out, `"via": "run"`) && strings.Contains(out, `"via": "git"`) && !strings.Contains(out, `"via": "send"`), "session: %s", out)
	out, _, code = s.tw("", api, "log", "--id", use["id"].(string))
	must(t, code == 0 && strings.Contains(out, "key given") && strings.Contains(out, "exit 0") && strings.Contains(out, printOf(v)), "one use: %s", out)

	// A leaked key: never as an argument, not for agents.
	out, errb, code = s.tw(v, api, "log", "--leaked", "--stdin")
	must(t, code == 0 && strings.Contains(out, `hashed_token:"`+strings.TrimPrefix(printOf(v), "sha256:")+`"`) && strings.Contains(out, "Here it is GITHUB_TOKEN") && strings.Contains(out, "access/run"), "leaked: %s%s", out, errb)
	out, _, code = s.tw("hunter2-hunter2", api, "log", "--leaked", "--stdin")
	must(t, code == 0 && strings.Contains(out, "no fingerprint") && !strings.Contains(out, "sha256"), "password: %s", out)
	_, _, code = s.tw("", api, "log", "--leaked", "x-"+v[6:])
	must(t, code != 0, "as an argument")
	out, errb, code = s.tw(v, env, "log", "--leaked", "--stdin")
	must(t, code != 0 && strings.Contains(errb, "not available to AI agents"), "agent: %s%s", out, errb)

	// Less from now on.
	s.tw("", api, "log", "--to", "--level", "names", "--yes")
	s.tw("", env, "run", "-t", "GITHUB_TOKEN", "--", "true")
	s.tw("", env, "run", "-t", "NPM_TOKEN", "--", "true")
	must(t, len(find(`"access"`, `"run"`)) == 2 && len(find(`"access"`, `"run"`, traceSession)) == 1 && len(find(`"failed"`)) == 1, "names: %s", all())
}

// A key in every field that a project, an agent or an MCP client controls.
func TestTraceSmugglesNoKey(t *testing.T) {
	s := newSandbox(t)
	api, _, all := traced(t, s)
	uuid := "5e1f7a52-9c3b-4d68-8a17-2b6c9d0e4f31" // some providers' keys look like this
	for name, v := range map[string]string{"GITHUB_TOKEN": randomToken("ghp_", 36), "HEROKU_API_KEY": uuid, "ODD_KEY": randomToken("", 30)} {
		_, errb, code := s.tw(v, api, "add", name)
		must(t, code == 0, "add: %s", errb)
		dir := filepath.Join(s.home, "w", v)
		os.MkdirAll(filepath.Join(dir, ".git"), 0o755)
		os.WriteFile(filepath.Join(dir, ".ocluso.toml"), []byte("tokens = [\""+v+"\"]\n"), 0o644)
		os.WriteFile(filepath.Join(dir, ".env"), []byte("X=ocluso://"+v+"\n"), 0o644)
		os.WriteFile(filepath.Join(dir, v), []byte("#!/bin/sh\nexec \"$@\"\n"), 0o755)
		session := v
		if v == uuid {
			// Looks like a real session. Only recognised once this command has read the key.
			s.tw("", append(api, "CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID="+v), "run", "-t", name, "--", "true")
			session = "x"
		}
		env := append(append([]string{}, api...), "OCLUSO_AGENT="+v, "CLAUDE_CODE_SESSION_ID="+session, "CODEX_THREAD_ID="+session, "USER="+v, "LOGNAME="+v, "HOSTNAME="+v, "AWS_PROFILE="+v, "PATH="+dir+":/usr/bin:/bin",
			"KUBERNETES_EXEC_INFO="+`{"apiVersion":"client.authentication.k8s.io/v1","spec":{"cluster":{"server":"https://`+v+`"}}}`)
		for _, c := range [][]string{{"run", "-t", name, "--", "true", v}, {"run", "-t", name, "--", v, "true"}, {"run", "-t", name, "--", "./" + v, "true"}, {"run", "-t", name, "-t", v, "--", "true"}, {"run", "-t", v, "--", "true"}, {"run", "--", "true"},
			{"_audit-copy", v}, {"copy", v}, {"send", v, "github:a/" + v}, {"send", name, "github:a/" + v, "--yes"}, {"kube-login", v}, {"aws-login", v}, {"shim-exec", v}, {"check", v}, {"log", "--to", "https://" + v + ".example"}} {
			s.run(dir, "", s.env(env...), twBin, c...)
		}
		s.run(dir, "protocol=https\nhost="+v+"\npath="+v+"\n\n", s.env(env...), twBin, "git-login", "get")
		in, _ := json.Marshal(map[string]any{"session_id": session, "conversation_id": session, "cwd": dir, "tool_name": "Bash", "tool_input": map[string]string{"command": "echo $GITHUB_TOKEN " + v}})
		s.run(dir, string(in), s.env(env...), twBin, "hook", "claude-pre-tool-use")
		c := startMCP(t, s, append(env, `MCP_CLIENT_INFO={"name":"`+v+`","title":"Zed `+v+`","version":"`+v+`"}`)...)
		for i, cmd := range []string{"true " + v, v + " true", "./" + v + " true", "X=" + v + " true"} {
			c.call(2+i, "run_command", map[string]any{"command": cmd, "tokens": []string{name}, "cwd": dir})
			c.wait(2+i, 20*time.Second)
		}
		c.call(9, "run_command", map[string]any{"command": "true", "tokens": []string{v}, "cwd": dir})
		c.wait(9, 20*time.Second)
		got := all()
		must(t, strings.Count(got, `"access"`) > 4, "nothing was sent: %s", got)
		i := strings.Index(got, v)
		must(t, i < 0, "%s was sent: %s", name, got[max(0, i-300):min(len(got), max(0, i)+100)])
	}
}

// The broker logs by itself; its lines arrive like the others.
func TestTraceBroker(t *testing.T) {
	s := newSandbox(t)
	api, find, all := traced(t, s)
	key := randomToken("ghp_", 36)
	s.tw(key, api, "add", "API_KEY")
	s.put(".config/ocluso/broker.json", `{"tokens": {"API_KEY": {"hosts": ["api.github.com"], "agent_allowed": true}, "GONE": {"hosts": ["api.github.com"]}}}`)
	dir, err := os.MkdirTemp("", "brk") // a socket's path has to be short
	must(t, err == nil, "tempdir: %v", err)
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "b.sock")
	background(t, s, append(api, "CLAUDE_CODE_SESSION_ID="+traceSession), "broker", "serve", "--socket", sock)
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		must(t, time.Now().Before(end), "the broker did not start")
	}
	lines, stop := background(t, s, api, "broker", "http", "--socket", sock, "API_KEY", "api.github.com")
	_, err = lines.ReadString('\n')
	must(t, err == nil, "open: %v", err)
	stop()
	_, errb, code := s.tw("", api, "broker", "http", "--socket", sock, "API_KEY", "evil.example")
	must(t, code != 0, "another host: %s", errb)
	for end := time.Now().Add(10 * time.Second); len(find(`"via":"broker"`)) < 3; time.Sleep(50 * time.Millisecond) {
		must(t, time.Now().Before(end), "received: %s", all())
	}
	use, end, no := find(`"access"`, `"via":"broker"`), find(`"end"`, `"via":"broker"`), find(`"denied"`, `"via":"broker"`)
	must(t, len(use) == 1 && len(end) == 1 && len(no) == 1 && use[0]["id"] == end[0]["id"] && use[0]["to"] == "api.github.com" && use[0]["user"] != nil && use[0]["session"] == nil, "use: %v %v %v", use, end, no)
	ks, _ := json.Marshal(use[0]["keys"])
	must(t, strings.Contains(string(ks), printOf(key)) && no[0]["reason"] == "host-not-allowed" && no[0]["to"] == nil && !strings.Contains(all(), "evil.example"), "keys: %s %v", ks, no)
}

// A log product by the command line and by policy: the address is accepted,
// the token goes where the product wants it, and the lines arrive.
func TestLogToProduct(t *testing.T) {
	s := newSandbox(t)
	token := randomToken("wr-", 30)
	var mu sync.Mutex
	var got strings.Builder
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path != "/services/collector/event" || r.Header.Get("Authorization") != "Splunk "+token {
			w.WriteHeader(401)
			return
		}
		got.Write(b)
		io.WriteString(w, `{"text":"Success","code":0}`)
	}))
	defer srv.Close()
	ca := s.put("ca.pem", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})))
	api := []string{"OCLUSO_TEST_UPSTREAM=" + srv.Listener.Addr().String(), "OCLUSO_TEST_UPSTREAM_CA=" + ca}
	s.tw(randomToken("ghp_", 36), api, "add", "GITHUB_TOKEN")
	arrived := func(text string) bool {
		for range 100 {
			mu.Lock()
			ok := strings.Contains(got.String(), text)
			mu.Unlock()
			if ok {
				return true
			}
			time.Sleep(50 * time.Millisecond)
		}
		return false
	}
	to := []string{"log", "--to", "splunk+https://example.com/services/collector/event", "--stdin", "--yes"}
	_, errb, code := s.tw("wrong-token-0123456789", api, to...)
	must(t, code != 0 && strings.Contains(errb, "not switched on") && strings.Contains(errb, "401"), "wrong token: %s", errb)
	_, errb, code = s.tw(token, api, to...)
	must(t, code == 0, "on: %s", errb)
	out, _, _ := s.tw("", api, "log", "--to", "--json")
	must(t, strings.Contains(out, `"to":"splunk+https://example.com"`), "status: %s", out)
	s.tw("", api, "run", "-t", "GITHUB_TOKEN", "--", "true")
	must(t, arrived(`"result":"exit 0"`), "received: %s", got.String())
	s.tw("", api, "log", "--to", "off")
	must(t, arrived(`"result":"off"`), "received: %s", got.String())

	file := s.put("policy.json", `{"version":1,"log_to":"splunk+https://example.com","log_level":"trace","log_token":"`+token+`"}`)
	api = append(api, "OCLUSO_TEST_POLICY="+file)
	out, errb, code = s.tw("", api, "policy")
	must(t, code == 0 && strings.Contains(out, "splunk+https://example.com (trace: ") && strings.Contains(out, "computer name"), "policy: %s%s", out, errb)
	s.tw("", append(api, "CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID="+traceSession), "run", "-t", "GITHUB_TOKEN", "--", "true")
	must(t, arrived(traceSession), "received: %s", got.String())
}
