package setup

import "path/filepath"

// opencode, JetBrains (Junie), Zed, Cline, Amp and goose. Only what their
// own documentation or public source describes is used:
//   opencode  opencode.ai/docs: config (~/.config/opencode/opencode.json(c)),
//             rules (global AGENTS.md; CLAUDE.md is read if there is none),
//             and the schema at opencode.ai/config.json (mcp.<name>, and the
//             newer mcp.servers.<name>). Its docs don't say how a plugin
//             refuses a tool call, so there is no guard.
//   JetBrains junie.jetbrains.com/docs: ~/.junie/mcp/mcp.json, ~/.junie/AGENTS.md,
//             and junie-cli-hooks (PreToolUse in ~/.junie/config.json). AI
//             Assistant keeps its servers in the IDE's own settings only
//             (jetbrains.com/help/ai-assistant/mcp.html): see JetBrainsPaste.
//   Zed       zed.dev/docs: configuring-zed (~/.config/zed/settings.json, JSON
//             with // comments), ai/mcp (context_servers), ai/rules (global
//             AGENTS.md). Its tool permissions are regular expressions, no hook.
//   Cline     docs.cline.bot: cline-cli/configuration (~/.cline/data/settings/
//             cline_mcp_settings.json, ~/.cline/rules), customization/cline-rules. The VS Code extension keeps the same file
//             in its globalStorage folder (the extension's source, McpHub). Its
//             hooks are plugins that continue if they fail (sdk/plugins): no guard.
//   Amp       ampcode.com/docs: cli/settings (~/.config/amp/settings.json(c),
//             amp.mcpServers), customize/mcp, customize/agents-md. Its plugin
//             docs don't say what happens if a plugin fails: no guard.
//   goose     goose-docs.ai: guides/config-files (~/.config/goose/config.yaml),
//             using-goosehints (~/.config/goose/.goosehints). No hook for tool calls.

// JetBrainsPaste is what to do by hand in AI Assistant, in one line.
func JetBrainsPaste(bin string) string {
	return "AI Assistant keeps its MCP servers in the IDE, not in a file ocluso can change. In the IDE: Settings | Tools | AI Assistant | Model Context Protocol (MCP) | Add, then paste " +
		`{"mcpServers": {` + MCPSnippet(bin) + `}}`
}

func (o Options) newDetected(id string) bool {
	H := func(p ...string) string { return filepath.Join(append([]string{o.Home}, p...)...) }
	switch id {
	case "opencode":
		return isDir(H(".config", "opencode"))
	case "jetbrains":
		return isDir(H(".junie"))
	case "zed":
		return isDir(H(".config", "zed"))
	case "cline":
		return isDir(H(".cline")) || len(o.clineVSCode()) > 0
	case "amp":
		return isDir(H(".config", "amp"))
	case "goose":
		return isDir(H(".config", "goose"))
	}
	return false
}

// clineVSCode are the folders the VS Code extension keeps its settings in.
func (o Options) clineVSCode() []string {
	var out []string
	for _, d := range VSCodeDirs(o.Home) {
		if p := filepath.Join(d, "globalStorage", "saoudrizwan.claude-dev"); isDir(p) {
			out = append(out, filepath.Join(p, "settings"))
		}
	}
	return out
}

// firstExisting is the first of the paths that is a file, or the first.
func firstExisting(paths ...string) string {
	for _, p := range paths {
		if exists(p) {
			return p
		}
	}
	return paths[0]
}

