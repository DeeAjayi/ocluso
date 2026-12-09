package policy

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func asOwner(t *testing.T, dir string) {
	testOwner = func() (uint32, string) { return uint32(os.Getuid()), dir }
	t.Cleanup(func() { testOwner = nil })
}

func TestOnlyRootsFileCounts(t *testing.T) {
	dir := t.TempDir()
	os.Chmod(dir, 0o755)
	p := filepath.Join(dir, "policy.json")
	if x, st := Read(p); st.Exists || st.Err != nil || x == nil {
		t.Fatalf("no file: %+v", st)
	}
	os.WriteFile(p, []byte(`{"version":1,"forbid_no_mask":true}`), 0o644)
	if os.Getuid() != 0 {
		if x, st := Read(p); !strings.Contains(st.Ignored, "does not belong to root") || x.ForbidNoMask {
			t.Fatalf("a user's file: %+v", st)
		}
	}
	asOwner(t, dir)
	if x, st := Read(p); st.Ignored != "" || st.Err != nil || !x.ForbidNoMask {
		t.Fatalf("%+v", st)
	}
	os.Chmod(p, 0o664)
	if _, st := Read(p); !strings.Contains(st.Ignored, "others can change") {
		t.Errorf("group-writable: %+v", st)
	}
	os.Chmod(p, 0o644)
	os.Chmod(dir, 0o777)
	if _, st := Read(p); !strings.Contains(st.Ignored, "others can change") {
		t.Errorf("open folder: %+v", st)
	}
	os.Chmod(dir, 0o755)
	link := filepath.Join(dir, "link.json")
	os.Symlink(p, link)
	if _, st := Read(link); !strings.Contains(st.Ignored, "link") {
		t.Errorf("link: %+v", st)
	}
	if _, st := Read(dir); st.Ignored == "" {
		t.Errorf("folder: %+v", st)
	}
}

func TestBadFileIsAnError(t *testing.T) {
	dir := t.TempDir()
	os.Chmod(dir, 0o755)
	asOwner(t, dir)
	p := filepath.Join(dir, "p.json")
	for _, s := range []string{"", "{", `{}`, `{"version":2}`, `{"version":1,"new_rule":true}`, `{"version":1} x`, `{"version":1,"outgoing":"off"}`, `{"version":1,"no_agents":["["]}`,
		`{"version":1,"allowed_upstreams":["http://x"]}`, `{"version":1,"allowed_upstreams":["https://u:p@x"]}`, `{"version":1,"ca_file":"x"}`,
		`{"version":1,"approve":["*"]}`, `{"version":1,"approve_token":"x"}`, `{"version":1,"approve":["["],"approve_at":"https://x"}`, `{"version":1,"approve":["*"],"approve_at":"http://x"}`,
		`{"version":1,"approve":["*"],"approve_at":"https://u:p@x"}`, `{"version":1,"approve":["*"],"approve_at":"https://x","approve_token":"a\nb"}`} {
		os.WriteFile(p, []byte(s), 0o644)
		if _, st := Read(p); st.Err == nil {
			t.Errorf("accepted %s", s)
		}
	}
}

func TestRules(t *testing.T) {
	x := Policy{RequireStandIn: []string{"openai", "PROD_*"}, NoAgents: []string{"*_prod"}, AllowedUpstreams: []string{"https://ai.corp.example/openai", "https://api.anthropic.com"}}
	if !x.NeedsStandIn("K", "openai") || !x.NeedsStandIn("prod_key", "") || x.NeedsStandIn("K", "") || x.NeedsStandIn("K", "groq") || !x.NotForAgents("DB_PROD") || x.NotForAgents("DB") {
		t.Error("names")
	}
	for u, want := range map[string]bool{"https://ai.corp.example/openai": true, "https://AI.corp.example:443/openai/v1": true, "https://ai.corp.example/openai2": false, "https://ai.corp.example/": false,
		"https://ai.corp.example:8443/openai": false, "https://api.anthropic.com": true, "https://api.anthropic.com.evil/": false} {
		v, _ := url.Parse(u)
		if x.Allows(v) != want {
			t.Error(u)
		}
	}
	if v, _ := url.Parse("https://any"); !(&Policy{}).Allows(v) {
		t.Error("no list")
	}
}
