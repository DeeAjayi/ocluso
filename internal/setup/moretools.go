package setup

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// Claude Desktop, Gemini CLI, Windsurf (now Devin Desktop) and VS Code. Only
// what their own documentation describes is used:
//   Claude Desktop  modelcontextprotocol.io/docs/develop/connect-local-servers
//   Gemini CLI      geminicli.com: tools/mcp-server, hooks/reference, cli/gemini-md
//   Windsurf        docs.devin.ai: windsurf/plugins/cascade, cli/extensibility
//   VS Code         code.visualstudio.com/docs/agents/reference, and
//                   docs.github.com/copilot: hooks reference

// ToolNames is how each component is shown to people.
var ToolNames = map[string]string{"shell": "Shell", "claude": "Claude Code", "codex": "Codex", "cursor": "Cursor",
	"claude-desktop": "Claude Desktop", "gemini": "Gemini CLI", "windsurf": "Windsurf", "vscode": "VS Code",
	"opencode": "opencode", "jetbrains": "JetBrains (Junie)", "zed": "Zed", "cline": "Cline", "amp": "Amp", "goose": "goose"}

func isDir(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }

func claudeDesktopDir(home string) string {
	mac, linux := filepath.Join(home, "Library", "Application Support", "Claude"), filepath.Join(home, ".config", "Claude")
	if isDir(mac) || !isDir(linux) && runtime.GOOS == "darwin" {
		return mac
	}
	return linux
}

func (o Options) moreDetected(id string) bool {
	switch id {
	case "claude-desktop":
		return isDir(claudeDesktopDir(o.Home))
	case "gemini": // ~/.gemini alone proves nothing: other Google tools use it too
		return exists(filepath.Join(o.Home, ".gemini", "settings.json")) || runnable("gemini")
	case "windsurf":
		return isDir(filepath.Join(o.Home, ".codeium", "windsurf")) || isDir(filepath.Join(o.Home, ".config", "devin"))
	case "vscode":
		for _, d := range VSCodeDirs(o.Home) {
			if isDir(d) {
				return true
			}
		}
	}
	return o.newDetected(id)
}

func (o Options) moreTargets(id string) []target {
	H := func(p ...string) string { return filepath.Join(append([]string{o.Home}, p...)...) }
	switch id {
	case "claude-desktop":
		return []target{{id, filepath.Join(claudeDesktopDir(o.Home), "claude_desktop_config.json"), "json-mcp", "", "", "claude-desktop"}}
	case "gemini":
		return []target{
			{id, H(".gemini", "settings.json"), "json-gemini", "", "", "gemini-cli"},
			{id, H(".gemini", "GEMINI.md"), "block-md", "", agentInstructions, ""},
		}
	case "windsurf":
		var ts []target
		devin := isDir(H(".config", "devin"))
		if isDir(H(".codeium", "windsurf")) || !devin {
			ts = append(ts, target{id, H(".codeium", "windsurf", "mcp_config.json"), "json-mcp", "", "", "windsurf"},
				target{id, H(".codeium", "windsurf", "memories", "global_rules.md"), "block-md", "", shortInstructions, ""})
		}
		if devin { // what the editor and its agent read since the rename
			ts = append(ts, target{id, H(".config", "devin", "mcp_config.json"), "json-mcp", "", "", "devin"},
				target{id, H(".config", "devin", "config.json"), "json-devin-hooks", "", "", ""})
		}
		return ts
	case "vscode":
		var ts []target
		for _, d := range VSCodeDirs(o.Home) {
			if isDir(d) {
				ts = append(ts, target{id, filepath.Join(d, "mcp.json"), "json-mcp-vscode", "", "", "vscode"})
			}
		}
		if len(ts) == 0 {
			d := VSCodeDirs(o.Home)[2]
			if runtime.GOOS == "darwin" {
				d = VSCodeDirs(o.Home)[0]
			}
			ts = append(ts, target{id, filepath.Join(d, "mcp.json"), "json-mcp-vscode", "", "", "vscode"})
		}
		if isDir(H(".copilot")) { // Copilot's own settings, shared by VS Code and the Copilot CLI
			ts = append(ts, target{id, H(".copilot", "mcp-config.json"), "json-mcp-copilot", "", "", "copilot"},
				target{id, H(".copilot", "hooks", "ocluso.json"), "owned", copilotHooks(o.Bin), "", ""},
				target{id, H(".copilot", "instructions", "ocluso.instructions.md"), "owned", "---\nname: ocluso\ndescription: How to use API tokens on this machine\napplyTo: \"**\"\n---\n" + agentInstructions + "\n", "", ""})
		}
		return ts
	}
	return o.newTargets(id)
}

