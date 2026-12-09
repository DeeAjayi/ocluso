// Package broker is a persistent, authenticated holder of credentials that
// performs HTTP requests on a caller's behalf, so a token value never enters
// the caller's process. It is step 2 of docs/THREAT_MODEL.md's stronger
// setup; the design is docs/BROKER.md.
//
// This is Phase 1: the daemon runs as the SAME user as its callers. The
// control channel is a unix socket whose peer is checked (same uid), and each
// authorised session opens a loopback gateway (internal/standin) pinned to one
// allowlisted host for one token. What Phase 1 adds over a per-command
// stand-in is the per-token host allowlist (an approved token can reach only
// its allowlisted hosts, never curl attacker.example), the agent-vs-human
// gate, and a daemon-written audit trail. The UID split that defeats keychain
// reads and process-memory reads is Phase 2; until then the stand-in and the
// loopback address are still readable by another process running as you.
package broker

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/DeeAjayi/ocluso/internal/agent"
	"github.com/DeeAjayi/ocluso/internal/audit"
	"github.com/DeeAjayi/ocluso/internal/keyring"
	"github.com/DeeAjayi/ocluso/internal/standin"
)

// Request is one JSON line a caller sends on the control socket.
type Request struct {
	Op    string `json:"op"`    // "http"
	Token string `json:"token"` // a stored token name
	Host  string `json:"host"`  // the host it wants to reach
}

// Reply is the daemon's one-line answer. On success Error is empty and the
// gateway stays open until the caller closes the connection; the caller points
// its tool at BaseURL and sends StandIn in Header (Bearer unless Scheme says
// otherwise). The gateway swaps the stand-in for the real value and forwards
// only to the allowlisted host.
type Reply struct {
	BaseURL string `json:"base_url,omitempty"`
	StandIn string `json:"standin,omitempty"`
	Header  string `json:"header,omitempty"`
	Scheme  string `json:"scheme,omitempty"`
	Error   string `json:"error,omitempty"`
}

// Daemon serves the control socket.
type Daemon struct {
	keys   keyring.Backend
	policy *Policy
	owner  int // the uid allowed to connect

	// audit and now are injectable for tests.
	audit func(audit.Entry)
	now   func() time.Time

	ln net.Listener
}

// New makes a daemon. owner is the uid permitted to connect (os.Getuid()).
func New(keys keyring.Backend, p *Policy, owner int) *Daemon {
	return &Daemon{
		keys:   keys,
		policy: p,
		owner:  owner,
		audit:  func(e audit.Entry) { audit.Log(e) },
		now:    time.Now,
	}
}

// Serve listens on the unix socket at path until the listener is closed. The
// socket is created 0600; a stale socket from a crashed daemon is removed, but
// a live one is refused.
func (d *Daemon) Serve(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if c, err := net.DialTimeout("unix", path, 200*time.Millisecond); err == nil {
		c.Close()
		return fmt.Errorf("a broker is already listening at %s", path)
	}
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return err
	}
	return d.serve(ln)
}

func (d *Daemon) serve(ln net.Listener) error {
	d.ln = ln
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		go d.handle(c.(*net.UnixConn))
	}
}

// Close stops the listener. Open sessions end when their callers disconnect.
func (d *Daemon) Close() error {
	if d.ln != nil {
		return d.ln.Close()
	}
	return nil
}

// Authorize applies the policy. It returns the matched policy and an empty
// string when the caller may proceed, or a reason to refuse. actor is "human"
// or an agent name. Exposed for testing the decision without a socket.
func (d *Daemon) Authorize(actor, token, host string) (TokenPolicy, string) {
	tp, ok := d.policy.allow(token, host)
	if !ok {
		return tp, fmt.Sprintf("token %q is not allowed to reach %s", token, host)
	}
	if actor != "human" && !tp.AgentAllowed {
		return tp, fmt.Sprintf("token %q is off-limits to agents (%s)", token, actor)
	}
	return tp, ""
}

