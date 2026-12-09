package broker

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

// Scheme says how a token's value is placed in a request.
type Scheme string

const (
	// Bearer sends Authorization: Bearer <value>. The default.
	Bearer Scheme = "bearer"
	// HeaderScheme sends <Header>: <value> verbatim.
	HeaderScheme Scheme = "header"
)

// TokenPolicy is what one token may be used for through the broker.
type TokenPolicy struct {
	// Hosts is the allowlist. An entry is either an exact host
	// ("api.github.com") or a wildcard ("*.example.com") that matches any
	// subdomain but not the apex. This is the protection that stops an
	// approved token from being sent to an attacker's host.
	Hosts []string `json:"hosts"`
	// Scheme and Header decide how the value is attached. Default: bearer.
	Scheme Scheme `json:"scheme,omitempty"`
	Header string `json:"header,omitempty"`
	// AgentAllowed lets a caller that looks like an AI agent use this token.
	// Off by default: prod/billing tokens stay human-only, as with
	// --no-agents elsewhere in ocluso.
	AgentAllowed bool `json:"agent_allowed,omitempty"`
	// GitUser is the HTTP Basic username for the git op (the token is the
	// password). Default "x-access-token", which GitHub and GitLab accept.
	GitUser string `json:"git_user,omitempty"`
}

// gitUser is the Basic-auth username for git-over-HTTPS, defaulting to a value
// GitHub and GitLab both accept with the token as the password.
func (tp TokenPolicy) gitUser() string {
	if tp.GitUser != "" {
		return tp.GitUser
	}
	return "x-access-token"
}

// header is the request header this policy's value goes in.
func (tp TokenPolicy) header() string {
	if tp.Scheme == HeaderScheme && tp.Header != "" {
		return tp.Header
	}
	return "Authorization"
}

// scheme is the policy's scheme, defaulting to bearer.
func (tp TokenPolicy) scheme() Scheme {
	if tp.Scheme == "" {
		return Bearer
	}
	return tp.Scheme
}

// Policy maps token names to what they may do through the broker.
type Policy struct {
	Tokens map[string]TokenPolicy `json:"tokens"`
}

// Load reads a policy file. A missing file is an empty policy, not an error.
func Load(path string) (*Policy, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &Policy{Tokens: map[string]TokenPolicy{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var p Policy
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("broker policy %s: %w", path, err)
	}
	if p.Tokens == nil {
		p.Tokens = map[string]TokenPolicy{}
	}
	return &p, nil
}

// allow reports whether token may be used against host, and returns its policy.
func (p *Policy) allow(token, host string) (TokenPolicy, bool) {
	tp, ok := p.Tokens[token]
	if !ok {
		return TokenPolicy{}, false
	}
	for _, pat := range tp.Hosts {
		if hostMatch(pat, host) {
			return tp, true
		}
	}
	return tp, false
}

// hostMatch matches an allowlist entry against a host, case-insensitively and
// ignoring any port. "*.example.com" matches a subdomain (at any depth) but
// not the apex; any other entry matches only itself.
func hostMatch(pattern, host string) bool {
	pattern = strings.ToLower(strings.TrimSuffix(pattern, "."))
	host = hostname(host)
	if suf, ok := strings.CutPrefix(pattern, "*."); ok {
		return host != suf && strings.HasSuffix(host, "."+suf)
	}
	return pattern != "" && pattern == host
}

// hostname lowercases host and drops a trailing :port (but not an IPv6 colon).
func hostname(host string) string {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if strings.HasPrefix(host, "[") { // [::1]:443
		if i := strings.LastIndex(host, "]"); i >= 0 {
			return host[:i+1]
		}
		return host
	}
	if i := strings.LastIndexByte(host, ':'); i >= 0 && !strings.ContainsRune(host[i+1:], ':') {
		if port := host[i+1:]; port != "" && !strings.ContainsFunc(port, func(r rune) bool { return r < '0' || r > '9' }) {
			return host[:i]
		}
	}
	return host
}
