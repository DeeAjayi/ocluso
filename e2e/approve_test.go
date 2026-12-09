package e2e

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// approver is a company's approval server (docs/APPROVALS.md).
type approver struct {
	t     *testing.T
	srv   *httptest.Server
	token string
	env   []string
	write func(rules map[string]any)
	mu    sync.Mutex
	asked []map[string]string // new requests
	polls map[string]int
	state func(q map[string]string, polls int) string // "" is approved
	raw   func(w http.ResponseWriter, r *http.Request, id string)
}

// always answers every request with state.
func always(state string) func(map[string]string, int) string {
	return func(map[string]string, int) string { return state }
}

func (x *approver) set(state func(map[string]string, int) string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.state, x.raw = state, nil
}

// new returns the keys asked for since the last time.
func (x *approver) new() string {
	x.mu.Lock()
	defer x.mu.Unlock()
	var out []string
	for _, q := range x.asked {
		out = append(out, q["key"])
	}
	x.asked = nil
	return strings.Join(out, " ")
}

func (x *approver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+x.token {
		w.WriteHeader(401)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/v1/requests/")
	q := map[string]string{"id": id}
	if r.Method == http.MethodPost {
		b, _ := io.ReadAll(r.Body)
		if json.Unmarshal(b, &q) != nil || r.URL.Path != "/v1/requests" || len(q) != 7 {
			x.t.Errorf("request: %s %s", r.URL, b)
		}
		id = q["id"]
		if _, known := x.polls[id]; !known {
			x.asked, x.polls[id] = append(x.asked, q), 0
		}
	} else if _, known := x.polls[id]; !known {
		x.t.Errorf("%s %s", r.Method, r.URL)
	} else {
		x.polls[id]++
	}
	if x.raw != nil {
		x.raw(w, r, id)
		return
	}
	st := x.state(q, x.polls[id])
	json.NewEncoder(w).Encode(map[string]string{"id": id, "state": st, "by": "Ada", "until": time.Now().Add(time.Minute).UTC().Format(time.RFC3339)})
}

// newApprover starts a server that says yes, with rules for keys. It is
// trusted through the policy's ca_file, as a company's own would be.
func newApprover(t *testing.T, s *sandbox, keys ...string) *approver {
	t.Helper()
	x := &approver{t: t, token: randomToken("apr-", 30), polls: map[string]int{}, state: always("approved")}
	x.srv = httptest.NewTLSServer(x)
	t.Cleanup(x.srv.Close)
	dir := filepath.Join(s.root, "etc")
	os.MkdirAll(dir, 0o755)
	file, ca := filepath.Join(dir, "policy.json"), filepath.Join(dir, "ca.pem")
	os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: x.srv.Certificate().Raw}), 0o644)
	x.write = func(more map[string]any) {
		p := map[string]any{"version": 1, "contact": "it@corp.example", "approve": keys, "approve_at": x.srv.URL, "approve_token": x.token, "ca_file": ca}
		for k, v := range more {
			if p[k] = v; v == nil {
				delete(p, k)
			}
		}
		b, _ := json.Marshal(p)
		os.WriteFile(file, b, 0o644)
	}
	x.write(nil)
	x.env = []string{"OCLUSO_TEST_POLICY=" + file, "OCLUSO_TEST_APPROVE_WAIT=20s"}
	t.Cleanup(func() {
		for _, o := range s.outputs {
			if strings.Contains(o, x.token) {
				t.Error("approve_token was printed")
			}
		}
	})
	return x
}

func (x *approver) agent(more ...string) []string {
	return append(append(append([]string{}, x.env...), "CLAUDECODE=1"), more...)
}