func (d *Daemon) handle(c *net.UnixConn) {
	defer c.Close()

	pid, uid, err := agent.Peer(c)
	if err != nil || uid != d.owner {
		writeReply(c, Reply{Error: "not allowed"})
		return
	}
	actor, _ := agent.Of(pid)
	if actor == "" {
		actor = "human"
	}

	c.SetReadDeadline(d.now().Add(10 * time.Second))
	var req Request
	if err := json.NewDecoder(io.LimitReader(c, 1<<16)).Decode(&req); err != nil {
		writeReply(c, Reply{Error: "bad request"})
		return
	}
	c.SetReadDeadline(time.Time{})

	if req.Op != "http" && req.Op != "git" {
		writeReply(c, Reply{Error: fmt.Sprintf("unknown op %q", req.Op)})
		return
	}
	host, err := cleanHost(req.Host)
	if err != nil {
		writeReply(c, Reply{Error: err.Error()})
		return
	}
	what := req.Op + " " + host

	tp, deny := d.Authorize(actor, req.Token, host)
	if deny != "" {
		d.audit(audit.Entry{
			Time: d.now(), Event: "denied", Actor: actor, Via: "broker",
			Tokens: []string{req.Token}, PID: pid, Command: what, Result: deny,
		})
		writeReply(c, Reply{Error: deny})
		return
	}

	value, err := d.keys.Get(req.Token)
	if err != nil {
		writeReply(c, Reply{Error: fmt.Sprintf("no value stored for %q", req.Token)})
		return
	}

	sess, rep, err := openSession(req.Op, req.Token, host, tp, value)
	if err != nil {
		writeReply(c, Reply{Error: err.Error()})
		return
	}
	defer sess.close()

	id := audit.NewID()
	start := d.now()
	d.audit(audit.Entry{
		Time: start, ID: id, Event: "access", Actor: actor, Via: "broker",
		Tokens: []string{req.Token}, PID: pid, Command: what,
	})
	writeReply(c, rep)

	// The gateway lives as long as the caller holds the control connection.
	io.Copy(io.Discard, c)

	reqs, errs, red := sess.stats()
	d.audit(audit.Entry{
		Time: d.now(), ID: id, Event: "end", Actor: actor, Via: "broker",
		Tokens: []string{req.Token}, PID: pid, Command: what,
		DurationMS: d.now().Sub(start).Milliseconds(),
		Requests:   reqs, Errors: errs, Redactions: red,
	})
}

// gatewaySession is one open gateway, HTTP or git.
type gatewaySession interface {
	close()
	stats() (requests, errors, redactions int64)
}

// httpSession wraps a standin.Server (the stand-in-swapping HTTP gateway).
type httpSession struct {
	srv   *standin.Server
	value string
}

func (s httpSession) close() { s.srv.Close() }
func (s httpSession) stats() (int64, int64, int64) {
	st := s.srv.Stats()
	return st.Requests, st.Errors, st.Found
}

// openSession starts the gateway for op and builds the reply the caller uses
// to point its tool at the loopback address.
func openSession(op, name, host string, tp TokenPolicy, value string) (gatewaySession, Reply, error) {
	switch op {
	case "http":
		prov := standin.Custom(name, host, []string{tp.header()}, "")
		srv, err := standin.Start(prov, []standin.Key{{Name: name, Value: value}}, standin.Options{})
		if err != nil {
			return nil, Reply{}, errors.New("could not open gateway: " + err.Error())
		}
		s := httpSession{srv: srv, value: value}
		return s, Reply{BaseURL: srv.BaseURL(), StandIn: srv.For(value), Header: tp.header(), Scheme: string(tp.scheme())}, nil
	case "git":
		tr, err := standin.Transport(nil)
		if err != nil {
			return nil, Reply{}, err
		}
		gw, err := startGitGateway(tp.gitUser(), value, &url.URL{Scheme: "https", Host: host}, tr)
		if err != nil {
			return nil, Reply{}, errors.New("could not open git gateway: " + err.Error())
		}
		return gw, Reply{BaseURL: gw.baseURL(), Scheme: "git", Header: "insteadOf https://" + host + "/"}, nil
	}
	return nil, Reply{}, fmt.Errorf("unknown op %q", op)
}

func writeReply(w io.Writer, r Reply) {
	b, _ := json.Marshal(r)
	w.Write(append(b, '\n'))
}

// cleanHost accepts a bare hostname with an optional port, nothing else: no
// scheme, path, query, or user-info that could redirect where the key goes.
func cleanHost(h string) (string, error) {
	h = strings.TrimSpace(h)
	if h == "" || strings.ContainsAny(h, " \t/\\?#@") || strings.Contains(h, "://") ||
		strings.ContainsFunc(h, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return "", errors.New("host must be a bare hostname like api.github.com")
	}
	return strings.ToLower(h), nil
}
