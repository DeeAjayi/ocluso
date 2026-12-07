package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMissingFindsRemovedAndChangedEntries(t *testing.T) {
	old := path
	defer func() { path = old }()
	path = filepath.Join(t.TempDir(), "audit.log")
	for _, c := range []string{"one", "two", "three"} {
		Log(Entry{Event: "access", Actor: "human", ID: NewID(), Tokens: []string{"X"}, Command: c})
	}
	b, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	var out strings.Builder
	for i, l := range lines {
		k := []string{"eventMessage", "MESSAGE"}[i%2]
		j, _ := json.Marshal(map[string]string{k: mark() + l})
		out.WriteString(string(j) + "\nnoise\n")
	}
	sys := systemLines([]byte(out.String()))
	if g, err := Missing(sys); err != nil || len(sys) != 3 || len(g) != 0 {
		t.Fatalf("intact: %v %v", g, err)
	}
	os.WriteFile(path, []byte(lines[0]+"\n"+strings.Replace(lines[2], "\"access\"", "\"check\"", 1)+"\n"), 0o600)
	if g, _ := Missing(sys); len(g) != 2 || g[0].Command != "two" || g[1].Command != "three" {
		t.Fatalf("removed and changed: %+v", g)
	}
}
