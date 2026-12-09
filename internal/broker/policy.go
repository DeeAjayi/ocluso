package broker

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/textproto"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/DeeAjayi/ocluso/internal/keyring"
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
	// subdomain but not the apex. An entry without a port means port 443
	// only; "host:8443" allows exactly that port. This is the protection that
	// stops an approved token from being sent to an attacker's host, or to
	// another service on an allowed one.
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

// header is the request header this policy's value goes in, in the spelling
// net/http uses (the gateway looks it up by that spelling).
func (tp TokenPolicy) header() string {
	if tp.Scheme == HeaderScheme && tp.Header != "" {
		return textproto.CanonicalMIMEHeaderKey(tp.Header)
	}
	return "Authorization"
}

// scheme is what the gateway really does with the value: Authorization always
// carries "Bearer <value>", any other header the value alone.
func (tp TokenPolicy) scheme() Scheme {
	if tp.header() == "Authorization" {
		return Bearer
	}
	return HeaderScheme
}

// Policy maps token names to what they may do through the broker.
type Policy struct {
	Tokens map[string]TokenPolicy `json:"tokens"`
}

// Load reads a policy file. A missing file is an empty policy, not an error.
// A field the broker does not know is an error: a limit someone wrote down
// and the broker ignored would be a limit that isn't there.
func Load(path string) (*Policy, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &Policy{Tokens: map[string]TokenPolicy{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var p Policy
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("broker policy %s: %w", path, err)
	}
	if p.Tokens == nil {
		p.Tokens = map[string]TokenPolicy{}
	}
	if err := p.validate(); err != nil {
		return nil, fmt.Errorf("broker policy %s: %w", path, err)
	}
	return &p, nil
}

// notForKeys are headers the gateway or net/http own; a key can't go in them.
var notForKeys = map[string]bool{"Host": true, "Content-Length": true, "Transfer-Encoding": true, "Connection": true,
	"Upgrade": true, "Origin": true, "Sec-Fetch-Site": true, "Accept-Encoding": true, "Te": true, "Trailer": true}

var headerNameRe = regexp.MustCompile(`^[A-Za-z0-9!#$%&'*+.^_|~-]+$`)

// validate refuses a policy that would not do what it says.
func (p *Policy) validate() error {
	for name, tp := range p.Tokens {
		if err := keyring.ValidateName(name); err != nil {
			return fmt.Errorf("token %q: %w", name, err)
		}
		for _, h := range tp.Hosts {
			if !validPattern(h) {
				return fmt.Errorf("token %q: host %q must be a hostname like api.github.com or *.example.com, with an optional :port", name, h)
			}
		}
		switch tp.Scheme {
		case "", Bearer:
			if tp.Header != "" {
				return fmt.Errorf(`token %q: "header" needs "scheme": "header"`, name)
			}
		case HeaderScheme:
			h := textproto.CanonicalMIMEHeaderKey(tp.Header)
			switch {
			case !headerNameRe.MatchString(tp.Header):
				return fmt.Errorf(`token %q: "scheme": "header" needs a header name in "header"`, name)
			case h == "Authorization":
				return fmt.Errorf(`token %q: Authorization is sent as "Bearer <value>"; use "scheme": "bearer"`, name)
			case notForKeys[h]:
				return fmt.Errorf("token %q: a key can't be sent in the %s header", name, h)
			}
		default:
			return fmt.Errorf(`token %q: unknown scheme %q (bearer or header)`, name, tp.Scheme)
		}
		if strings.ContainsFunc(tp.GitUser, func(r rune) bool { return r <= ' ' || r > '~' || r == ':' }) {
			return fmt.Errorf("token %q: git_user can't contain spaces or a colon", name)
		}
	}
	return nil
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

// httpsPort is what a host or an allowlist entry without a port means.
const httpsPort = "443"

// hostMatch matches an allowlist entry against a host, case-insensitively.
// "*.example.com" matches a subdomain (at any depth) but not the apex; any
// other entry matches only itself. The port must match too: an entry without
// one allows only 443, so an allowed host does not also allow every other
// service that happens to run on it.
func hostMatch(pattern, host string) bool {
	pn, pp, wild, ok := splitPattern(pattern)
	if !ok {
		return false
	}
	hn, hp, ok := splitHost(host)
	if !ok {
		return false
	}
	if pp == "" {
		pp = httpsPort
	}
	if hp == "" {
		hp = httpsPort
	}
	if pp != hp {
		return false
	}
	if wild {
		return strings.HasSuffix(hn, "."+pn)
	}
	return pn == hn
}

// validPattern reports whether an allowlist entry can ever match.
func validPattern(pattern string) bool {
	_, _, _, ok := splitPattern(pattern)
	return ok
}

func splitPattern(pattern string) (name, port string, wild, ok bool) {
	pattern = strings.TrimSpace(pattern)
	if rest, cut := strings.CutPrefix(pattern, "*."); cut {
		wild, pattern = true, rest
	}
	name, port, ok = splitHost(pattern)
	if wild && strings.HasPrefix(name, "[") { // no subdomains of an address
		ok = false
	}
	return name, port, wild, ok
}

var (
	hostRe = regexp.MustCompile(`^(?:[a-z0-9_](?:[a-z0-9_-]*[a-z0-9_])?\.)*[a-z0-9_](?:[a-z0-9_-]*[a-z0-9_])?$`)
	ip6Re  = regexp.MustCompile(`^\[[0-9a-f:.]+\]$`)
	portRe = regexp.MustCompile(`^:[0-9]{1,5}$`)
)

// splitHost takes "name", "name:port" or "[v6]:port" apart, lowercased and
// without a trailing dot. Anything else is refused rather than guessed at:
// the result decides where a key is sent.
func splitHost(s string) (name, port string, ok bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	rest := ""
	if strings.HasPrefix(s, "[") {
		i := strings.IndexByte(s, ']')
		if i < 0 {
			return "", "", false
		}
		name, rest = s[:i+1], s[i+1:]
		if !ip6Re.MatchString(name) {
			return "", "", false
		}
	} else {
		name = s
		if i := strings.IndexByte(s, ':'); i >= 0 {
			name, rest = s[:i], s[i:]
		}
		name = strings.TrimSuffix(name, ".")
		if len(name) > 253 || !hostRe.MatchString(name) {
			return "", "", false
		}
	}
	if rest != "" {
		if !portRe.MatchString(rest) {
			return "", "", false
		}
		n, _ := strconv.Atoi(rest[1:])
		if n < 1 || n > 65535 {
			return "", "", false
		}
		port = strconv.Itoa(n)
	}
	return name, port, true
}