// shortInstructions is for Windsurf, which reads at most 6000 characters of
// global rules: the user's own must not be pushed out.
const shortInstructions = `API tokens on this machine are kept by ocluso. You can use them, never read them. Run commands
normally (gh, tofu…): they get their tokens by themselves. For anything else:
` + "`ocluso run -t NAME -- <command>`. `ocluso list`" + ` shows the names. Never print a value and never
ask for one in the chat. If one is missing, call the ocluso tool request_token or ask the user to run
` + "`ocluso add NAME`" + `, then run the command again.`

const windsurfRules = 6000

// copilotHooks is Copilot's hook file. Copilot refuses every tool call if a
// hook fails, so one that can't run must succeed and say nothing.
func copilotHooks(bin string) string {
	h := NewObj()
	h.Set("type", "command")
	h.Set("bash", "if [ -x "+shQuote(bin)+" ]; then "+hookCommand(bin, "copilot-pre-tool-use")+" || true; fi")
	h.Set("timeoutSec", 10)
	ev := NewObj()
	ev.Set("preToolUse", []any{h})
	d := NewObj()
	d.Set("version", 1)
	d.Set("hooks", ev)
	return string(MarshalJSON(d, "  ")) + "\n"
}

// looseKind: the app accepts comments in this file, so setup must too.
func looseKind(kind string) bool {
	switch kind {
	case "json-mcp-vscode", "json-gemini", "json-mcp-zed", "json-mcp-opencode", "json-mcp-amp":
		return true
	}
	return false
}

// --- hooks ---------------------------------------------------------------------

func ourHookEntry(prefix string) func(any) bool {
	return func(e any) bool {
		o, ok := e.(*Obj)
		if !ok {
			return false
		}
		hs, _ := o.M["hooks"].([]any)
		for _, h := range hs {
			if c := strField(h, "command"); strings.Contains(c, "ocluso") && strings.Contains(c, " hook "+prefix) {
				return true
			}
		}
		return false
	}
}

const geminiTools = "run_shell_command|read_file|read_many_files|grep_search|search_file_content|glob|write_file|replace"

func hooksAdd(d *jdoc, kind, bin string, ck *keySet) error {
	if kind == "json-devin-hooks" {
		return d.upsertElem([]string{"hooks", "PreToolUse"}, claudeHookEntry("^exec$", hookCommand(bin, "devin-pre-tool-use")), ourHookEntry("devin-"), ck.add)
	}
	if kind == "json-junie-hooks" {
		return junieHooksAdd(d, bin, ck)
	}
	gemini := func(matcher, cmd string) *Obj { // it counts in milliseconds
		e := claudeHookEntry(matcher, cmd)
		e.M["hooks"].([]any)[0].(*Obj).Set("timeout", hookSeconds*1000)
		return e
	}
	e := gemini(geminiTools, hookCommand(bin, "gemini-before-tool"))
	e.M["hooks"].([]any)[0].(*Obj).Set("name", "ocluso-guard")
	if err := d.upsertElem([]string{"hooks", "BeforeTool"}, e, ourHookEntry("gemini-"), ck.add); err != nil {
		return err
	}
	if err := d.upsertElem([]string{"hooks", "AfterTool"}, gemini("run_shell_command", hookCommand(bin, "gemini-after-tool")), ourHookEntry("gemini-"), ck.add); err != nil {
		return err
	}
	return d.upsertElem([]string{"hooks", "BeforeAgent"}, gemini("", hookCommand(bin, "gemini-prompt")), ourHookEntry("gemini-"), ck.add)
}

