package e2e

import (
	"strings"
	"testing"
)

// A company can let Claude Code run only its own hooks. Ocluso's are then in
// the settings and never run, which must not be reported as connected.
func TestCompanySwitchedHooksOff(t *testing.T) {
	s := newSandbox(t)
	s.put(".claude/settings.json", "{}")
	s.put(".claude.json", "{}")
	env := func(managed string) []string {
		return []string{"OCLUSO_TEST_MANAGED_CLAUDE=" + s.put("managed.json", managed)}
	}
	off := env(`{"allowManagedHooksOnly": true}`)
	out, errb, code := s.tw("", off, "setup", "--yes")
	must(t, code == 0 && strings.Contains(out, "switch off hooks"), "setup: %s%s", out, errb)
	out, _, _ = s.tw("", off, "doctor")
	must(t, strings.Contains(out, "switch off hooks"), "doctor: %s", out)
	out, _, _ = s.tw("", off, "integrations")
	must(t, strings.Contains(out, "switch off hooks"), "integrations: %s", out)
	for _, fine := range []string{`{"allowManagedHooksOnly": false}`, `{"allowManagedHooksOnly": true, "hooks": {"PreToolUse": [{"hooks": [{"command": "ocluso hook claude-pre-tool-use"}]}]}}`} {
		out, _, _ = s.tw("", env(fine), "doctor")
		must(t, !strings.Contains(out, "switch off hooks"), "%s: %s", fine, out)
	}
}