// newTargets are the files of a tool that is on this computer. Without its folder
// there are none, not even when asked for by name: ocluso doesn't make another
// program's folder.
func (o Options) newTargets(id string) []target {
	if !o.newDetected(id) {
		return nil
	}
	H := func(p ...string) string { return filepath.Join(append([]string{o.Home}, p...)...) }
	switch id {
	case "opencode":
		ts := []target{{id, firstExisting(H(".config", "opencode", "opencode.json"), H(".config", "opencode", "opencode.jsonc")), "json-mcp-opencode", "", "", "opencode"}}
		// Without its own AGENTS.md opencode reads ~/.claude/CLAUDE.md, which one
		// of ours would hide.
		if agents := H(".config", "opencode", "AGENTS.md"); exists(agents) || !exists(H(".claude", "CLAUDE.md")) {
			ts = append(ts, target{id, agents, "block-md", "", agentInstructions, ""})
		}
		return ts
	case "jetbrains":
		return []target{
			{id, H(".junie", "mcp", "mcp.json"), "json-mcp-junie", "", "", "junie"},
			{id, H(".junie", "config.json"), "json-junie-hooks", "", "", ""},
			{id, H(".junie", "AGENTS.md"), "block-md", "", agentInstructions, ""},
		}
	case "zed":
		return []target{
			{id, H(".config", "zed", "settings.json"), "json-mcp-zed", "", "", "zed"},
			{id, H(".config", "zed", "AGENTS.md"), "block-md", "", agentInstructions, ""},
		}
	case "cline":
		var ts []target
		if isDir(H(".cline")) {
			ts = append(ts, target{id, H(".cline", "data", "settings", "cline_mcp_settings.json"), "json-mcp", "", "", "cline"},
				target{id, H(".cline", "rules", "ocluso.md"), "owned", clineRules, "", ""})
		}
		for _, d := range o.clineVSCode() {
			ts = append(ts, target{id, filepath.Join(d, "cline_mcp_settings.json"), "json-mcp", "", "", "cline"})
		}
		// Not ~/Documents/Cline/Rules, which the extension also reads: macOS would
		// ask the user whether ocluso may look into Documents.
		return ts
	case "amp":
		return []target{
			{id, firstExisting(H(".config", "amp", "settings.json"), H(".config", "amp", "settings.jsonc")), "json-mcp-amp", "", "", "amp"},
			{id, H(".config", "amp", "AGENTS.md"), "block-md", "", agentInstructions, ""},
		}
	case "goose":
		return []target{
			{id, H(".config", "goose", "config.yaml"), "yaml-goose", "", "", ""},
			{id, H(".config", "goose", ".goosehints"), "block-md", "", agentInstructions, ""},
		}
	}
	return nil
}

// clineRules is Cline's rule file: Cline reads every .md file in its rules folder.
const clineRules = "# API tokens (ocluso)\n\n" + agentInstructions + "\n"

// mcpRoots are the places a file of this kind can list its servers, the one ocluso
// adds to first.
func mcpRoots(kind string, d *jdoc) [][]string {
	switch kind {
	case "json-mcp-zed":
		return [][]string{{"context_servers"}}
	case "json-mcp-amp":
		return [][]string{{"amp.mcpServers"}}
	case "json-mcp-opencode":
		// opencode.ai/config.json: mcp.servers.<name> is the current place, and mcp.<name>
		// is still read ("deprecated"), which is all an older opencode knows. A file that
		// already has mcp.servers is written for the newer one.
		if n := d.at("mcp", "servers"); n != nil && n.kind == '{' && child(n, "type") == nil {
			return [][]string{{"mcp", "servers"}, {"mcp"}}
		}
		return [][]string{{"mcp"}, {"mcp", "servers"}}
	}
	if kind == "json-mcp-vscode" || kind == "json-mcp-file" && d.at("mcpServers") == nil && d.at("servers") != nil {
		return [][]string{{"servers"}}
	}
	return [][]string{{"mcpServers"}}
}

// mcpEntry is ocluso's server, as this kind of file writes one.
func mcpEntry(kind string, root []string, bin, agentName string) *Obj {
	s := NewObj()
	env := NewObj()
	if agentName != "" { // otherwise the app says what it is called
		env.Set("OCLUSO_AGENT", agentName)
	}
	if kind == "json-mcp-opencode" {
		s.Set("type", "local")
		s.Set("command", []any{bin, "mcp"})
		s.Set("environment", env)
		if len(root) == 2 {
			t := NewObj()
			t.Set("execution", 360000)
			s.Set("timeout", t)
		} else {
			s.Set("timeout", 360000) // milliseconds; the default is 5 seconds
		}
		return s
	}
	if agentName == "claude-code" || root[0] == "servers" || kind == "json-mcp-copilot" {
		s.Set("type", "stdio")
	}
	s.Set("command", bin)
	s.Set("args", []any{"mcp"})
	if agentName != "" {
		s.Set("env", env)
	}
	if kind == "json-mcp-copilot" {
		s.Set("tools", []any{"*"})
	}
	if kind == "json-mcp-junie" {
		s.Set("timeout", 360000) // milliseconds; the default is 60 seconds
	}
	return s
}

// junieHooksAdd: Junie's hook takes shell commands only. The matcher is a regular
// expression on the tool's name; "Bash" is the shell tool, "powershell" on Windows.
// Other tools are not looked at: the docs don't say how their input is worded.
func junieHooksAdd(d *jdoc, bin string, ck *keySet) error {
	return d.upsertElem([]string{"hooks", "PreToolUse"}, claudeHookEntry("^(Bash|powershell)$", hookCommand(bin, "junie-pre-tool-use")), ourHookEntry("junie-"), ck.add)
}
