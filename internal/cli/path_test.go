package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStablePath(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	real := filepath.Join(root, "Cellar", "ocluso", "0.1.0", "bin", "ocluso")
	link := filepath.Join(root, "bin", "ocluso")
	os.MkdirAll(filepath.Dir(real), 0o755)
	os.MkdirAll(filepath.Dir(link), 0o755)
	os.WriteFile(real, nil, 0o755)
	if got := stablePath(real); got != real {
		t.Errorf("no link yet: %s", got)
	}
	os.Symlink(real, link)
	if got := stablePath(real); got != link {
		t.Errorf("got %s", got)
	}
}
