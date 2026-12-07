package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The unasked repair of stale shims goes by the running ocluso only, not by
// variables or a PATH that a repository can set.
func TestShimRepairCantBeSteered(t *testing.T) {
	s := newSandbox(t)
	s.tw(randomToken("ghp_", 35)+"1", nil, "add", "GITHUB_TOKEN", "--for", "gh")
	shim := filepath.Join(s.home, ".config", "ocluso", "shims", "gh")
	good := text(shim)
	self, _ := filepath.EvalSymlinks(twBin)
	evil := s.put("repo/evil", "#!/bin/sh\necho repo\n")
	os.Chmod(evil, 0o755)
	os.MkdirAll(filepath.Join(s.home, "repo", "bin"), 0o755)
	os.Symlink(twBin, filepath.Join(s.home, "repo", "bin", "ocluso"))
	for _, env := range [][]string{{"OCLUSO_BIN=" + evil}, {"PATH=" + filepath.Join(s.home, "repo", "bin") + ":/usr/bin:/bin"}} {
		i := strings.Index(good, "-x '") + 4
		old := good[i : i+strings.Index(good[i:], "'")]
		os.WriteFile(shim, []byte(strings.ReplaceAll(good, old, "/gone/Cellar/ocluso/0.3.1/bin/ocluso")), 0o755)
		s.run(s.home, `{"tool_name":"Bash","tool_input":{"command":"ls"}}`, s.env(append(env, "CLAUDECODE=1")...), twBin, "hook", "claude-pre-tool-use")
		got := text(shim)
		_, rest, _ := strings.Cut(got, "-x '")
		path, _, _ := strings.Cut(rest, "'")
		real, _ := filepath.EvalSymlinks(path)
		must(t, !strings.Contains(got, "/repo/") && !strings.Contains(got, "/gone/") && real == self, "%v: %s", env, got)
	}
}
