package setup

import "strings"

// All JSON edits go through jdoc (byte-exact splicing), so the rest of the
// user's file - formatting, escapes, odd indentation - is never touched.

// --- Claude Code ~/.claude/settings.json -----------------------------------

func isOurClaudeEntry(e any) bool {
	o, ok := e.(*Obj)
	if !ok {
		return false
	}
	hs, _ := o.M["hooks"].([]any)
	for _, h := range hs {
		c := strField(h, "command")
		if strings.Contains(c, "tokenward") && strings.Contains(c, " hook claude-") {
			return true
		}
	}
	return false
}

func claudeHookEntry(matcher, cmd string) *Obj {
	h := NewObj()
	h.Set("type", "command")
	h.Set("command", cmd)
	e := NewObj()
	if matcher != "" {
		e.Set("matcher", matcher)
	}
	e.Set("hooks", []any{h})
	return e
}

func claudeSettingsAdd(d *jdoc, bin string, ck *keySet) error {
	if err := d.upsertElem([]string{"hooks", "PreToolUse"}, claudeHookEntry("Bash|Read|Grep|Glob|Write|Edit|MultiEdit|NotebookEdit", hookCommand(bin, "claude-pre-tool-use")), isOurClaudeEntry, ck.add); err != nil {
		return err
	}
	if err := d.upsertElem([]string{"hooks", "SessionStart"}, claudeHookEntry("", hookCommand(bin, "claude-session-start")), isOurClaudeEntry, ck.add); err != nil {
		return err
	}
	if env := d.at("env"); env == nil || func() bool { _, m := env.member("TOKENWARD_AGENT"); return m == nil }() {
		ck.add("env.TOKENWARD_AGENT")
		return d.setMember([]string{"env"}, "TOKENWARD_AGENT", "claude-code", ck.add)
	}
	return nil
}

func claudeSettingsRemove(d *jdoc, ck *keySet) bool {
	changed := false
	for _, ev := range []string{"PreToolUse", "SessionStart"} {
		removed, empty := d.removeElems([]string{"hooks", ev}, isOurClaudeEntry)
		if removed {
			changed = true
			if empty && ck.has("hooks."+ev) {
				d.removeMember([]string{"hooks"}, ev)
			}
		}
	}
	if changed && d.isEmptyObj("hooks") && ck.has("hooks") {
		d.removeMember(nil, "hooks")
	}
	if env := d.at("env"); env != nil && (ck == nil || ck.has("env.TOKENWARD_AGENT")) {
		if _, m := env.member("TOKENWARD_AGENT"); m != nil && d.src[m.val.start:m.val.end] == `"claude-code"` {
			d.removeMember([]string{"env"}, "TOKENWARD_AGENT")
			changed = true
			if d.isEmptyObj("env") && ck.has("env") {
				d.removeMember(nil, "env")
			}
		}
	}
	return changed
}

// --- Codex ~/.codex/hooks.json ----------------------------------------------

func isOurCodexEntry(e any) bool {
	o, ok := e.(*Obj)
	if !ok {
		return false
	}
	hs, _ := o.M["hooks"].([]any)
	for _, h := range hs {
		c := strField(h, "command")
		if strings.Contains(c, "tokenward") && strings.Contains(c, " hook codex-") {
			return true
		}
	}
	return false
}

// codexHooksAdd appends to the user's hooks: Codex remembers approvals by
// position, so existing entries must not move.
func codexHooksAdd(d *jdoc, bin string, ck *keySet) error {
	if err := d.upsertElem([]string{"hooks", "PreToolUse"}, claudeHookEntry("^Bash$", hookCommand(bin, "codex-pre-tool-use")), isOurCodexEntry, ck.add); err != nil {
		return err
	}
	return d.upsertElem([]string{"hooks", "SessionStart"}, claudeHookEntry("", hookCommand(bin, "codex-session-start")), isOurCodexEntry, ck.add)
}

func codexHooksRemove(d *jdoc, ck *keySet) bool {
	changed := false
	for _, ev := range []string{"PreToolUse", "SessionStart"} {
		removed, empty := d.removeElems([]string{"hooks", ev}, isOurCodexEntry)
		changed = changed || removed
		if removed && empty && ck.has("hooks."+ev) {
			d.removeMember([]string{"hooks"}, ev)
		}
	}
	if changed && d.isEmptyObj("hooks") && ck.has("hooks") {
		d.removeMember(nil, "hooks")
	}
	return changed
}

// --- MCP server registration (~/.claude.json, ~/.cursor/mcp.json) ----------

func isOurMCP(v any) bool {
	return strings.HasSuffix(strField(v, "command"), "tokenward")
}

func (d *jdoc) memberValue(path []string, key string) (any, bool) {
	obj := d.at(path...)
	if obj == nil || obj.kind != '{' {
		return nil, false
	}
	_, m := obj.member(key)
	if m == nil {
		return nil, false
	}
	v, err := ParseJSON([]byte(d.src[m.val.start:m.val.end]))
	return v, err == nil
}

func mcpAdd(d *jdoc, bin, agentName string, ck *keySet) (string, error) {
	if existing, ok := d.memberValue([]string{"mcpServers"}, "tokenward"); ok && !isOurMCP(existing) {
		return "an MCP server named \"tokenward\" already exists; left unchanged", nil
	}
	s := NewObj()
	if agentName == "claude-code" {
		s.Set("type", "stdio")
	}
	s.Set("command", bin)
	s.Set("args", []any{"mcp"})
	env := NewObj()
	env.Set("TOKENWARD_AGENT", agentName)
	s.Set("env", env)
	if existing, ok := d.memberValue([]string{"mcpServers"}, "tokenward"); ok &&
		string(MarshalJSON(existing, "  ")) == string(MarshalJSON(s, "  ")) {
		return "", nil
	}
	return "", d.setMember([]string{"mcpServers"}, "tokenward", s, ck.add)
}

func mcpRemove(d *jdoc, ck *keySet) bool {
	v, ok := d.memberValue([]string{"mcpServers"}, "tokenward")
	if !ok || !isOurMCP(v) {
		return false
	}
	d.removeMember([]string{"mcpServers"}, "tokenward")
	if d.isEmptyObj("mcpServers") && ck.has("mcpServers") {
		d.removeMember(nil, "mcpServers")
	}
	return true
}

// --- Cursor ~/.cursor/hooks.json -------------------------------------------

func isOurCursorHook(e any) bool {
	c := strField(e, "command")
	return strings.Contains(c, "tokenward") && strings.Contains(c, " hook cursor-")
}

func cursorHooksAdd(d *jdoc, bin string, ck *keySet) error {
	if _, ok := d.memberValue(nil, "version"); !ok {
		ck.add("version")
		if err := d.setMember(nil, "version", 1, nil); err != nil {
			return err
		}
	}
	e := NewObj()
	e.Set("command", hookCommand(bin, "cursor-before-shell"))
	return d.upsertElem([]string{"hooks", "beforeShellExecution"}, e, isOurCursorHook, ck.add)
}

func cursorHooksRemove(d *jdoc, ck *keySet) bool {
	removed, empty := d.removeElems([]string{"hooks", "beforeShellExecution"}, isOurCursorHook)
	if !removed {
		return false
	}
	if empty && ck.has("hooks.beforeShellExecution") {
		d.removeMember([]string{"hooks"}, "beforeShellExecution")
	}
	if d.isEmptyObj("hooks") && ck.has("hooks") {
		d.removeMember(nil, "hooks")
		if ck.has("version") {
			d.removeMember(nil, "version")
		}
	}
	return true
}