func TestApproveRun(t *testing.T) {
	s := newSandbox(t)
	x := newApprover(t, s, "*_PROD")
	v := randomToken("Db7", 30)
	for n, v := range map[string]string{"DB_PROD": v, "DB_DEV": randomToken("Db7", 30), "B_PROD": randomToken("Db7", 30)} {
		_, errb, code := s.tw(v, x.env, "add", n)
		must(t, code == 0, "add: %s", errb)
	}
	run := []string{"run", "-t", "DB_PROD", "--", "sh", "-c", "echo n=${#DB_PROD}", "typed-by-hand"}

	// A person is not asked, and neither is anybody about other keys.
	out, errb, _ := s.tw("", x.env, run...)
	must(t, strings.Contains(out, "n=33") && x.new() == "", "a person: %s%s", out, errb)
	out, _, code := s.tw("", x.agent(), "run", "-t", "DB_DEV", "--", "echo", "RAN")
	must(t, code == 0 && strings.Contains(out, "RAN") && x.new() == "", "another key: %s", out)

	// Approved after a while.
	x.set(func(_ map[string]string, polls int) string {
		return map[bool]string{true: "waiting", false: "approved"}[polls < 4]
	})
	out, errb, code = s.tw("", x.agent(), run...)
	must(t, code == 0 && strings.Contains(out, "n=33") && strings.Count(errb, "Waiting up to") == 1 && strings.Contains(errb, "may use DB_PROD only after") && strings.Contains(errb, "it@corp.example"), "approved: %s%s", out, errb)
	x.mu.Lock()
	q := x.asked[0]
	x.mu.Unlock()
	body := fmt.Sprint(q)
	must(t, q["key"] == "DB_PROD" && q["agent"] == "claude-code" && q["program"] == "sh" && len(q["id"]) == 32 && len(q["device"]) > 8 && q["user"] != "" && !strings.Contains(body, "typed-by-hand") && !strings.Contains(body, s.root), "sent: %s", body)
	at, err := time.Parse(time.RFC3339, q["at"])
	must(t, err == nil && time.Since(at) < time.Minute && x.new() == "DB_PROD", "at: %s", q["at"])
	log, _, _ := s.tw("", x.env, "log", "--json", "--event", "approval")
	must(t, strings.Contains(log, `"asked"`) && strings.Contains(log, "approved: by Ada"), "log: %s", log)

	// An answer that is there at once is not worth a message. Once per command,
	// also with an ocluso inside it. A variable can't make a key appear.
	x.set(always("approved"))
	out, errb, _ = s.tw("", x.agent(), "run", "-t", "DB_PROD", "--", "sh", "-c", "ocluso run -t DB_PROD -- sh -c 'echo n=${#DB_PROD}; ocluso run -t DB_PROD -- sh -c \"echo \\$DB_PROD\"'")
	must(t, strings.Contains(out, "n=33") && strings.Contains(out, "[REDACTED:DB_PROD]") && !strings.Contains(errb, "approve") && x.new() == "DB_PROD", "nested: %s%s", out, errb)
	out, _, _ = s.tw("", x.agent("OCLUSO_APPROVED=DB_PROD=MINE", "MINE=abcdefgh1234"), "run", "-t", "DB_PROD", "--", "sh", "-c", `[ "$DB_PROD" = abcdefgh1234 ] && echo only mine`)
	must(t, strings.Contains(out, "only mine") && x.new() == "", "a made-up approval: %s", out)
	_, _, code = s.tw("", x.agent(), "run", "-t", "DB_PROD", "-t", "B_PROD", "--", "true")
	must(t, code == 0 && x.new() == "DB_PROD B_PROD", "two keys")

	// Several at once, each with a request of its own.
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		cmd := exec.Command(twBin, run...)
		cmd.Env, cmd.Dir = s.env(x.agent()...), s.home
		go func() {
			defer wg.Done()
			if b, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(b), "n=33") {
				t.Errorf("at the same time: %s", b)
			}
		}()
	}
	wg.Wait()
	must(t, strings.Count(x.new(), "DB_PROD") == 5, "at the same time")

	// Whatever is not a clear yes is a no.
	refused := func(what, says, logged string, more ...string) {
		t.Helper()
		out, errb, code := s.tw("", x.agent(more...), run...)
		must(t, code != 0 && out == "" && strings.Contains(errb, says) && strings.Contains(errb, "it@corp.example"), "%s: %s%s", what, out, errb)
		log, _, _ := s.tw("", x.env, "log", "--json", "--event", "denied", "-n", "1")
		must(t, strings.Contains(log, "approval "+logged) && strings.Contains(log, "DB_PROD"), "%s, log: %s", what, log)
	}
	x.set(always("declined"))
	refused("declined", "was not used: declined by Ada", "declined")
	x.set(always("expired"))
	refused("expired", "in time", "expired")
	x.set(always("waiting"))
	refused("timeout", "nobody approved it within 1 second", "unanswered", "OCLUSO_TEST_APPROVE_WAIT=1s")
	yes := func(w http.ResponseWriter, id string, until time.Duration) {
		fmt.Fprintf(w, `{"id":%q,"state":"approved","by":"Eve","until":%q}`, id, time.Now().Add(until).Format(time.RFC3339))
	}
	for what, c := range map[string]struct {
		says string
		raw  func(w http.ResponseWriter, r *http.Request, id string)
	}{
		"forged id": {"another request", func(w http.ResponseWriter, _ *http.Request, _ string) { yes(w, strings.Repeat("0", 32), time.Hour) }},
		"too late":  {"clock", func(w http.ResponseWriter, _ *http.Request, id string) { yes(w, id, -time.Minute) }},
		"redirect": {"redirect", func(w http.ResponseWriter, r *http.Request, id string) {
			w.Header().Set("Location", x.srv.URL+"/v1/requests/"+id)
			w.WriteHeader(http.StatusSeeOther)
			yes(w, id, time.Hour)
		}},
		"too many":     {"Wait ten minutes", func(w http.ResponseWriter, _ *http.Request, _ string) { w.WriteHeader(429) }},
		"sign-in page": {"expects", func(w http.ResponseWriter, _ *http.Request, _ string) { io.WriteString(w, "<html>") }},
	} {
		x.mu.Lock()
		x.raw = c.raw
		x.mu.Unlock()
		refused(what, c.says, "unreachable")
	}
	x.set(always("approved"))
	x.write(map[string]any{"approve_token": "wrong"})
	refused("wrong token", "approve_token", "unreachable")
	x.write(map[string]any{"ca_file": nil})
	refused("unknown certificate", "can't be reached", "unreachable")
	x.write(map[string]any{"approve_at": "https://127.0.0.1:1"})
	refused("server down", "can't be reached", "unreachable")
	x.write(map[string]any{"approve_at": "https://approve.corp.example"})
	refused("proxy down", "can't be reached", "unreachable", "HTTPS_PROXY=http://me:proxy-password@127.0.0.1:1")
	for _, o := range s.outputs {
		must(t, !strings.Contains(o, "proxy-password"), "the proxy's password: %s", o)
	}
	x.write(map[string]any{"approve_at": nil})
	_, errb, code = s.tw("", x.env, run...)
	must(t, code != 0 && strings.Contains(errb, "ocluso policy"), "a mistake stops everybody: %s", errb)
	x.write(nil)
	x.new()

	// Ctrl-C while waiting.
	x.set(always("waiting"))
	cmd := exec.Command(twBin, "run", "-t", "DB_PROD", "--", "touch", filepath.Join(s.root, "ran"))
	cmd.Env, cmd.Dir = s.env(x.agent()...), s.home
	must(t, cmd.Start() == nil, "start")
	for i := 0; x.new() == ""; i++ {
		must(t, i < 200, "nobody was asked")
		time.Sleep(50 * time.Millisecond)
	}
	start := time.Now()
	cmd.Process.Signal(syscall.SIGINT)
	err = cmd.Wait()
	_, ran := os.Stat(filepath.Join(s.root, "ran"))
	must(t, err != nil && ran != nil && time.Since(start) < 5*time.Second, "Ctrl-C: %v after %s", err, time.Since(start))

	// What uses no key asks nobody.
	out, errb, _ = s.tw("", x.agent(), "check", "DB_PROD")
	must(t, x.new() == "" && strings.Contains(out+errb, "approval"), "check: %s%s", out, errb)
	for _, c := range [][]string{{"policy"}, {"policy", "--json"}, {"doctor"}} {
		out, errb, _ = s.tw("", x.agent(), c...)
		must(t, strings.Contains(out, "*_PROD") && x.new() == "", "%v: %s%s", c, out, errb)
	}
	s.assertNoLeak(v)
}

