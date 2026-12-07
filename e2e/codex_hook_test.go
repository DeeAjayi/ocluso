package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCodexHooks(t *testing.T) {
	s := newSandbox(t)
	s.tw("value-12345678", nil, "add", "K")
	pre := func(cmd string) string {
		in, _ := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Bash", "cwd": "/", "tool_input": map[string]any{"command": cmd}})
		out, errb, code := s.tw(string(in), nil, "hook", "codex-pre-tool-use")
		must(t, code == 0, "hook: %s", errb)
		return out
	}
	must(t, pre("ls") == "", "harmless command not allowed silently")
	var d struct {
		HookSpecificOutput struct{ HookEventName, PermissionDecision, PermissionDecisionReason string }
	}
	must(t, json.Unmarshal([]byte(pre("gh auth token")), &d) == nil, "not JSON")
	h := d.HookSpecificOutput
	must(t, h.HookEventName == "PreToolUse" && h.PermissionDecision == "deny" && h.PermissionDecisionReason != "", "deny: %+v", h)
	log, _, _ := s.tw("", nil, "log", "--json", "--event", "denied")
	must(t, strings.Contains(log, `"actor": "codex"`), "denial not attributed to codex: %s", log)
	out, _, _ := s.tw("{}", nil, "hook", "codex-session-start")
	must(t, strings.Contains(out, "additionalContext") && strings.Contains(out, "K (as $K)"), "briefing: %s", out)
}
