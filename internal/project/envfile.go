package project

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"regexp"
	"sort"
	"time"
)

// A .env file that refers to keys (API_KEY=ocluso://API_KEY) is a request
// like .ocluso.toml, approved the same way: for this path, in this directory,
// and for exactly these variable -> token pairs. The rest of the file can
// change freely.

var unsafeVarRe = regexp.MustCompile(`(?i)^(?:PATH|HOME|SHELL|USER|IFS|ENV|PWD|TMPDIR|ZDOTDIR|CDPATH|SHELLOPTS|BASHOPTS|PS4|PROMPT_COMMAND|EDITOR|VISUAL|PAGER|BROWSER` +
	`|BASH_ENV|BASH_FUNC_.*|LD_.*|DYLD_.*|GCONV_PATH` +
	`|NODE_OPTIONS|NODE_PATH|NODE_EXTRA_CA_CERTS|PYTHON(?:PATH|HOME|STARTUP|INSPECT|WARNINGS|BREAKPOINT|USERBASE)|PERL5(?:OPT|LIB|DB)|PERLLIB|RUBY(?:OPT|LIB)|GEM_(?:HOME|PATH)` +
	`|JAVA_TOOL_OPTIONS|_JAVA_OPTIONS|JDK_JAVA_OPTIONS|CLASSPATH` +
	`|GIT_(?:SSH|SSH_COMMAND|ASKPASS|EXEC_PATH|DIR|WORK_TREE|INDEX_FILE|CONFIG.*|PAGER|EDITOR|SEQUENCE_EDITOR|EXTERNAL_DIFF|PROXY_COMMAND|TEMPLATE_DIR)|SSH_ASKPASS|SSH_AUTH_SOCK` +
	`|OCLUSO_.*|CLAUDECODE|CLAUDE_CODE_ENTRYPOINT|CODEX_(?:SANDBOX.*|CI|THREAD_ID|MANAGED_BY_NPM)|CURSOR_AGENT|GEMINI_CLI|AIDER_MODEL|OPENCODE|AMP_AGENT|GOOSE_TERMINAL)$`)

// UnsafeVar reports variables that decide which programs or code run, or who
// ocluso thinks is running it. A repository's file may not fill them.
func UnsafeVar(name string) bool { return unsafeVarRe.MatchString(name) }

// EnvFile is the request an env file makes.
type EnvFile struct {
	Path string
	Refs map[string]string // variable -> token name, or its address
}

// Names returns the tokens referred to. One given by its address goes by the
// name of its variable.
func (e *EnvFile) Names() []string {
	out := []string{}
	for v, t := range e.Refs {
		if IsAddress(t) {
			t = v
		}
		out = append(out, t)
	}
	sort.Strings(out)
	return dedupe(out)
}

// Key is the trust-store key of the file.
func (e *EnvFile) Key() string { return trustKey(e.Path) }

// Digest identifies the variable -> token pairs.
func (e *EnvFile) Digest() string {
	pairs := make([][2]string, 0, len(e.Refs))
	for k, v := range e.Refs {
		pairs = append(pairs, [2]string{k, v})
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i][0] < pairs[j][0] })
	b, _ := json.Marshal(struct{ EnvFile [][2]string }{pairs})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// EnvState reports whether e is approved as it stands now.
func (t *Trust) EnvState(e *EnvFile) string {
	g, ok := t.EnvFiles[e.Key()]
	switch {
	case !ok:
		return TrustNone
	case g.DirID == "" || g.DirID != dirID(e.Path):
		return TrustReplaced
	case g.Digest != e.Digest():
		return TrustChanged
	}
	return TrustOK
}

// AllowEnv records an approval of e as it stands now. uses maps variables to
// the user's own tokens, for references that don't name one.
func (t *Trust) AllowEnv(e *EnvFile, uses map[string]string, now time.Time) {
	if t.EnvFiles == nil {
		t.EnvFiles = map[string]Grant{}
	}
	t.EnvFiles[e.Key()] = Grant{Digest: e.Digest(), TrustedAt: now.UTC(), DirID: dirID(e.Path), Tokens: e.Names(), Refs: clone(e.Refs), Uses: clone(uses)}
}

// EnvFilesIn returns the approved env files directly in dir, which may be gone.
func (t *Trust) EnvFilesIn(dir string) []string {
	want := filepath.Dir(trustKey(filepath.Join(dir, ".env")))
	var out []string
	for k := range t.EnvFiles {
		if filepath.Dir(k) == want {
			out = append(out, k)
		}
	}
	out = append(out, t.filesIn(want)...)
	sort.Strings(out)
	return out
}

// RevokeEnv removes the approval for the env file at path.
func (t *Trust) RevokeEnv(path string) bool {
	k := trustKey(path)
	_, ok := t.EnvFiles[k]
	delete(t.EnvFiles, k)
	return t.revokeFile(k) || ok
}