func TestApprovePaths(t *testing.T) {
	s := newSandbox(t)
	id, secret, db, ai := "AKIAABCDEFGHIJ234567", randomToken("zz", 38), randomToken("Db7", 30), randomToken("sk-proj-", 40)
	sts, tmp := fakeSTS(t, id)
	os.WriteFile(filepath.Join(s.fakebin, "apicall"), []byte("#!/bin/sh\necho \"n=${#DB_PROD}\"\n"), 0o755)
	for _, c := range [][]string{{db, "DB_PROD", "--for", "apicall"}, {ai, "OPENAI_API_KEY"}, {id, "AWS_ACCESS_KEY_ID"}, {secret, "AWS_SECRET_ACCESS_KEY"}} {
		_, errb, code := s.tw(c[0], nil, append([]string{"add"}, c[1:]...)...)
		must(t, code == 0, "add: %s", errb)
	}
	x := newApprover(t, s, "DB_PROD", "OPENAI_API_KEY", "AWS_*", "MY_APP", "GH_LOGIN", "SRV_*")
	x.env = append(x.env, "OCLUSO_TEST_AWS="+sts.URL)
	// try runs something twice, with a yes and with a no.
	try := func(what, asked string, env []string, with string, do func(env []string) string) {
		t.Helper()
		x.set(always("approved"))
		out := do(x.agent(env...))
		got := x.new()
		must(t, got == asked && strings.Contains(out, with), "%s, approved: asked for %q: %s", what, got, out)
		x.set(always("declined"))
		out = do(x.agent(env...))
		got = x.new()
		must(t, strings.HasPrefix(asked, got) && got != "" && !strings.Contains(out, with) && strings.Contains(out, "by Ada"), "%s, declined: asked for %q: %s", what, got, out)
	}
	tw := func(args ...string) func([]string) string {
		return func(env []string) string {
			out, errb, _ := s.tw("", env, args...)
			return out + errb
		}
	}
	try("shim", "DB_PROD", nil, "n=33", tw("shim-exec", "apicall"))

	repo := filepath.Join(s.home, "repo")
	os.MkdirAll(repo, 0o755)
	os.WriteFile(filepath.Join(repo, ".env"), []byte("PW=ocluso://DB_PROD\n"), 0o600)
	os.WriteFile(filepath.Join(repo, "config.yml"), []byte("password: ocluso://DB_PROD\n"), 0o600)
	for _, f := range []string{".env", "config.yml"} {
		_, errb, code := s.tw("", nil, "trust", filepath.Join(repo, f), "--yes")
		must(t, code == 0, "trust %s: %s", f, errb)
	}
	try(".env file", "DB_PROD", nil, "n=33", tw("run", "--env-file", filepath.Join(repo, ".env"), "--", "sh", "-c", "echo n=${#PW}"))
	try("config file", "DB_PROD", nil, "REDACTED:DB_PROD", func(env []string) string {
		out, errb, _ := s.run(repo, "", s.env(env...), twBin, "run", "--file", "config.yml", "--", "cat", "{}")
		return out + errb
	})

	// The halves of an AWS key are one key.
	aws := []string{"run", "-t", "AWS_ACCESS_KEY_ID", "-t", "AWS_SECRET_ACCESS_KEY", "--", "sh", "-c", `echo "n=${#AWS_SECRET_ACCESS_KEY} s=${#AWS_SESSION_TOKEN}"`}
	try("AWS key", "AWS_SECRET_ACCESS_KEY", nil, "n=40 s=0", tw(aws...))
	s.tw("", nil, "edit", "AWS_SECRET_ACCESS_KEY", "--short-lived")
	try("short-lived AWS key", "AWS_SECRET_ACCESS_KEY", nil, "n=40 s=82", tw(aws...))

	// Stand-ins, also for a command inside an approved one.
	try("stand-in", "OPENAI_API_KEY", nil, "sk-ocluso", tw("run", "--stand-in", "-t", "OPENAI_API_KEY", "--", "sh", "-c", `echo "$OPENAI_API_KEY" | cut -c1-9`))
	try("stand-in inside", "OPENAI_API_KEY", nil, "sk-ocluso", tw("run", "-t", "OPENAI_API_KEY", "--", "sh", "-c", `ocluso run --stand-in -t OPENAI_API_KEY -- sh -c 'echo "$OPENAI_API_KEY" | cut -c1-9'`))
	try("in a stand-in", "OPENAI_API_KEY", nil, "sk-ocluso", tw("run", "--stand-in", "-t", "OPENAI_API_KEY", "--", "sh", "-c", `ocluso run -t OPENAI_API_KEY -- sh -c 'echo "$OPENAI_API_KEY" | cut -c1-9'`))

	// Other programs' logins.
	os.MkdirAll(filepath.Join(s.home, ".aws"), 0o700)
	os.WriteFile(filepath.Join(s.home, ".aws", "credentials"), []byte("[work]\naws_access_key_id = "+id+"\naws_secret_access_key="+secret+"x\n"), 0o600)
	out, errb, code := s.tw("", []string{"OCLUSO_TEST_AWS=" + sts.URL}, "logins", "move", "aws", "--yes")
	must(t, code == 0, "logins move: %s%s", out, errb)
	try("aws-login", "AWS_SECRET_ACCESS_KEY_WORK", nil, tmp["SessionToken"], tw("aws-login", "work"))
	s.outputs = nil // the temporary key is meant to be there

	tok := randomToken("gho_", 36)
	os.WriteFile(filepath.Join(s.fakebin, "gh"), []byte(fakeGH), 0o755)
	os.MkdirAll(filepath.Join(s.home, ".config", "gh"), 0o755)
	os.WriteFile(filepath.Join(s.home, ".config", "gh", "hosts.yml"), []byte("github.com:\n    git_protocol: ssh\n    users:\n        me:\n    user: me\n"), 0o600)
	os.WriteFile(filepath.Join(s.home, "gh-keychain"), []byte(tok+"\n"), 0o600)
	os.WriteFile(filepath.Join(s.home, ".gitconfig"), []byte("[credential \"https://github.com\"]\n\thelper = !gh auth git-credential\n"), 0o644)
	out, errb, code = s.tw("", append(s.withShims(), "NEWGH=1", "GH_TOKEN="), "logins", "move", "gh", "--yes")
	must(t, code == 0, "logins move gh: %s%s", out, errb)
	bin := filepath.Join(s.root, "clients")
	os.MkdirAll(bin, 0o755)
	b, err := exec.Command("go", "build", "-o", filepath.Join(bin, "git-remote-https"), "../internal/testing/fakekube").CombinedOutput()
	must(t, err == nil, "build: %s", b)
	gitLogin := func(env []string) string {
		out, errb, _ := s.run(s.home, "", s.env(env...), filepath.Join(bin, "git-remote-https"), "/bin/sh", "-c", "printf 'protocol=https\\nhost=github.com\\n\\n' > ask; '"+twBin+"' git-login get < ask")
		return out + errb
	}
	try("git-login", "GH_LOGIN", []string{"OCLUSO_TEST_KUBE_CLIENTS=" + bin}, "password="+tok, gitLogin)

	s.outputs = nil // these logins are meant to be there

	// Key files, lent or used to make a token.
	rk, _ := rsa.GenerateKey(rand.Reader, 2048)
	file := filepath.Join(s.home, "my-app.private-key.pem")
	os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(rk)}), 0o600)
	out, errb, code = s.tw("", nil, "keep", file, "--yes", "--name", "MY_APP", "--agents")
	must(t, code == 0, "keep: %s%s", out, errb)
	try("key file", "MY_APP", nil, "lent", tw("run", "-t", "MY_APP", "--", "sh", "-c", `test -s "$1" && echo lent`, "x", "{}"))
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(201)
			io.WriteString(w, `{"token":"`+tok+`"}`)
			return
		}
		io.WriteString(w, `{"id":77}`)
	}))
	defer gh.Close()
	app := []string{"OCLUSO_TEST_GITHUB=" + gh.URL}
	_, errb, code = s.tw("", app, "add", "GITHUB_TOKEN", "--from", "github-app://12345/MY_APP/acme/shop")
	must(t, code == 0, "add --from: %s", errb)
	try("a token made with a key file", "MY_APP", app, "n=40", tw("run", "-t", "GITHUB_TOKEN", "--", "sh", "-c", "echo n=${#GITHUB_TOKEN}"))

	// An MCP server would keep the key, so it gets none, whoever starts it.
	cfg := filepath.Join(s.home, ".cursor", "mcp.json")
	os.MkdirAll(filepath.Dir(cfg), 0o755)
	os.WriteFile(cfg, []byte(`{"mcpServers": {"srv": {"command": "apicall", "args": [], "env": {"SRV_API_KEY": "`+randomToken("sbp_", 40)+`"}}}}`), 0o600)
	out, errb, code = s.tw("", nil, "mcp-keys", "move", "--yes")
	must(t, code == 0 && strings.Contains(out, "SRV_API_KEY"), "mcp-keys move: %s%s", out, errb)
	var doc struct {
		S map[string]struct {
			Command string
			Args    []string
			Env     map[string]string
		} `json:"mcpServers"`
	}
	b, _ = os.ReadFile(cfg)
	must(t, json.Unmarshal(b, &doc) == nil, "config: %s", b)
	srv := doc.S["srv"]
	x.set(always("approved"))
	for _, env := range [][]string{x.env, x.agent()} {
		out, errb, code = s.run(s.home, "", s.env(append(env, "SRV_API_KEY="+srv.Env["SRV_API_KEY"])...), srv.Command, srv.Args...)
		must(t, code != 0 && out == "" && strings.Contains(errb, "key of its own") && x.new() == "", "mcp-run: %d %s%s", code, out, errb)
	}

	// Nobody is asked in the background.
	_, errb, code = s.tw("", x.agent("OCLUSO_BACKGROUND=1"), "run", "-t", "DB_PROD", "--", "true")
	must(t, code != 0 && strings.Contains(errb, "background") && x.new() == "", "background: %s", errb)
	s.assertNoLeak(db)
	s.assertNoLeak(secret)
}

