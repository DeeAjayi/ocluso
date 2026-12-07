package setup

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Which tools ocluso is connected to, part by part. Stricter than Status,
// which only looks for ocluso's name in each file: here a part counts only if
// it is really there and the program it starts exists.

// Part is one thing ocluso adds to a tool.
type Part struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
}

// Tool is a program ocluso can be connected to.
type Tool struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Status    string `json:"status"`    // connected | partial | missing | not_installed
	Automatic bool   `json:"automatic"` // `ocluso setup` does it
	Parts     []Part `json:"parts"`
	Fix       string `json:"fix"`               // a command, or what to do with Snippet
	File      string `json:"file,omitempty"`    // where Snippet goes
	Snippet   string `json:"snippet,omitempty"` // goes inside "mcpServers"
	Note      string `json:"note,omitempty"`
}

const (
	partCommands     = "commands"
	partGuard        = "guard"
	partInstructions = "instructions"
	partMCP          = "MCP server"
)

func runnable(bin string) bool {
	_, err := exec.LookPath(bin) // a path is checked as it is
	return bin != "" && err == nil
}

// hooked reports whether one of the entries runs `ocluso hook NAME` with an
// ocluso that exists.
func hooked(entries []any, name string) bool {
	var cmds []string
	for _, e := range entries {
		cmds = append(cmds, strField(e, "command"))
		if o, ok := e.(*Obj); ok {
			hs, _ := o.M["hooks"].([]any)
			for _, h := range hs {
				cmds = append(cmds, strField(h, "command"))
			}
		}
	}
	for _, c := range cmds {
		bin, ok := strings.CutSuffix(c, " hook "+name)
		if len(bin) > 1 && bin[0] == '\'' {
			bin = strings.ReplaceAll(bin[1:len(bin)-1], `'\''`, "'")
		}
		if ok && filepath.Base(bin) == "ocluso" && runnable(bin) {
			return true
		}
	}
	return false
}

func hasBlock(path string, m markers) bool {
	c, ok, _ := readFile(path)
	s, _ := findBlock(c, m)
	return ok && s >= 0
}

func readJdoc(path string) *jdoc {
	src, err := readMCP(MCPConfig{Path: path})
	if err != nil {
		return nil
	}
	if src, err = relaxJSON(src); err != nil {
		return nil
	}
	d, err := newJdoc(src)
	if err != nil {
		return nil
	}
	return d
}

// IsOclusoMCP reports whether e is ocluso's own MCP server, switched on and
// with nothing else in it.
func IsOclusoMCP(e MCPEntry) bool {
	return e.Bin != "" && len(e.Args) == 1 && e.Args[0] == "mcp" && !e.Off && runnable(e.Bin) && len(e.Keys) == 0 && len(e.Doubts) == 0
}

