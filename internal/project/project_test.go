package project

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseAndFind(t *testing.T) {
	root := t.TempDir()
	content := `# names only
tokens = ["GITHUB_TOKEN", 'OPENAI_API_KEY']  # trailing comment
commands = ["tofu"]

[env]
GH_TOKEN = "GITHUB_TOKEN"
`
	os.WriteFile(filepath.Join(root, FileName), []byte(content), 0o644)
	sub := filepath.Join(root, "modules", "net")
	os.MkdirAll(sub, 0o755)
	p, err := Find(sub)
	if err != nil || p == nil {
		t.Fatalf("find: %v", err)
	}
	if len(p.Tokens) != 2 || p.Tokens[1] != "OPENAI_API_KEY" || p.Env["GH_TOKEN"] != "GITHUB_TOKEN" {
		t.Fatalf("got %+v", p)
	}
	if !p.AppliesTo("tofu") || p.AppliesTo("gh") {
		t.Fatal("AppliesTo")
	}
	if p, _ := Find(t.TempDir()); p != nil {
		t.Fatal("found a project where none exists")
	}
}

func TestRenderRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	os.WriteFile(path, []byte(Render([]string{"A", "B"}, nil)), 0o644)
	p, err := Load(path)
	if err != nil || len(p.Tokens) != 2 || len(p.Commands) != 0 {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestRejectsValuesAndUnknownKeys(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	os.WriteFile(path, []byte("GITHUB_TOKEN = \"ghp_xxx\"\n"), 0o644)
	if _, err := Load(path); err == nil {
		t.Fatal("unknown top-level keys (like pasted values) must be rejected")
	}
}