func TestApproveKube(t *testing.T) {
	s := newSandbox(t)
	realKubectl(t, s)
	one, two := fakeCluster(t), fakeCluster(t)
	tok := randomToken("tok-", 60)
	crt, key := clientCert(t)
	dir := filepath.Join(s.home, ".kube")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "config"), []byte(kubeConfig(one, two, tok, crt, key)), 0o600)
	ca, _ := base64.StdEncoding.DecodeString(two.ca)
	os.WriteFile(filepath.Join(dir, "two.crt"), ca, 0o600)
	out, errb, code := s.tw("", nil, "kube", "move", "--yes")
	must(t, code == 0, "move: %s%s", out, errb)
	one.seen()
	x := newApprover(t, s, "KUBE-*")
	k := func(env []string) (string, int) {
		out, errb, code := s.run(s.home, "", s.env(env...), filepath.Join(s.fakebin, "kubectl"), "get", "--raw", "/version")
		return out + errb, code
	}
	out, code = k(x.env)
	must(t, code == 0 && one.seen() == tok && x.new() == "", "a person: %s", out)
	out, code = k(x.agent())
	must(t, code == 0 && one.seen() == tok, "approved: %s", out)
	x.mu.Lock()
	q := x.asked[0]
	x.mu.Unlock()
	must(t, q["program"] == "kubectl" && x.new() == "kube-admin-one", "asked: %v", q)
	x.set(always("declined"))
	out, code = k(x.agent())
	must(t, code != 0 && one.seen() == "" && strings.Contains(out, "by Ada") && x.new() != "", "declined: %s", out)
}

