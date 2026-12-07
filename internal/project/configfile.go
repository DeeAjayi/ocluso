package project

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"sort"
	"time"
)

// Any other config file can ask for keys too, in two ways:
//
//   - it holds references (password: ocluso://DB_PASSWORD), filled in when the
//     user runs `ocluso run --file`;
//   - its program fills in a variable by itself (${NPM_TOKEN} in .npmrc), and
//     ocluso sets that variable for this program in this folder.
//
// Both are requests, approved like an env file: for this path, in this
// directory, and for exactly these places and tokens.

// ConfigFile is the request a config file makes.
type ConfigFile struct {
	Path string
	Refs map[string]string // place -> token name
	Env  map[string]string // variable -> token name
	// Uses are the lines that mention those variables. They say where the key
	// goes (the registry's address, say), so they are part of the approval.
	Uses []string
	// Commands get the variables.
	Commands []string
}

// FileGrant is an approved ConfigFile.
type FileGrant struct {
	Digest    string            `json:"digest"`
	TrustedAt time.Time         `json:"trusted_at"`
	DirID     string            `json:"dir_id"`
	Refs      map[string]string `json:"refs,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	Commands  []string          `json:"commands,omitempty"`
}

// Names returns the tokens asked for.
func (c *ConfigFile) Names() []string {
	out := []string{}
	for _, m := range []map[string]string{c.Refs, c.Env} {
		for _, t := range m {
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return dedupe(out)
}

// Names returns the tokens approved.
func (g FileGrant) Names() []string { return (&ConfigFile{Refs: g.Refs, Env: g.Env}).Names() }

// Key is the trust-store key of the file.
func (c *ConfigFile) Key() string { return trustKey(c.Path) }

// Digest identifies the request.
func (c *ConfigFile) Digest() string {
	uses := append([]string{}, c.Uses...)
	sort.Strings(uses)
	commands := append([]string{}, c.Commands...)
	sort.Strings(commands)
	b, _ := json.Marshal(struct { // a map's keys are written in order
		ConfigRefs, Env map[string]string
		Uses, Commands  []string
	}{copyMap(c.Refs), copyMap(c.Env), dedupe(uses), dedupe(commands)})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func copyMap(m map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

// FileState reports whether c is approved as it stands now.
func (t *Trust) FileState(c *ConfigFile) string {
	g, ok := t.Files[c.Key()]
	switch {
	case !ok:
		return TrustNone
	case g.DirID == "" || g.DirID != dirID(c.Path):
		return TrustReplaced
	case g.Digest != c.Digest():
		return TrustChanged
	}
	return TrustOK
}

// AllowFile records an approval of c as it stands now.
func (t *Trust) AllowFile(c *ConfigFile, now time.Time) {
	if t.Files == nil {
		t.Files = map[string]FileGrant{}
	}
	t.Files[c.Key()] = FileGrant{Digest: c.Digest(), TrustedAt: now.UTC(), DirID: dirID(c.Path),
		Refs: copyMap(c.Refs), Env: copyMap(c.Env), Commands: append([]string{}, c.Commands...)}
}

func (t *Trust) filesIn(dir string) []string {
	var out []string
	for k := range t.Files {
		if filepath.Dir(k) == dir && t.EnvFiles[k].Digest == "" {
			out = append(out, k)
		}
	}
	return out
}

func (t *Trust) revokeFile(key string) bool {
	_, ok := t.Files[key]
	delete(t.Files, key)
	return ok
}
