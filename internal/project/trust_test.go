package project

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeDecl(t *testing.T, dir, content string) *Project {
	t.Helper()
	p := filepath.Join(dir, FileName)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	proj, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return proj
}

func TestDigestCoversWhatIsRequestedOnly(t *testing.T) {
	dir := t.TempDir()
	base := writeDecl(t, dir, "tokens = [\"A\", \"B\"]\ncommands = [\"tofu\", \"gh\"]\n[env]\nX = \"A\"\n").Digest()
	same := []string{
		"# a comment\ntokens = ['B', \"A\"]   # reordered\ncommands = [\"gh\", \"tofu\"]\n\n[env]\nX = \"A\"\n",
		"tokens = [\"A\", \"B\", \"A\"]\ncommands = [\"tofu\", \"gh\"]\n[env]\nX = \"A\"\n",
	}
	for _, c := range same {
		if d := writeDecl(t, dir, c).Digest(); d != base {
			t.Errorf("digest changed for an equivalent file:\n%s", c)
		}
	}
	different := []string{
		"tokens = [\"A\", \"B\", \"C\"]\ncommands = [\"tofu\", \"gh\"]\n[env]\nX = \"A\"\n", // another token
		"tokens = [\"A\", \"B\"]\n[env]\nX = \"A\"\n",                                       // every command instead of two
		"tokens = [\"A\", \"B\"]\ncommands = [\"tofu\", \"gh\", \"make\"]\n[env]\nX = \"A\"\n",
		"tokens = [\"A\", \"B\"]\ncommands = [\"tofu\", \"gh\"]\n[env]\nX = \"B\"\n", // alias retargeted
		"tokens = [\"A\", \"B\"]\ncommands = [\"tofu\", \"gh\"]\n[env]\nX = \"A\"\nY = \"B\"\n",
		"tokens = [\"A\", \"B\"]\ncommands = [\"tofu\", \"gh\"]\n",
	}
	for _, c := range different {
		if d := writeDecl(t, dir, c).Digest(); d == base {
			t.Errorf("digest did not change:\n%s", c)
		}
	}
	// Fields must not bleed into each other.
	a := writeDecl(t, dir, "tokens = [\"A\", \"B\"]\n").Digest()
	b := writeDecl(t, dir, "tokens = [\"A\"]\ncommands = [\"B\"]\n").Digest()
	if a == b {
		t.Error("a token and a command with the same name produce the same digest")
	}
}

func TestTrustLifecycle(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	os.MkdirAll(repo, 0o755)
	storePath := filepath.Join(root, "cfg", "trusted-projects.json")
	proj := writeDecl(t, repo, "tokens = [\"A\"]\n")

	tr, err := LoadTrust(storePath)
	if err != nil {
		t.Fatalf("a missing store must be empty, not an error: %v", err)
	}
	if s := tr.State(proj); s != TrustNone {
		t.Fatalf("new file: %s", s)
	}
	tr.Allow(proj, time.Now())
	if err := tr.Save(); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(storePath); fi == nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("store must be private: %v", fi)
	}

	tr, _ = LoadTrust(storePath)
	if s := tr.State(proj); s != TrustOK {
		t.Fatalf("after allow + reload: %s", s)
	}
	// The same file reached through a symlinked directory is the same approval.
	link := filepath.Join(root, "link")
	if err := os.Symlink(repo, link); err == nil {
		viaLink, _ := Load(filepath.Join(link, FileName))
		if s := tr.State(viaLink); s != TrustOK {
			t.Errorf("via symlink: %s", s)
		}
	}
	// A comment does not need a new approval; a new token does.
	if s := tr.State(writeDecl(t, repo, "# note\ntokens = [\"A\"]\n")); s != TrustOK {
		t.Errorf("comment-only change: %s", s)
	}
	if s := tr.State(writeDecl(t, repo, "tokens = [\"A\", \"PROD_KEY\"]\n")); s != TrustChanged {
		t.Errorf("file asking for more: %s", s)
	}
	// An identical file somewhere else is not covered.
	other := filepath.Join(root, "other")
	os.MkdirAll(other, 0o755)
	if s := tr.State(writeDecl(t, other, "tokens = [\"A\"]\n")); s != TrustNone {
		t.Errorf("same content at another path: %s", s)
	}

	if !tr.Revoke(filepath.Join(repo, FileName)) || tr.Revoke(filepath.Join(repo, FileName)) {
		t.Error("revoke should succeed once")
	}
	if s := tr.State(proj); s != TrustNone {
		t.Errorf("after revoke: %s", s)
	}
}