func TestApproveMCP(t *testing.T) {
	s := newSandbox(t)
	x := newApprover(t, s, "*_PROD")
	for _, n := range []string{"DB_PROD", "B_PROD"} {
		s.tw(randomToken("Db7", 30), x.env, "add", n)
	}
	mc := startMCP(t, s, append(x.env, "OCLUSO_TEST_APPROVE_WAIT=1s")...)
	n := 0
	run := func(command string, tokens ...string) string {
		t.Helper()
		n++
		mc.call(n, "run_command", map[string]any{"command": command, "tokens": tokens})
		return string(mc.wait(n, 20*time.Second))
	}
	out := run("echo n=${#DB_PROD}", "DB_PROD")
	must(t, strings.Contains(out, "n=33") && x.new() == "DB_PROD", "approved: %s", out)

	// Not answered in time: the same call goes on with the same question.
	x.set(always("waiting"))
	out = run("echo n=${#DB_PROD}", "DB_PROD")
	must(t, !strings.Contains(out, "n=33") && strings.Contains(out, "call this again") && strings.Contains(out, "it@corp.example") && x.new() == "DB_PROD", "unanswered: %s", out)
	out = run("echo other n=${#DB_PROD}", "DB_PROD")
	must(t, !strings.Contains(out, "n=33") && x.new() == "DB_PROD", "another command is another question: %s", out)
	x.set(always("approved"))
	out = run("echo n=${#DB_PROD}", "DB_PROD")
	must(t, strings.Contains(out, "n=33") && x.new() == "", "again: %s", out)
	out = run("echo n=${#DB_PROD}", "DB_PROD")
	must(t, strings.Contains(out, "n=33") && x.new() == "DB_PROD", "one yes was used twice: %s", out)

	// Back after the question has ended: people are asked anew.
	x.set(always("waiting"))
	out = run("echo late", "DB_PROD")
	must(t, x.new() == "DB_PROD", "late: %s", out)
	x.set(func(q map[string]string, _ int) string {
		return map[bool]string{true: "expired", false: "approved"}[len(x.asked) == 0]
	})
	out = run("echo late", "DB_PROD")
	must(t, strings.Contains(out, `"exit_code":0`) && x.new() == "DB_PROD", "late, again: %s", out)

	// Two keys, and only one answered: that yes is not lost.
	x.set(func(q map[string]string, _ int) string {
		return map[bool]string{true: "waiting", false: "approved"}[q["key"] == "B_PROD" || q["key"] == ""]
	})
	out = run("echo both", "DB_PROD", "B_PROD")
	must(t, strings.Contains(out, "call this again") && x.new() == "DB_PROD B_PROD", "two keys: %s", out)
	x.set(always("approved"))
	out = run("echo both ${#B_PROD}", "DB_PROD")
	x.new()
	out = run("echo both", "DB_PROD", "B_PROD")
	must(t, strings.Contains(out, `"exit_code":0`) && x.new() == "", "two keys, again: %s", out)

	// A command inside gets what the call has.
	out = run("ocluso run -t DB_PROD -- sh -c 'echo n=${#DB_PROD}'", "DB_PROD")
	must(t, strings.Contains(out, "n=33") && x.new() == "DB_PROD", "inside: %s", out)
	x.set(always("declined"))
	out = run("echo n=${#DB_PROD}", "DB_PROD")
	must(t, !strings.Contains(out, "n=33") && strings.Contains(out, "by Ada") && x.new() == "DB_PROD", "declined: %s", out)
}

