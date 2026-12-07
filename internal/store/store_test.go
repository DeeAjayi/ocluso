package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnvMappingAndConflicts(t *testing.T) {
	gh := &Token{Name: "github-work", Env: []string{"GITHUB_TOKEN"}, CommandEnv: map[string][]string{"gh": {"GH_TOKEN"}}}
	if got := gh.EnvFor("tofu"); len(got) != 1 || got[0] != "GITHUB_TOKEN" {
		t.Fatalf("tofu: %v", got)
	}
	if got := gh.EnvFor("gh"); len(got) != 2 || got[1] != "GH_TOKEN" {
		t.Fatalf("gh: %v", got)
	}
	if gh.EnvSummary() != "GITHUB_TOKEN, GH_TOKEN (gh)" {
		t.Fatal(gh.EnvSummary())
	}
	f := &File{}
	f.Put(gh)
	if f.ByEnv("GH_TOKEN") != gh {
		t.Fatal("ByEnv should find per-command names")
	}
	if len(f.AllEnvNames()) != 2 {
		t.Fatal("AllEnvNames must include per-command names (the agent guard relies on it)")
	}
	// Same variable globally -> conflict; same variable for a different command -> fine.
	if err := f.Conflict(&Token{Name: "other", Env: []string{"GITHUB_TOKEN"}}); err == nil {
		t.Fatal("expected conflict on GITHUB_TOKEN")
	}
	if err := f.Conflict(&Token{Name: "other", Env: []string{"X"}, CommandEnv: map[string][]string{"gh": {"GH_TOKEN"}}}); err == nil {
		t.Fatal("expected conflict on GH_TOKEN for gh")
	}
	if err := f.Conflict(&Token{Name: "personal", Env: []string{"PERSONAL"}, CommandEnv: map[string][]string{"glab": {"GH_TOKEN"}}}); err != nil {
		t.Fatalf("GH_TOKEN for glab should not conflict with GH_TOKEN for gh: %v", err)
	}
}

func TestNoValueFieldPersisted(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tokens.json")
	Save(p, &File{Tokens: []*Token{{Name: "A", Env: []string{"A"}}}})
	b, _ := os.ReadFile(p)
	if strings.Contains(strings.ToLower(string(b)), `"value"`) {
		t.Fatal("metadata must not have a value field")
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Fatal("tokens.json must be 0600")
	}
}