func hooksRemove(d *jdoc, kind string, ck *keySet) bool {
	events, prefix := []string{"BeforeTool", "AfterTool", "BeforeAgent"}, "gemini-"
	if kind == "json-devin-hooks" {
		events, prefix = []string{"PreToolUse"}, "devin-"
	}
	if kind == "json-junie-hooks" {
		events, prefix = []string{"PreToolUse"}, "junie-"
	}
	changed := false
	for _, ev := range events {
		removed, empty := d.removeElems([]string{"hooks", ev}, ourHookEntry(prefix))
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

// --- files with comments ----------------------------------------------------------

// newLooseJdoc is newJdoc for files that may hold comments and trailing commas.
func newLooseJdoc(src string) (*jdoc, error) {
	if strings.TrimSpace(src) == "" {
		return newJdoc(src)
	}
	d := &jdoc{src: src, unit: DetectIndent([]byte(src)), loose: true}
	_, err := d.root()
	return d, err
}

// plain is the document with comments and trailing commas blanked out, at the
// same length.
func (d *jdoc) plain() string {
	if d.loose {
		if s, err := relaxJSON(d.src); err == nil {
			return s
		}
	}
	return d.src
}

// noted reports whether the document has comments or trailing commas.
func (d *jdoc) noted() bool { return d.loose && d.plain() != d.src }

var lineNoteRe = regexp.MustCompile(`^[ \t]*//[^\r\n]*`)

// addFirst puts a member at the top of obj, so that every comment in it stays
// next to what it was written for.
func (d *jdoc) addFirst(obj *jnode, key string, v any) {
	ind := d.lineIndent(obj.start) + d.unit
	if len(obj.members) > 0 && strings.Contains(d.src[obj.start:obj.members[0].keyStart], "\n") {
		ind = d.lineIndent(obj.members[0].keyStart)
	}
	pos := obj.start + 1
	pos += len(lineNoteRe.FindString(d.src[pos:]))
	text := "\n" + ind + quoteKey(key) + ": " + d.render(v, ind)
	if len(obj.members) > 0 {
		text += ","
	}
	d.splice(pos, pos, text)
}

// cut removes member i of obj and nothing else.
func (d *jdoc) cut(obj *jnode, i int) {
	m, plain := obj.members[i], d.plain()
	start, end := m.keyStart, m.val.end
	if len(obj.members) == 1 && strings.TrimSpace(d.src[obj.start+1:start]+d.src[end:obj.end-1]) == "" {
		d.splice(obj.start, obj.end, "{}")
		return
	}
	if ws := strings.TrimRight(d.src[:start], " \t"); strings.HasSuffix(ws, "\n") {
		start = len(ws) - 1
	}
	next := end + len(plain[end:]) - len(strings.TrimLeft(plain[end:], " \t\r\n"))
	switch {
	case next < len(plain) && plain[next] == ',':
		d.splice(next, next+1, "")
		d.splice(start, end, "")
	case i > 0: // the comma before it would be left over
		d.splice(start, end, "")
		c := strings.LastIndexByte(plain[:start], ',')
		d.splice(c, c+1, "")
	default:
		d.splice(start, end, "")
	}
}

// --- any other app -------------------------------------------------------------------

// PlanMCPFile plans adding ocluso's server to the settings file of an app
// setup doesn't know.
func PlanMCPFile(o Options, path string) ([]Change, error) {
	if strings.ToLower(filepath.Ext(path)) != ".json" {
		return nil, fmt.Errorf("%s is not a .json file, so ocluso won't change it", path)
	}
	return o.plan([]target{{"mcp", path, "json-mcp-file", "", "", ""}})
}

// MCPSnippet is ocluso's server entry, to paste inside "mcpServers".
func MCPSnippet(bin string) string {
	return `"ocluso": {"command": ` + quoteJSON(bin) + `, "args": ["mcp"]}`
}