func TestApproveBroker(t *testing.T) {
	s := newSandbox(t)
	x := newApprover(t, s, "*_PROD")
	s.tw(randomToken("Db7", 30), x.env, "add", "DB_PROD")
	may := func(who string, more ...string) (string, int) {
		_, errb, code := s.tw("", append(x.env, more...), "_broker-"+who)
		return errb, code
	}
	out, code := may("human")
	must(t, code == 0 && x.new() == "", "a person: %s", out)
	out, code = may("agent")
	x.mu.Lock()
	q := x.asked[0]
	x.mu.Unlock()
	must(t, code == 0 && q["agent"] == "claude-code" && q["program"] == "ocluso" && x.new() == "DB_PROD", "approved: %s %v", out, q)
	x.set(always("declined"))
	out, code = may("agent")
	must(t, code != 0 && strings.Contains(out, "declined by Ada") && x.new() == "DB_PROD", "declined: %s", out)
	log, _, _ := s.tw("", x.env, "log", "--json", "--event", "denied")
	must(t, strings.Contains(log, "approval declined: by Ada") && strings.Contains(log, `"broker"`) && strings.Contains(log, "claude-code"), "log: %s", log)
	x.set(always("waiting"))
	out, code = may("agent", "OCLUSO_TEST_APPROVE_WAIT=1s")
	must(t, code != 0 && strings.Contains(out, "nobody approved it within 1 second") && x.new() == "DB_PROD", "unanswered: %s", out)
	x.set(always("approved"))
	for _, who := range []string{"apart", "other"} {
		out, code = may(who)
		must(t, code != 0 && strings.Contains(out, "can't ask for that") && strings.Contains(out, "it@corp.example") && x.new() == "", "%s: %s", who, out)
	}
}