// serves reports whether one of the app's own settings files lists ocluso's
// MCP server for every folder.
func serves(home, app string) bool {
	for _, c := range MCPConfigs(home) {
		if c.App != app {
			continue
		}
		es, _ := ListMCP(c)
		for _, e := range es {
			if e.For == "" && IsOclusoMCP(e) {
				return true
			}
		}
	}
	return false
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// Tools reports every tool ocluso knows, connected or not.
func Tools(o Options) []Tool {
	H := func(p ...string) string { return filepath.Join(append([]string{o.Home}, p...)...) }
	det := Detected(o)
	entries := func(path, event string) []any {
		d := readJdoc(path)
		if d == nil {
			return nil
		}
		if off := d.at("disableAllHooks"); off != nil && off.kind == 't' {
			return nil
		}
		es, _ := d.elements("hooks", event)
		return es
	}

	shell := true
	for _, t := range o.targets("shell") {
		if t.kind == "owned" {
			c, _, _ := readFile(t.path)
			shell = shell && strings.Contains(c, o.shimDir())
		} else {
			shell = shell && hasBlock(t.path, shMarkers)
		}
	}
	settings := H(".claude", "settings.json")
	claude := []Part{
		{partCommands, hooked(entries(settings, "SessionStart"), "claude-session-start")},
		{partGuard, hooked(entries(settings, "PreToolUse"), "claude-pre-tool-use")},
		{partInstructions, hasBlock(H(".claude", "CLAUDE.md"), mdMarkers) && exists(H(".claude", "skills", "ocluso", "SKILL.md"))},
	}
	if exists(H(".claude.json")) { // setup leaves it to Claude Code to create this file
		claude = append(claude, Part{partMCP, serves(o.Home, "Claude Code")})
	}
	tools := []Tool{
		{ID: "shell", Name: "Shell", Parts: []Part{{partCommands, shell}}},
		{ID: "claude", Name: "Claude Code", Parts: claude},
		{ID: "codex", Name: "Codex", Parts: []Part{
			{partCommands, shell},
			{partGuard, hooked(entries(H(".codex", "hooks.json"), "PreToolUse"), "codex-pre-tool-use")},
			{partInstructions, hasBlock(H(".codex", "AGENTS.md"), mdMarkers)},
			{partMCP, serves(o.Home, "Codex")}}},
		{ID: "cursor", Name: "Cursor", Parts: []Part{
			{partCommands, shell},
			{partGuard, hooked(entries(H(".cursor", "hooks.json"), "beforeShellExecution"), "cursor-before-shell")},
			{partMCP, serves(o.Home, "Cursor")}}},
	}
	broken, fixable := false, []string{}
	for i := range tools {
		t := &tools[i]
		t.Automatic = true
		ok, own := 0, 0
		for _, p := range t.Parts {
			if p.OK {
				ok++
				if p.Name != partCommands || t.ID == "claude" || t.ID == "shell" { // Codex and Cursor use the shell's
					own++
				}
			}
		}
		switch {
		case ok == len(t.Parts):
			t.Status = "connected"
		case own > 0:
			t.Status = "partial"
		case !det[t.ID]:
			t.Status = "not_installed"
		default:
			t.Status = "missing"
		}
		if t.ID == "codex" && t.Parts[1].OK {
			t.Note = "Codex runs the guard only after you approve it: type /hooks in Codex"
		}
		if t.Status == "connected" || t.Status == "not_installed" {
			continue
		}
		// Don't send anyone to a command that would change nothing.
		only := o
		only.Only = []string{t.ID}
		ch, err := PlanSetup(only)
		if len(ch) == 0 && err == nil && !shell {
			only.Only = []string{"shell"}
			ch, err = PlanSetup(only)
		}
		switch {
		case err != nil:
			broken = true
			t.Note = "one of its settings files can't be read; `ocluso setup --only " + t.ID + " --dry-run` says which"
		case len(ch) == 0:
			t.Note = "setup has nothing to add: hooks or the ocluso entry were switched off or changed in " + t.Name + "'s settings"
		default:
			t.Fix = "ocluso setup"
			fixable = append(fixable, t.ID)
		}
	}
	for i := range tools { // plain `setup` stops at a file it can't read
		if broken && tools[i].Fix != "" {
			tools[i].Fix = "ocluso setup --only " + strings.Join(fixable, ",")
		}
	}

	manual := func(id, name, agent string, installed bool, file string) Tool {
		t := Tool{ID: id, Name: name, Status: "not_installed", Parts: []Part{{partMCP, installed && serves(o.Home, name)}}}
		switch {
		case !installed:
			return t
		case t.Parts[0].OK:
			t.Status = "connected"
			return t
		}
		t.Status, t.File = "missing", file
		bin, _ := json.Marshal(o.Bin)
		entry := `{"command": ` + string(bin) + `, "args": ["mcp"], "env": {"OCLUSO_AGENT": "` + agent + `"}}`
		t.Snippet = `"ocluso": ` + entry
		t.Fix = `In ` + o.rel(file) + `, add this inside "mcpServers", then restart ` + name
		return t
	}
	desktop := H("Library", "Application Support", "Claude")
	if !exists(desktop) {
		desktop = H(".config", "Claude")
	}
	tools = append(tools, manual("claude-desktop", "Claude Desktop", "claude-desktop", exists(desktop), filepath.Join(desktop, "claude_desktop_config.json")))

	// ~/.gemini alone proves nothing: other Google tools use it too.
	g := manual("gemini", "Gemini CLI", "gemini-cli", exists(H(".gemini", "settings.json")) || runnable("gemini"), H(".gemini", "settings.json"))
	if g.Status == "missing" {
		g.File, g.Snippet = "", ""
		g.Fix = "gemini mcp add --scope user -e OCLUSO_AGENT=gemini-cli ocluso " + shQuote(o.Bin) + " mcp"
	}
	tools = append(tools, g)
	tools = append(tools, manual("windsurf", "Windsurf", "windsurf", exists(H(".codeium", "windsurf")), H(".codeium", "windsurf", "mcp_config.json")))

	code := false
	for _, d := range VSCodeDirs(o.Home) {
		code = code || exists(d)
	}
	v := manual("vscode", "VS Code", "vscode", code, "")
	if v.Status == "missing" {
		v.Snippet = ""
		bin, _ := json.Marshal(o.Bin)
		v.Fix = "code --add-mcp " + shQuote(`{"name":"ocluso","type":"stdio","command":`+string(bin)+`,"args":["mcp"],"env":{"OCLUSO_AGENT":"vscode"}}`)
	}
	return append(tools, v)
}
