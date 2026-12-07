package setup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Codex remembers hook approvals by position, so ours must come last and
// teardown must restore the file exactly.
func TestCodexHooksKeepExistingHooks(t *testing.T) {
	home, o := newHome(t)
	p := filepath.Join(home, ".codex", "hooks.json")
	orig := `{"hooks": {"PreToolUse": [{"hooks": [{"type": "command", "command": "mine"}]}], "Stop": []}}` + "\n"
	os.WriteFile(p, []byte(orig), 0o600)
	o.Only = []string{"codex"}
	apply := func(plan func(Options) ([]Change, error), isSetup bool) []Change {
		t.Helper()
		ch, err := plan(o)
		if err != nil {
			t.Fatal(err)
		}
		if err := Apply(o, ch, isSetup); err != nil {
			t.Fatal(err)
		}
		return ch
	}
	noted := false
	for _, c := range apply(PlanSetup, true) {
		noted = noted || strings.Contains(c.Note, "/hooks")
	}
	if !noted {
		t.Error("setup does not mention approving hooks")
	}
	b, _ := os.ReadFile(p)
	var f struct {
		Hooks map[string][]struct {
			Matcher string
			Hooks   []struct{ Type, Command string }
		}
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	pre := f.Hooks["PreToolUse"]
	if len(pre) != 2 || pre[0].Hooks[0].Command != "mine" || pre[1].Matcher != "^Bash$" || !strings.HasSuffix(pre[1].Hooks[0].Command, " hook codex-pre-tool-use") || len(f.Hooks["SessionStart"]) != 1 {
		t.Fatalf("hooks: %s", b)
	}
	if again := apply(PlanSetup, true); len(again) != 0 {
		t.Errorf("not idempotent: %d changes", len(again))
	}
	apply(PlanTeardown, false)
	if b, _ := os.ReadFile(p); string(b) != orig {
		t.Errorf("not restored: %s", b)
	}
}
