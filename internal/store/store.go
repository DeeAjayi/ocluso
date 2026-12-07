// Package store persists token METADATA (names, env var names, provider,
// dates, policy, last check result). It has no field that can hold a value
// by design: values live only in the keychain.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

// CustomCheck describes a user-defined validity check.
type CustomCheck struct {
	// Command runs via /bin/sh -c with the token (and With tokens) injected.
	// Exit status 0 means valid. Output is masked.
	Command string `json:"command,omitempty"`
	// URL is fetched with GET; 2xx = valid, 401/403 = invalid.
	URL string `json:"url,omitempty"`
	// Headers are "Name: template" where {{value}} is replaced at check time.
	Headers []string `json:"headers,omitempty"`
	// With lists other tokens to inject for Command (e.g. AWS key id + secret).
	With []string `json:"with,omitempty"`
}

// CheckResult is the outcome of the last validity check.
type CheckResult struct {
	At       time.Time `json:"at"`
	Status   string    `json:"status"` // valid | invalid | error | skipped
	Message  string    `json:"message,omitempty"`
	Identity string    `json:"identity,omitempty"` // e.g. GitHub login; never a value
	Scopes   []string  `json:"scopes,omitempty"`
	NoExpiry bool      `json:"no_expiry,omitempty"` // the provider says it never expires
}

// Token is one named credential's metadata.
type Token struct {
	Name string   `json:"name"`
	Env  []string `json:"env"` // env var names it is injected as (always)
	// CommandEnv adds names for specific commands, e.g. {"gh": ["GH_TOKEN"]}:
	// the same secret is $GITHUB_TOKEN for tofu but also $GH_TOKEN for gh.
	CommandEnv      map[string][]string `json:"command_env,omitempty"`
	Provider        string              `json:"provider,omitempty"`       // github|gitlab|openai|anthropic|gemini|jwt|custom
	APIURL          string              `json:"api_url,omitempty"`        // override (GHE, self-hosted GitLab)
	Commands        []string            `json:"commands,omitempty"`       // shimmed commands it is injected into
	Store           string              `json:"store,omitempty"`          // where the value lives: macos-keychain|secret-service|1password ("" = platform keychain)
	AWSProfile      string              `json:"aws_profile,omitempty"`    // no stored value: temporary credentials for this AWS profile
	From            string              `json:"from,omitempty"`           // value kept in another secret manager: the reference (Store is its scheme)
	Repo            string              `json:"repo,omitempty"`           // with From: the repository's file whose approval made this entry; "" = the user's own
	LastPrint       string              `json:"last_print,omitempty"`     // with From: fingerprint of the value when the user last added or re-checked it
	StandIn         bool                `json:"stand_in,omitempty"`       // commands never get the value, only a stand-in (see package standin)
	AgentDenied     bool                `json:"agent_denied,omitempty"`   // off-limits to every agent not in AgentsAllowed
	AgentsAllowed   []string            `json:"agents_allowed,omitempty"` // set together with AgentDenied, so an ocluso that predates it refuses too
	Note            string              `json:"note,omitempty"`
	CreatedAt       time.Time           `json:"created_at"`
	RotatedAt       *time.Time          `json:"rotated_at,omitempty"`
	ExpiresAt       *time.Time          `json:"expires_at,omitempty"`
	ExpirySource    string              `json:"expiry_source,omitempty"` // provider|jwt|manual
	RotateEveryDays int                 `json:"rotate_every_days,omitempty"`
	WarnDays        int                 `json:"warn_days,omitempty"`
	Check           *CustomCheck        `json:"check,omitempty"`
	LastCheck       *CheckResult        `json:"last_check,omitempty"`
	Replaced        []Replaced          `json:"replaced,omitempty"` // fingerprints of values rotated out
}

// AllowsAgent reports whether the named agent may use t. Agents are
// recognised by what they say about themselves, so this keeps well-behaved
// agents apart; it is not a security boundary.
func (t *Token) AllowsAgent(name string) bool {
	if len(t.AgentsAllowed) > 0 {
		return contains(t.AgentsAllowed, name)
	}
	return !t.AgentDenied
}