func TestCorruptTrustStoreTrustsNothing(t *testing.T) {
	root := t.TempDir()
	proj := writeDecl(t, root, "tokens = [\"A\"]\n")
	storePath := filepath.Join(root, "trusted-projects.json")
	os.WriteFile(storePath, []byte(`{"projects": {"`+proj.Key()+`": {"digest": "`+proj.Digest()+`"}`), 0o600) // truncated
	tr, err := LoadTrust(storePath)
	if err == nil {
		t.Fatal("corrupt store must be reported")
	}
	if s := tr.State(proj); s != TrustNone {
		t.Fatalf("corrupt store granted trust: %s", s)
	}
}

func TestAliasTableCannotCollide(t *testing.T) {
	a := &Project{Env: map[string]string{"GH": "X_GITHUB_TOKEN"}}
	b := &Project{Env: map[string]string{"GH_X": "GITHUB_TOKEN"}}
	c := &Project{Env: map[string]string{"GH": "X", "Y": "Z"}}
	d := &Project{Env: map[string]string{"GH": "Z", "Y": "X"}}
	if a.Digest() == b.Digest() || c.Digest() == d.Digest() {
		t.Fatal("different alias tables share a digest")
	}
	// The strings that made the old encoding ambiguous are not names at all.
	for _, p := range []*Project{
		{Env: map[string]string{"GH=X": "GITHUB_TOKEN"}},
		{Env: map[string]string{"GH": "X=GITHUB_TOKEN"}},
		{Tokens: []string{"has space"}},
		{Tokens: []string{"\x1b[31m"}},
		{Commands: []string{"sh -c x"}},
		{Commands: []string{"../bin/x"}},
	} {
		if p.Validate() == nil {
			t.Errorf("accepted %+v", p)
		}
	}
	ok := &Project{Tokens: []string{"GITHUB_TOKEN", "github-work", "a.b"}, Commands: []string{"tofu", "docker-compose", "python3.12", "g++"}, Env: map[string]string{"GH_TOKEN": "github-work"}}
	if err := ok.Validate(); err != nil {
		t.Errorf("rejected ordinary names: %v", err)
	}
}

func TestSymlinkedDeclarationIsRefused(t *testing.T) {
	root := t.TempDir()
	real, fake := filepath.Join(root, "real"), filepath.Join(root, "fake")
	os.MkdirAll(real, 0o755)
	os.MkdirAll(fake, 0o755)
	proj := writeDecl(t, real, "tokens = [\"A\"]\n")
	if err := os.Symlink(proj.Path, filepath.Join(fake, FileName)); err != nil {
		t.Skip(err)
	}
	if p, err := Find(fake); err == nil {
		t.Fatalf("a symlinked declaration was loaded: %+v", p)
	}
	// Even a caller that built the Project by hand gets a key of its own.
	if k := (&Project{Path: filepath.Join(fake, FileName)}).Key(); k == proj.Key() {
		t.Fatalf("a symlink shares its target's key: %s", k)
	}
}

func TestApprovalDoesNotOutliveItsDirectory(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	os.MkdirAll(repo, 0o755)
	tr, _ := LoadTrust(filepath.Join(root, "t.json"))
	tr.Allow(writeDecl(t, repo, "tokens = [\"A\"]\n"), time.Now())
	// Editing or re-creating the file inside the same directory is fine.
	os.Remove(filepath.Join(repo, FileName))
	if s := tr.State(writeDecl(t, repo, "tokens = [\"A\"]\n")); s != TrustOK {
		t.Fatalf("rewritten file in the same directory: %s", s)
	}
	// A new directory at the same path is not.
	if err := os.Rename(repo, filepath.Join(root, "old")); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(repo, 0o755)
	if s := tr.State(writeDecl(t, repo, "tokens = [\"A\"]\n")); s != TrustReplaced {
		t.Fatalf("replaced directory: %s", s)
	}
	// The approval of a deleted repo can still be found by its path.
	os.RemoveAll(repo)
	if !tr.Revoke(filepath.Join(repo, FileName)) {
		t.Fatal("could not revoke the approval of a deleted directory")
	}
}

func TestPrintable(t *testing.T) {
	for _, s := range []string{"/home/u/my repo/.tokenward.toml", "/tmp/naïve/日本語"} {
		if Printable(s) != s {
			t.Errorf("ordinary path was quoted: %q", s)
		}
	}
	for _, s := range []string{"a\x1b[31mb", "a\u202eb", "a\u009bb", "a\nb", "a\xffb"} {
		if out := Printable(s); out == s {
			t.Errorf("not quoted: %q", s)
		}
	}
}
