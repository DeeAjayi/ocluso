package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/DeeAjayi/ocluso/internal/config"
)

// The broker's own policy file can't widen what a key's settings allow.
func TestBrokerMay(t *testing.T) {
	t.Setenv("OCLUSO_HOME", t.TempDir())
	must := func(err error) {
		if err != nil {
			t.Helper()
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Dir(config.TokensFile()), 0o700))
	must(os.WriteFile(config.TokensFile(), []byte(`{"version":1,"tokens":[
		{"name":"OPEN","env":["OPEN"]},
		{"name":"MINE","env":["MINE"],"agent_denied":true},
		{"name":"CODEX","env":["CODEX"],"agent_denied":true,"agents_allowed":["codex"]},
		{"name":"GH","env":["GH"],"login":"gh"},
		{"name":"SHORT","env":["SHORT"],"short_lived":true}]}`), 0o600))
	a := &App{}
	for _, c := range []struct {
		actor, token string
		apart, ok    bool
	}{
		{"human", "OPEN", false, true}, {"claude-code", "OPEN", false, true},
		{"human", "MINE", false, true}, {"claude-code", "MINE", false, false}, {"unverified", "MINE", false, false},
		{"codex", "CODEX", false, true}, {"claude-code", "CODEX", false, false},
		{"human", "GH", false, false}, {"human", "SHORT", false, false}, {"human", "NONE", false, false},
		{"unverified", "ANY", true, true},
	} {
		if err := a.brokerMay(c.actor, c.token, c.apart, false); (err == nil) != c.ok {
			t.Errorf("%+v: %v", c, err)
		}
	}
}