// AgentAccess describes who may use t ("" = every agent).
func (t *Token) AgentAccess() string {
	switch {
	case len(t.AgentsAllowed) > 0:
		return "agents: only " + strings.Join(t.AgentsAllowed, ", ")
	case t.AgentDenied:
		return "off-limits to agents"
	}
	return ""
}

var agentNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9:._-]{0,47}$`)

// ValidAgentName reports whether s can name an agent, e.g. claude-code or mcp:zed.
func ValidAgentName(s string) bool { return agentNameRe.MatchString(s) }

// AWSProfileStore is the Store of tokens that have no stored value.
const AWSProfileStore = "aws-profile"

// EnvFor returns the env var names t is injected as when running cmd
// (cmd "" = only the names that always apply).
func (t *Token) EnvFor(cmd string) []string {
	out := append([]string{}, t.Env...)
	if cmd != "" {
		for _, e := range t.CommandEnv[cmd] {
			if !contains(out, e) {
				out = append(out, e)
			}
		}
	}
	return out
}

// AllNames returns every env var name t can be injected as.
func (t *Token) AllNames() []string {
	out := append([]string{}, t.Env...)
	for _, cmd := range sortedKeys(t.CommandEnv) {
		for _, e := range t.CommandEnv[cmd] {
			if !contains(out, e) {
				out = append(out, e)
			}
		}
	}
	return out
}

// EnvSummary renders e.g. "GITHUB_TOKEN, GH_TOKEN (gh)".
func (t *Token) EnvSummary() string {
	parts := append([]string{}, t.Env...)
	for _, cmd := range sortedKeys(t.CommandEnv) {
		for _, e := range t.CommandEnv[cmd] {
			parts = append(parts, e+" ("+cmd+")")
		}
	}
	return strings.Join(parts, ", ")
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func overlaps(a, b []string) bool {
	for _, x := range a {
		if contains(b, x) {
			return true
		}
	}
	return false
}

func sortedKeys(m map[string][]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Conflict reports another token that would be injected under the same env
// var name as t for some command (two values for one variable).
func (f *File) Conflict(t *Token) error {
	for _, o := range f.Tokens {
		if o.Name == t.Name {
			continue
		}
		// AWS profiles all use the same variables, so they, and a stored AWS
		// key, only conflict when one command would get both.
		if t.AWSProfile != "" || o.AWSProfile != "" {
			for _, c := range t.Commands {
				if contains(o.Commands, c) && overlaps(t.AllNames(), o.AllNames()) {
					return fmt.Errorf("%s already gets its AWS credentials from token %s", c, o.Name)
				}
			}
			continue
		}
		for _, e := range t.Env {
			if contains(o.AllNames(), e) {
				return fmt.Errorf("$%s is already used by token %s", e, o.Name)
			}
		}
		for cmd, envs := range t.CommandEnv {
			for _, e := range envs {
				if contains(o.EnvFor(cmd), e) {
					return fmt.Errorf("$%s for %s is already used by token %s", e, cmd, o.Name)
				}
			}
		}
	}
	return nil
}

// LastRotated is when the value was last set (rotation, else creation).
func (t *Token) LastRotated() time.Time {
	if t.RotatedAt != nil {
		return *t.RotatedAt
	}
	return t.CreatedAt
}

// Settings are global preferences.
type Settings struct {
	WarnDays   int      `json:"warn_days,omitempty"`   // default 14
	ExtraShims []string `json:"extra_shims,omitempty"` // shim these even if no token binds them
	Backend    string   `json:"backend,omitempty"`     // store for NEW tokens ("" = platform keychain)
	OPVault    string   `json:"op_vault,omitempty"`    // 1Password vault ("" = op's default)
	// Repos: folder -> usual token or variable -> token to use there instead.
	Repos    map[string]map[string]string `json:"repos,omitempty"`
	MCP      []MCPLaunch                  `json:"mcp,omitempty"`       // servers `mcp-run` may start
	PrintKey string                       `json:"print_key,omitempty"` // random key for the fingerprints of replaced values
	// CommitHooks: git hooks that run `ocluso commit-check` -> the folder they belong to.
	CommitHooks map[string]string `json:"commit_hooks,omitempty"`
}

// MCPLaunch is an approved MCP server start, with {{ocluso:NAME}} in place of keys.
type MCPLaunch struct {
	Argv []string          `json:"argv"`
	Env  map[string]string `json:"env,omitempty"` // only variables that hold a placeholder
}

// File is the on-disk document.
type File struct {
	Version  int      `json:"version"`
	Settings Settings `json:"settings"`
	Tokens   []*Token `json:"tokens"`
}

// DefaultWarnDays is used when neither token nor settings specify one.
const DefaultWarnDays = 14

// EffectiveWarnDays returns the warning window for t.
func (f *File) EffectiveWarnDays(t *Token) int {
	if t.WarnDays > 0 {
		return t.WarnDays
	}
	if f.Settings.WarnDays > 0 {
		return f.Settings.WarnDays
	}
	return DefaultWarnDays
}

// Get returns the token named name (case-sensitive) or nil.
func (f *File) Get(name string) *Token {
	for _, t := range f.Tokens {
		if t.Name == name {
			return t
		}
	}
	return nil
}

// Remove deletes the named token's metadata.
func (f *File) Remove(name string) bool {
	for i, t := range f.Tokens {
		if t.Name == name {
			f.Tokens = append(f.Tokens[:i], f.Tokens[i+1:]...)
			return true
		}
	}
	return false
}

// Put inserts or replaces t and keeps tokens sorted by name.
func (f *File) Put(t *Token) {
	for i, x := range f.Tokens {
		if x.Name == t.Name {
			f.Tokens[i] = t
			return
		}
	}
	f.Tokens = append(f.Tokens, t)
	sort.Slice(f.Tokens, func(i, j int) bool { return f.Tokens[i].Name < f.Tokens[j].Name })
}

// ByEnv finds the token injected as env var name.
func (f *File) ByEnv(env string) *Token {
	for _, t := range f.Tokens {
		if t.AWSProfile == "" && contains(t.AllNames(), env) {
			return t
		}
	}
	return nil
}

// AllEnvNames lists every env var name tokens are injected as.
func (f *File) AllEnvNames() []string {
	var out []string
	for _, t := range f.Tokens {
		out = append(out, t.AllNames()...)
	}
	return out
}

// Commands returns every command bound by at least one token, plus extras.
func (f *File) Commands() []string {
	set := map[string]bool{}
	for _, t := range f.Tokens {
		for _, c := range t.Commands {
			set[c] = true
		}
	}
	for _, c := range f.Settings.ExtraShims {
		set[c] = true
	}
	out := make([]string, 0, len(set))
	for c := range set {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

var envRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
var cmdRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.+\-]*$`)

