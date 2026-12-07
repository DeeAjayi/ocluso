// Package audit records who used which token, when, and for what - never
// the value itself.
//
// Entries are JSON lines appended to ~/.config/ocluso/audit.log (0600,
// rotated at 10 MB to audit.log.1) and mirrored to the system log (macOS
// unified log / syslog) as a second copy that a process running as you can
// add to but not quietly rewrite:
//
//	log show --last 1d --predicate 'eventMessage CONTAINS "ocluso"'
package audit

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/syslog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/DeeAjayi/ocluso/internal/redact"
)

// Entry is one audit record.
type Entry struct {
	Time       time.Time `json:"time"`
	ID         string    `json:"id,omitempty"`     // links an "access" to its "end"
	Event      string    `json:"event"`            // access | end | denied | check | copy | add | rotate | edit | remove | setup | teardown
	Actor      string    `json:"actor"`            // "human" or the agent's name (claude-code, codex, cursor, mcp-client…)
	Client     string    `json:"client,omitempty"` // what an MCP client calls itself, e.g. "Zed 1.2"
	Via        string    `json:"via,omitempty"`    // run | shim | mcp | check | cli | gui | hook
	Tokens     []string  `json:"tokens,omitempty"` // token NAMES
	Command    string    `json:"command,omitempty"`
	Cwd        string    `json:"cwd,omitempty"`
	PID        int       `json:"pid,omitempty"`
	Parent     string    `json:"parent,omitempty"` // parent process name and pid, e.g. "zsh[123]"
	Result     string    `json:"result,omitempty"` // exit code, check status, guard rule…
	DurationMS int64     `json:"duration_ms,omitempty"`
	Hidden     int64     `json:"hidden,omitempty"` // how often a value was masked in the output
}

// MaxSize triggers rotation.
const MaxSize = 10 << 20

var path string

// SetPath sets the log file location (done once by the CLI).
func SetPath(p string) { path = p }

// Path returns the log file location.
func Path() string { return path }

// NewID returns a short random id.
func NewID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}

var (
	shapes    = regexp.MustCompile(`(ghp_|github_pat_|gho_|ghs_|glpat-|sk-ant-|sk-proj-|sk-|xox[abpr]-|xoxe\.|AKIA|ASIA|AIza|eyJ|npm_|hf_|gsk_|xai-|r8_|figd_|ntn_|lin_api_|sbp_|napi_|nfp_|vcp_|cf[au]t_|do[op]_v1_|HRKU-|rnd_|pul-|bkua_|CCIPAT_|PMAK-|sntry[us]_|[sr]k_(?:live|test)_|SG\.)[A-Za-z0-9_.\-]{8,}`)
	authLike  = regexp.MustCompile(`(?i)((authorization|x-api-key|private-token|api[-_]?key|token|password|secret)\s*[:=]\s*(bearer\s+|basic\s+)?)("[^"]*"|'[^']*'|[^\s'"]+)`)
	maxCmdLen = 400
)

// MaskCommand removes known values and anything shaped like a credential.
func MaskCommand(cmd string, secrets []redact.Secret) string {
	if len(secrets) > 0 {
		cmd = redact.String(cmd, secrets)
	}
	cmd = shapes.ReplaceAllString(cmd, "[REDACTED]")
	cmd = authLike.ReplaceAllStringFunc(cmd, func(m string) string {
		sub := authLike.FindStringSubmatch(m)
		v := strings.Trim(sub[4], `"'`)
		if strings.HasPrefix(v, "$") || strings.HasPrefix(v, "[REDACTED") || len(v) < 6 {
			return m
		}
		return sub[1] + "[REDACTED]"
	})
	if len(cmd) > maxCmdLen {
		cmd = cmd[:maxCmdLen] + "…"
	}
	return cmd
}

// Log appends e. Failures are silent: auditing must never break a command.
func Log(e Entry, secrets ...redact.Secret) {
	if path == "" {
		return
	}
	if e.Time.IsZero() {
		e.Time = time.Now().UTC()
	}
	if e.PID == 0 {
		e.PID = os.Getpid()
	}
	if e.Parent == "" {
		e.Parent = parentDesc()
	}
	if e.Cwd == "" {
		e.Cwd, _ = os.Getwd()
	}
	e.Command = MaskCommand(e.Command, secrets)
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	b = append(b, '\n')
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	if fi, err := os.Stat(path); err == nil && fi.Size() > MaxSize {
		_ = os.Rename(path, path+".1")
	}
	// O_APPEND writes below PIPE_BUF are atomic, so concurrent ocluso
	// processes don't interleave lines.
	if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		f.Write(b)
		f.Close()
	}
	mirror(b)
}

func mirror(b []byte) {
	if os.Getenv("OCLUSO_NO_SYSLOG") != "" {
		return
	}
	w, err := syslog.New(syslog.LOG_NOTICE|syslog.LOG_AUTH, "ocluso")
	if err != nil {
		return
	}
	defer w.Close()
	w.Notice("ocluso audit " + strings.TrimSpace(string(b)))
}

// Filter selects entries for Read.
type Filter struct {
	Since     time.Time
	Token     string
	AgentOnly bool
	Event     string
	Limit     int // newest N; 0 = all
}

func (f Filter) match(e Entry) bool {
	if !f.Since.IsZero() && e.Time.Before(f.Since) {
		return false
	}
	if f.AgentOnly && (e.Actor == "" || e.Actor == "human") {
		return false
	}
	if f.Event != "" && e.Event != f.Event {
		return false
	}
	if f.Token != "" {
		found := false
		for _, t := range e.Tokens {
			found = found || t == f.Token
		}
		if !found {
			return false
		}
	}
	return true
}

// Each calls fn for every entry, oldest first (rotated file included). Lines
// that are damaged or absurdly long are skipped.
func Each(fn func(Entry)) error {
	// The current file is opened first: if the log rotates in between, the
	// older name then leads to the same file, which must not count twice.
	cur, err := os.Open(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	old, err := os.Open(path + ".1")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		old = nil // the newer half is still worth having
	}
	if cur != nil && old != nil {
		a, _ := cur.Stat()
		if b, _ := old.Stat(); os.SameFile(a, b) {
			old.Close()
			old = nil
		}
	}
	for _, fh := range []*os.File{old, cur} {
		if fh == nil {
			continue
		}
		defer fh.Close()
		r := bufio.NewReaderSize(fh, 256<<10)
		for long := false; ; {
			line, err := r.ReadSlice('\n')
			var e Entry
			if err == nil && !long && json.Unmarshal(line, &e) == nil {
				fn(e)
			}
			long = errors.Is(err, bufio.ErrBufferFull)
			if err != nil && !long { // the end; a last line without a newline is still being written
				break
			}
		}
	}
	return nil
}

// Read returns matching entries, oldest first (rotated file included).
func Read(f Filter) ([]Entry, error) {
	var out []Entry
	for _, p := range []string{path + ".1", path} {
		fh, err := os.Open(p)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 64*1024), 1<<20)
		for sc.Scan() {
			var e Entry
			if json.Unmarshal(sc.Bytes(), &e) == nil && f.match(e) {
				out = append(out, e)
			}
		}
		fh.Close()
	}
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[len(out)-f.Limit:]
	}
	return out, nil
}
