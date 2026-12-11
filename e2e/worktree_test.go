package e2e

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

// A git worktree outside its repository belongs to that repository's project:
// where says so, for the app to group activity by.
func TestWhereWorktreeProject(t *testing.T) {
	s := newSandbox(t)
	repo, wt := filepath.Join(s.home, "repo"), filepath.Join(s.root, "elsewhere", "wt")
	git := func(dir string, args ...string) {
		t.Helper()
		_, errb, code := s.run(dir, "", s.env("GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@b", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@b"), "git", args...)
		must(t, code == 0, "git %v: %s", args, errb)
	}
	s.run(s.home, "", s.env(), "mkdir", "-p", repo, filepath.Dir(wt))
	git(repo, "init", "-q")
	git(repo, "commit", "-q", "--allow-empty", "-m", "x")
	git(repo, "worktree", "add", "-q", wt)
	key := randomToken("sk_test_", 30)
	_, errb, code := s.tw(key, nil, "add", "K")
	must(t, code == 0, "add: %s", errb)
	s.run(wt, "", s.env(), twBin, "run", "-t", "K", "--", "true")
	o, _, _ := s.tw("", nil, "where", "--json")
	var w struct{ Projects map[string]string }
	must(t, json.Unmarshal([]byte(o), &w) == nil, "where: %s", o)
	real := func(p string) string { r, _ := filepath.EvalSymlinks(p); return r }
	found := false
	for dir, root := range w.Projects {
		if real(dir) == real(wt) && real(root) == real(repo) {
			found = true
		}
	}
	must(t, found, "worktree not under its project: %v", w.Projects)
}
