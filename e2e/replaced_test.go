package e2e

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// "Which one did I rotate out?" is answered wherever an old key turns up.
func TestOldKeysAreRecognised(t *testing.T) {
	s := newSandbox(t)
	v1, v2 := "glpat-"+randomToken("", 24)+"1", "glpat-"+randomToken("", 24)+"2"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { // both still work
		w.Write([]byte(`{"name":"ci","active":true}`))
	}))
	defer srv.Close()
	s.tw(v1, nil, "add", "GITLAB_TOKEN", "--provider", "gitlab", "--api-url", srv.URL)
	out, _, _ := s.tw("", nil, "list", "--all")
	must(t, strings.Contains(out, "never, added just now") && strings.Contains(out, "unknown") && strings.Contains(out, "No expiry date or reminder: GITLAB_TOKEN"), "list: %s", out)

	out, errb, code := s.tw(v2, nil, "rotate", "GITLAB_TOKEN", "--check")
	must(t, code == 0 && strings.Contains(out, "OLD value still works"), "rotate: %s %s", out, errb)
	for _, c := range [][]string{{"rotate", "GITLAB_TOKEN"}, {"add", "OTHER"}} {
		_, errb, code = s.tw(v1, nil, c...)
		must(t, code != 0 && strings.Contains(errb, "old value of GITLAB_TOKEN, replaced on"), "%v with the old key: %s", c, errb)
		out, _, _ = s.tw("", []string{"WANT=" + sha(v2)}, "run", "-e", "K=GITLAB_TOKEN", "--", "sh", "-c", matchScript)
		must(t, strings.Contains(out, "MATCH"), "%v changed the stored value", c)
	}
	rc := filepath.Join(s.home, ".bashrc")
	os.WriteFile(rc, []byte("export GITLAB_TOKEN="+v1+"\n"), 0o644)
	os.WriteFile(filepath.Join(s.home, ".env"), []byte("GL="+v1+"\n"), 0o600)
	out, _, _ = s.tw("", nil, "scan-rc")
	must(t, strings.Contains(out, "OLD value of GITLAB_TOKEN, replaced on"), "scan: %s", out)
	out, _, _ = s.tw("", nil, "import", filepath.Join(s.home, ".env"), "--dry-run")
	must(t, strings.Contains(out, "an old value of GITLAB_TOKEN") || strings.Contains(out, "No credentials"), "import: %s", out)
	s.tw("", nil, "cleanup", "--yes")
	b, _ := os.ReadFile(rc)
	must(t, strings.Contains(string(b), v1), "an old value may be the only copy: cleanup must not remove it unasked")
	out, errb, code = s.tw("", nil, "cleanup", rc+":1", "--yes")
	b, _ = os.ReadFile(rc)
	must(t, code == 0 && !strings.Contains(string(b), v1), "named line: %s %s", out, errb)
	_, errb, code = s.tw(v1, nil, "rotate", "GITLAB_TOKEN", "--force") // a mistaken rotation can be undone
	must(t, code == 0, "undo: %s", errb)
	_, errb, code = s.tw(v2, nil, "rotate", "GITLAB_TOKEN", "--force")
	must(t, code == 0, "redo: %s", errb)
	os.Remove(filepath.Join(s.home, ".env"))
	out, _, _ = s.tw("", nil, "list", "--json")
	must(t, !strings.Contains(out, "replaced") && !strings.Contains(out, "print_key"), "fingerprints are internal: %s", out)
	s.assertNoLeak(v1)
	s.assertNoLeak(v2)
}