func TestApproveSSH(t *testing.T) {
	s, env := sshBox(t)
	x := newApprover(t, s, "ssh-*")
	x.env = append(x.env, env...)
	h := newSSHHost(t)
	path := filepath.Join(s.home, ".ssh", "id_work")
	h.allow(keygen(t, path, "ed25519", ""))

	spare := filepath.Join(s.root, "spare")
	os.WriteFile(spare, []byte(readAll(t, path)), 0o600)
	os.WriteFile(spare+".pub", []byte(readAll(t, path+".pub")), 0o600)
	_, errb, code := s.tw("", x.env, "keep", path, "--yes")
	must(t, code == 0, "keep: %s", errb)
	x.new()

	out, code := s.ssh(h, x.env, path)
	must(t, code == 0 && x.new() == "", "a person: %s", out)
	x.set(func(_ map[string]string, polls int) string {
		return map[bool]string{true: "waiting", false: "approved"}[polls < 3]
	})
	out, code = s.ssh(h, x.agent(), path)
	must(t, code == 0 && strings.Contains(out, "welcome") && strings.Contains(out, "for a person to approve it") && x.new() == "ssh-work", "approved: %s", out)
	x.set(always("declined"))
	out, code = s.ssh(h, x.agent(), path)
	must(t, code != 0 && x.new() == "ssh-work", "declined: %s", out)
	log, _, _ := s.tw("", x.env, "log", "--json")
	must(t, strings.Contains(log, "approval declined: by Ada") && strings.Contains(log, "approved: by Ada"), "log: %s", log)

	// The agent that ssh had before has the key with a certificate. That is no
	// way round it.
	ca := filepath.Join(s.root, "ca")
	keygen(t, ca, "ed25519", "")
	b, err := exec.Command("ssh-keygen", "-q", "-s", ca, "-I", "me", "-n", "me", spare+".pub").CombinedOutput()
	must(t, err == nil, "certificate: %s", b)
	sock := filepath.Join(strings.TrimPrefix(env[0], "OCLUSO_HOME="), "up.sock")
	up := exec.Command("ssh-agent", "-D", "-a", sock)
	must(t, up.Start() == nil, "ssh-agent")
	defer up.Process.Kill()
	for range 50 {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	add := exec.Command("ssh-add", "-q", spare)
	add.Env = []string{"SSH_AUTH_SOCK=" + sock, "PATH=/usr/bin:/bin", "HOME=" + s.home}
	b, err = add.CombinedOutput()
	must(t, err == nil, "ssh-add: %s", b)
	h2 := newSSHHost(t)
	h2.allow(readAll(t, spare+"-cert.pub"))
	out, code = s.ssh(h2, append(x.env, "SSH_AUTH_SOCK="+sock), path)
	must(t, code == 0 && x.new() == "", "certificate, a person: %s", out)
	out, code = s.ssh(h2, x.agent("SSH_AUTH_SOCK="+sock), path)
	must(t, code != 0 && x.new() == "ssh-work", "certificate, declined: %s", out)
	x.set(always("approved"))
	out, code = s.ssh(h2, x.agent("SSH_AUTH_SOCK="+sock), path)
	must(t, code == 0 && x.new() == "ssh-work", "certificate, approved: %s", out)
}

// docker's login goes out through a credential helper: the rule counts there too.
func TestApproveDockerLogin(t *testing.T) {
	s := newSandbox(t)
	pass := randomToken("ghp_", 36)
	s.writeMode(".docker/config.json", `{"auths": {"ghcr.io": {"auth": "`+b64("me:"+pass)+`"}}}`, 0o600)
	env := s.withShims()
	_, errb, code := s.tw("", env, "logins", "move", "docker", "--yes")
	must(t, code == 0, "move: %s", errb)
	x := newApprover(t, s, "DOCKER_LOGIN_*")
	docker := s.client("docker")
	const get = "printf ghcr.io > ask; exec docker-credential-ocluso get < ask"
	out, errb, code := docker(s.env(append(env, x.env...)...), get)
	must(t, code == 0 && strings.Contains(out, pass) && x.new() == "", "a person was asked: %s", errb)
	for state, ok := range map[string]bool{"approved": true, "declined": false} {
		x.set(always(state))
		out, errb, code = docker(s.env(append(env, x.agent()...)...), get)
		must(t, (code == 0) == ok && strings.Contains(out, pass) == ok && strings.Count(x.new(), "DOCKER_LOGIN_") == 1, "%s: %d %s", state, code, errb)
	}
	x.srv.Close()
	out, errb, code = docker(s.env(append(env, x.agent()...)...), get)
	must(t, code != 0 && !strings.Contains(out, pass), "server gone: %s", errb)
}