// ValidEnvName reports whether s is a usable environment variable name.
func ValidEnvName(s string) bool { return envRe.MatchString(s) }

// ValidCommandName reports whether s is a safe shim name.
func ValidCommandName(s string) bool { return cmdRe.MatchString(s) && len(s) < 64 }

// DefaultEnvName derives an env var name from a token name.
func DefaultEnvName(name string) string {
	up := strings.ToUpper(regexp.MustCompile(`[^A-Za-z0-9_]`).ReplaceAllString(name, "_"))
	if up == "" || (up[0] >= '0' && up[0] <= '9') {
		up = "T_" + up
	}
	return up
}

// Load reads the metadata file (a missing file is an empty store).
func Load(path string) (*File, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &File{Version: 1}, nil
	}
	if err != nil {
		return nil, err
	}
	var f File
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if f.Version == 0 {
		f.Version = 1
	}
	return &f, nil
}

// Save writes atomically with 0600 permissions.
func Save(path string, f *File) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tokens-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Update loads, applies fn and saves under an exclusive file lock, so the
// CLI, the GUI and background checks don't clobber each other.
func Update(path string, fn func(*File) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	lf, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
	f, err := Load(path)
	if err != nil {
		return err
	}
	if err := fn(f); err != nil {
		return err
	}
	return Save(path, f)
}
