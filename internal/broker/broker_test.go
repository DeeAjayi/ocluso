package broker

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/DeeAjayi/ocluso/internal/audit"
	"github.com/DeeAjayi/ocluso/internal/keyring"
)

func TestHostMatch(t *testing.T) {
	cases := []struct {
		pattern, host string
		want          bool
	}{
		{"api.github.com", "api.github.com", true},
		{"api.github.com", "API.GitHub.Com", true},
		{"api.github.com", "api.github.com:443", true},
		{"api.github.com", "evil.com", false},
		{"api.github.com", "api.github.com.evil.com", false},
		{"*.example.com", "a.example.com", true},
		{"*.example.com", "a.b.example.com", true},
		{"*.example.com", "example.com", false}, // apex not matched by wildcard
		{"*.example.com", "notexample.com", false},
		{"", "example.com", false},
		{"api.github.com", "", false},
	}
	for _, c := range cases {
		if got := hostMatch(c.pattern, c.host); got != c.want {
			t.Errorf("hostMatch(%q,%q) = %v, want %v", c.pattern, c.host, got, c.want)
		}
	}
}

func TestCleanHost(t *testing.T) {
	ok := []string{"api.github.com", "API.Github.com", "host:443", "[::1]:8443"}
	for _, h := range ok {
		if _, err := cleanHost(h); err != nil {
			t.Errorf("cleanHost(%q) unexpected error: %v", h, err)
		}
	}
	bad := []string{"", "https://api.github.com", "api.github.com/v3", "a b", "user@host", "a?b", "a#b"}
	for _, h := range bad {
		if _, err := cleanHost(h); err == nil {
			t.Errorf("cleanHost(%q) = nil error, want rejection", h)
		}
	}
}

func testDaemon(tokens map[string]TokenPolicy, stored map[string]string) *Daemon {
	kr := keyring.NewMemory()
	for n, v := range stored {
		kr.Set(n, v)
	}
	d := New(kr, &Policy{Tokens: tokens}, os.Getuid())
	d.audit = func(audit.Entry) {}
	return d
}

func TestAuthorize(t *testing.T) {
	d := testDaemon(map[string]TokenPolicy{
		"GH":   {Hosts: []string{"api.github.com"}, AgentAllowed: true},
		"PROD": {Hosts: []string{"api.stripe.com"}}, // human-only
	}, nil)

	cases := []struct {
		actor, token, host string
		allowed            bool
	}{
		{"human", "GH", "api.github.com", true},
		{"claude-code", "GH", "api.github.com", true},      // agent allowed on GH
		{"human", "GH", "evil.com", false},                 // host not on allowlist
		{"human", "MISSING", "api.github.com", false},      // no policy
		{"human", "PROD", "api.stripe.com", true},          // human ok
		{"claude-code", "PROD", "api.stripe.com", false},   // agent barred from PROD
	}
	for _, c := range cases {
		_, deny := d.Authorize(c.actor, c.token, c.host)
		if (deny == "") != c.allowed {
			t.Errorf("Authorize(%q,%q,%q): allowed=%v, deny=%q", c.actor, c.token, c.host, c.allowed, deny)
		}
	}
}

// startTest runs a daemon on a temp socket and returns its path, with a
// collector for audit events. AgentAllowed is set so the result does not
// depend on whether the test runner's process tree looks like an agent.
func startTest(t *testing.T, tokens map[string]TokenPolicy, stored map[string]string) (string, func() []audit.Entry) {
	t.Helper()
	d := testDaemon(tokens, stored)
	var mu sync.Mutex
	var log []audit.Entry
	d.audit = func(e audit.Entry) { mu.Lock(); log = append(log, e); mu.Unlock() }

	path := filepath.Join(t.TempDir(), "broker.sock")
	ready := make(chan error, 1)
	go func() {
		// Serve blocks; signal once the listener is up by polling in Open.
		ready <- d.Serve(path)
	}()
	// Wait for the socket to appear.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Cleanup(func() { d.Close(); <-ready })
	return path, func() []audit.Entry { mu.Lock(); defer mu.Unlock(); return append([]audit.Entry(nil), log...) }
}

func TestServeGateway(t *testing.T) {
	path, events := startTest(t,
		map[string]TokenPolicy{"GH": {Hosts: []string{"api.github.com"}, AgentAllowed: true}},
		map[string]string{"GH": "ghp_secretvalue123456"})

	// Allowed host: a gateway opens.
	rep, sess, err := Open(path, Request{Op: "http", Token: "GH", Host: "api.github.com"})
	if err != nil {
		t.Fatalf("Open allowed: %v", err)
	}
	if rep.BaseURL == "" || rep.StandIn == "" {
		t.Fatalf("empty reply: %+v", rep)
	}
	if rep.StandIn == "ghp_secretvalue123456" {
		t.Fatal("reply leaked the real value instead of a stand-in")
	}
	if rep.Header != "Authorization" || rep.Scheme != string(Bearer) {
		t.Errorf("header/scheme = %q/%q", rep.Header, rep.Scheme)
	}
	sess.Close()

	// git op on the same allowlisted host: a git gateway opens (no stand-in).
	grep, gsess, err := Open(path, Request{Op: "git", Token: "GH", Host: "api.github.com"})
	if err != nil {
		t.Fatalf("Open git: %v", err)
	}
	if grep.BaseURL == "" || grep.Scheme != "git" || grep.StandIn != "" {
		t.Fatalf("git reply: %+v", grep)
	}
	gsess.Close()

	// Disallowed host: refused.
	if _, _, err := Open(path, Request{Op: "http", Token: "GH", Host: "evil.com"}); err == nil {
		t.Fatal("Open to disallowed host should fail")
	}
	// Unknown token: refused.
	if _, _, err := Open(path, Request{Op: "http", Token: "NOPE", Host: "api.github.com"}); err == nil {
		t.Fatal("Open with unknown token should fail")
	}

	// Give the end event time to be logged after sess.Close above.
	time.Sleep(20 * time.Millisecond)
	var access, denied bool
	for _, e := range events() {
		switch e.Event {
		case "access":
			access = true
		case "denied":
			denied = true
		}
	}
	if !access {
		t.Error("no access event logged")
	}
	if !denied {
		t.Error("no denied event logged")
	}
}
