package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A key keeps its id through saves and replacements; one added again under
// the same name is another key.
func TestKeyIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	f := &File{}
	f.Put(&Token{Name: "A", Env: []string{"A"}})
	f.Put(&Token{Name: "B", Env: []string{"B"}})
	if err := Save(path, f); err != nil {
		t.Fatal(err)
	}
	g, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if main, _ := os.ReadFile(path); strings.Contains(string(main), f.Get("A").ID) {
		t.Errorf("the id is in tokens.json, which older versions rewrite: %s", main)
	}
	a, b := g.Get("A"), g.Get("B")
	if len(a.ID) != 16 || a.ID == b.ID || a.ID != f.Get("A").ID {
		t.Fatalf("ids: %q %q, before saving %q", a.ID, b.ID, f.Get("A").ID)
	}
	if a.Ver() != 1 || a.Version != 0 {
		t.Errorf("a key never replaced: %d (%d)", a.Ver(), a.Version)
	}
	id := a.ID
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	g.Retire(a, "an-old-value-long-and-random-1234567890", now)
	a.Renew(now)
	g.Retire(a, "another-old-value-long-and-random-0987654321", now.Add(time.Hour))
	a.Renew(now.Add(time.Hour))
	if err := Save(path, g); err != nil {
		t.Fatal(err)
	}
	h, _ := Load(path)
	a = h.Get("A")
	if a.ID != id || a.Version != 3 || !a.RotatedAt.Equal(now.Add(time.Hour)) {
		t.Errorf("after two replacements: %q v%d %v", a.ID, a.Version, a.RotatedAt)
	}
	if len(a.Replaced) != 2 || a.Replaced[0].Version != 1 || a.Replaced[1].Version != 2 {
		t.Errorf("replaced: %+v", a.Replaced)
	}
	h.Remove("A")
	h.Put(&Token{Name: "A", Env: []string{"A"}})
	if err := Save(path, h); err != nil {
		t.Fatal(err)
	}
	k, _ := Load(path)
	if k.Get("A").ID == id || k.Get("A").ID == "" || k.Get("A").Ver() != 1 {
		t.Errorf("added again: %q v%d", k.Get("A").ID, k.Get("A").Ver())
	}
}
