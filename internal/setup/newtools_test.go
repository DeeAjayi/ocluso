package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// What the six newer tools hold before ocluso comes: comments, other servers,
// the user's own hooks and rules. Every byte must be back after teardown.
var newToolFiles = map[string]string{
	".config/opencode/opencode.jsonc":              "{\n  // my model\n  \"model\": \"x/y\",\n  \"mcp\": {\n    \"mine\": {\"type\": \"local\", \"command\": [\"npx\", \"srv\"]}, // keep\n    \"off\": {\"enabled\": false}\n  }\n}\n",
	".config/opencode/AGENTS.md":                   "Be brief.\n",
	".junie/config.json":                           "{\n    \"hooks\": {\"PreToolUse\": [{\"matcher\": \"Edit\", \"hooks\": [{\"type\": \"command\", \"command\": \"~/bin/mine\"}]}]}\n}\n",
	".junie/mcp/mcp.json":                          "{\n  \"mcpServers\": {\"a\": {\"command\": \"x\"}}\n}\n",
	".junie/AGENTS.md":                             "# Mine\n",
	".config/zed/settings.json":                    "// Zed settings\n{\n  \"theme\": \"One Dark\", // dark\n  \"context_servers\": {\n    \"gh\": {\"url\": \"https://x.dev/mcp\"},\n  },\n}\n",
	".config/zed/AGENTS.md":                        "Zed rules\n",
	".cline/data/settings/cline_mcp_settings.json": "{\"mcpServers\":{}}",
	".config/amp/settings.jsonc":                   "{\n  // amp\n  \"amp.updates.mode\": \"warn\",\n  \"amp.mcpServers\": {\"p\": {\"command\": \"npx\"}}\n}\n",
	".config/amp/AGENTS.md":                        "Amp rules",
	".config/goose/config.yaml":                    "# goose\nGOOSE_PROVIDER: openai\nextensions:\n  developer:\n    enabled: true\n    type: builtin\n    name: developer\n\n  # my own\n  mine:\n    enabled: true\n    type: stdio\n    name: mine\n    cmd: npx\n    args: [\"-y\", \"srv\"]\n    timeout: 300\nGOOSE_MODE: auto\n",
	".config/goose/.goosehints":                    "hint\n",
}

func newToolHome(t *testing.T) (string, Options) {
	home := t.TempDir()
	for p, c := range newToolFiles {
		os.MkdirAll(filepath.Dir(filepath.Join(home, p)), 0o755)
		os.WriteFile(filepath.Join(home, p), []byte(c), 0o644)
	}
	os.MkdirAll(filepath.Join(home, ".cline", "rules"), 0o755)
	return home, Options{Home: home, ConfigDir: filepath.Join(home, ".config", "ocluso"),
		Bin: "/opt/tw/bin/ocluso", Shell: "/bin/zsh", Only: []string{"opencode", "jetbrains", "zed", "cline", "amp", "goose"}, Now: time.Unix(1700000000, 0)}
}

func runPlan(t *testing.T, o Options, plan func(Options) ([]Change, error), set bool) []Change {
	t.Helper()
	ch, err := plan(o)
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(o, ch, set); err != nil {
		t.Fatal(err)
	}
	return ch
}

func TestNewToolsSetupSecondRunTeardown(t *testing.T) {
	home, o := newToolHome(t)
	before := snapshot(t, home)
	os.Remove(filepath.Join(home, ".cline", "rules")) // empty folder: not a file, put back below
	os.MkdirAll(filepath.Join(home, ".cline", "rules"), 0o755)
	if ch := runPlan(t, o, PlanSetup, true); len(ch) != 13 {
		for _, c := range ch {
			t.Log(c.Display, c.What)
		}
		t.Errorf("%d changes", len(ch))
	}
	after := snapshot(t, home)
	want := map[string][]string{
		".config/opencode/opencode.jsonc":              {`// my model`, `"mine"`, `"type": "local"`, `"command": [`, `"OCLUSO_AGENT": "opencode"`, `"timeout": 360000`},
		".config/opencode/AGENTS.md":                   {"Be brief.", "ocluso >>>"},
		".junie/config.json":                           {"~/bin/mine", "hook junie-pre-tool-use", `"matcher": "^(Bash|powershell)$"`},
		".junie/mcp/mcp.json":                          {`"a"`, `"ocluso"`, `"OCLUSO_AGENT": "junie"`},
		".junie/AGENTS.md":                             {"# Mine", "ocluso >>>"},
		".config/zed/settings.json":                    {"// Zed settings", "// dark", `"gh"`, `"ocluso"`, `"OCLUSO_AGENT": "zed"`},
		".config/zed/AGENTS.md":                        {"Zed rules", "ocluso >>>"},
		".cline/data/settings/cline_mcp_settings.json": {`"ocluso"`, `"OCLUSO_AGENT": "cline"`},
		".cline/rules/ocluso.md":                       {"ocluso run -t"},
		".config/amp/settings.jsonc":                   {"// amp", `"amp.mcpServers"`, `"p"`, `"ocluso"`, `"OCLUSO_AGENT": "amp"`},
		".config/amp/AGENTS.md":                        {"Amp rules", "ocluso >>>"},
		".config/goose/config.yaml":                    {"# goose", "# my own", "GOOSE_MODE: auto", "cmd: \"/opt/tw/bin/ocluso\"", `OCLUSO_AGENT: "goose"`},
		".config/goose/.goosehints":                    {"hint", "ocluso >>>"},
	}
	for p, subs := range want {
		for _, s := range subs {
			if !strings.Contains(after[p], s) {
				t.Errorf("%s misses %q:\n%s", p, s, after[p])
			}
		}
	}
	// The user's own hook stays first; no guard is claimed for tools without one.
	if strings.Index(after[".junie/config.json"], "mine") > strings.Index(after[".junie/config.json"], "junie-pre-tool-use") {
		t.Error("user's hook should stay first")
	}
	for _, p := range []string{".config/opencode/opencode.jsonc", ".config/zed/settings.json", ".config/amp/settings.jsonc", ".config/goose/config.yaml"} {
		if strings.Contains(after[p], " hook ") {
			t.Errorf("%s has a hook", p)
		}
	}
	// goose: our entry sits next to the user's two, in the same block.
	if i, j := strings.Index(after[".config/goose/config.yaml"], "  ocluso:"), strings.Index(after[".config/goose/config.yaml"], "GOOSE_MODE"); i < 0 || i > j {
		t.Errorf("goose: %s", after[".config/goose/config.yaml"])
	}
	if ch := runPlan(t, o, PlanSetup, true); len(ch) != 0 {
		t.Errorf("a second run changed %d files, first %s", len(ch), ch[0].Diff)
	}
	if d := diffKeys(after, snapshot(t, home)); len(d) > 0 {
		t.Errorf("second run: %v", d)
	}
	runPlan(t, o, PlanTeardown, false)
	now := snapshot(t, home)
	if d := diffKeys(before, now); len(d) > 0 {
		for _, k := range d {
			t.Logf("%s\nwas  %q\nnow  %q", k, before[k], now[k])
		}
		t.Errorf("not restored: %v", d)
	}
}

// Without its own folder, a tool is left alone, even when asked for by name.
func TestNewToolsNotInstalled(t *testing.T) {
	home := t.TempDir()
	o := Options{Home: home, ConfigDir: filepath.Join(home, ".config", "ocluso"), Bin: "/opt/ocluso", Shell: "/bin/zsh",
		Only: []string{"opencode", "jetbrains", "zed", "cline", "amp", "goose"}, Now: time.Unix(1700000000, 0)}
	if ch := runPlan(t, o, PlanSetup, true); len(ch) != 0 {
		t.Errorf("%d changes", len(ch))
	}
	for p := range snapshot(t, home) {
		if p != "./" && p != ".config/" {
			t.Errorf("created %s", p)
		}
	}
	o.Only = nil
	for id, ok := range Detected(o) {
		if ok && strings.Contains("opencode jetbrains zed cline amp goose", id) {
			t.Errorf("%s detected in an empty home", id)
		}
	}
	// Only the folder of Zed, Amp... makes them present: one tool's folder doesn't bring the others.
	os.MkdirAll(filepath.Join(home, ".config", "zed"), 0o755)
	det := Detected(o)
	if !det["zed"] || det["amp"] || det["goose"] || det["opencode"] || det["jetbrains"] || det["cline"] {
		t.Errorf("%v", det)
	}
}

// New files: made when the tool's folder is there, and removed again with their folders.
func TestNewToolsCreateAndRemoveFiles(t *testing.T) {
	home := t.TempDir()
	for _, d := range []string{".config/opencode", ".junie", ".config/zed", ".config/amp", ".config/goose"} {
		os.MkdirAll(filepath.Join(home, d), 0o755)
	}
	o := Options{Home: home, ConfigDir: filepath.Join(home, ".config", "ocluso"), Bin: "/opt/ocluso", Shell: "/bin/zsh",
		Only: []string{"opencode", "jetbrains", "zed", "amp", "goose"}, Now: time.Unix(1700000000, 0)}
	before := snapshot(t, home)
	runPlan(t, o, PlanSetup, true)
	s := snapshot(t, home)
	for _, p := range []string{".config/opencode/opencode.json", ".junie/mcp/mcp.json", ".junie/config.json", ".config/zed/settings.json", ".config/amp/settings.json", ".config/goose/config.yaml"} {
		if s[p] == "" {
			t.Errorf("%s not made", p)
		}
	}
	if !strings.HasPrefix(s[".config/goose/config.yaml"], "extensions:\n  ocluso:\n") {
		t.Errorf("goose: %q", s[".config/goose/config.yaml"])
	}
	if s[".config/opencode/AGENTS.md"] == "" {
		t.Error("opencode rules")
	}
	runPlan(t, o, PlanTeardown, false)
	if d := diffKeys(before, snapshot(t, home)); len(d) > 0 {
		t.Errorf("left behind: %v", d)
	}
}

// opencode reads ~/.claude/CLAUDE.md when it has no AGENTS.md of its own: ours
// must not hide it.
func TestOpencodeKeepsClaudeRules(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".config", "opencode"), 0o755)
	os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
	os.WriteFile(filepath.Join(home, ".claude", "CLAUDE.md"), []byte("mine\n"), 0o644)
	o := Options{Home: home, Bin: "/opt/ocluso", Only: []string{"opencode"}, ConfigDir: filepath.Join(home, ".config", "ocluso")}
	runPlan(t, o, PlanSetup, true)
	if _, err := os.Stat(filepath.Join(home, ".config", "opencode", "AGENTS.md")); err == nil {
		t.Error("an AGENTS.md would hide CLAUDE.md")
	}
}

func TestOpencodeKeepsItsShape(t *testing.T) {
	for _, c := range []struct{ src, want, not string }{
		{"{}", `"mcp": {`, `"servers"`},
		{`{"mcp": {"servers": {"a": {"type": "local", "command": ["x"]}}}}`, `"execution": 360000`, `"timeout": 360000`},
		{`{"mcp": {"timeout": {"startup": 5}, "a": {"type": "local", "command": ["x"]}}}`, `"timeout": 360000`, `"execution"`},
	} {
		o := Options{Bin: "/opt/ocluso"}
		tg := target{"opencode", "o.jsonc", "json-mcp-opencode", "", "", "opencode"}
		rec := &FileRecord{}
		after, _, err := o.applyTarget(tg, c.src, true, rec)
		if err != nil || !strings.Contains(after, c.want) || strings.Contains(after, c.not) {
			t.Errorf("%s: %v\n%s", c.src, err, after)
		}
		if back, _, _, _ := o.revertTarget(tg, rec, after); back != c.src {
			t.Errorf("%q came back as %q", c.src, back)
		}
	}
}

// A server somebody else called ocluso stays; files that can't be read are not touched.
func TestNewToolsExistingAndBroken(t *testing.T) {
	o := Options{Bin: "/opt/ocluso"}
	for _, kind := range []string{"json-mcp-opencode", "json-mcp-zed", "json-mcp-amp", "json-mcp-junie"} {
		src := map[string]string{"json-mcp-opencode": `{"mcp": {"ocluso": {"type": "local", "command": ["mine"]}}}`,
			"json-mcp-zed": `{"context_servers": {"ocluso": {"command": "mine"}}}`, "json-mcp-amp": `{"amp.mcpServers": {"ocluso": {"command": "mine"}}}`,
			"json-mcp-junie": `{"mcpServers": {"ocluso": {"command": "mine"}}}`}[kind]
		after, note, err := o.applyTarget(target{"x", "f.json", kind, "", "", "a"}, src, true, &FileRecord{})
		if err != nil || after != src || !strings.Contains(note, "already exists") {
			t.Errorf("%s: %v %q %q", kind, err, note, after)
		}
		for _, bad := range []string{`{"a": `, `[]`, `{"context_servers": 3, "mcp": 3, "mcpServers": 3, "amp.mcpServers": 3}`, "\x00"} {
			if _, _, err := o.applyTarget(target{"x", "f.json", kind, "", "", "a"}, bad, true, &FileRecord{}); err == nil {
				t.Errorf("%s %q was accepted", kind, bad)
			}
		}
	}
	// goose: what is not plain YAML is left alone, and the user is told what to add.
	for _, bad := range []string{"a: &x 1\nb: *x\n", "extensions: {a: 1}\n", "extensions:\n  a: |\n    text\n", "\tx: 1\n", "extensions:\nextensions:\n", "a: [1\n"} {
		_, _, err := o.applyTarget(target{"goose", "c.yaml", "yaml-goose", "", "", ""}, bad, true, &FileRecord{})
		if err == nil || !strings.Contains(err.Error(), "ocluso:") {
			t.Errorf("%q: %v", bad, err)
		}
	}
	other := "extensions:\n  ocluso:\n    type: stdio\n    cmd: mine\n"
	after, note, err := o.applyTarget(target{"goose", "c.yaml", "yaml-goose", "", "", ""}, other, true, &FileRecord{})
	if err != nil || after != other || !strings.Contains(note, "already exists") {
		t.Errorf("%v %q %q", err, note, after)
	}
}

func TestGooseRoundTrip(t *testing.T) {
	o := Options{Bin: "/opt/it's/ocluso"}
	tg := target{"goose", "c.yaml", "yaml-goose", "", "", ""}
	for _, src := range []string{
		"",
		"GOOSE_MODE: auto",
		"GOOSE_MODE: auto\n",
		"extensions:\n",
		"extensions: # mine\n  a:\n    enabled: true\n    cmd: x\n",
		"extensions:\r\n    a:\r\n        enabled: true\r\nother: 1\r\n",
		"# top\nextensions:\n  # none yet\nGOOSE_MODE: smart_approve\n",
		"extensions:\n  a:\n    args:\n    - one\n    - two\nx: 1\n",
	} {
		rec := &FileRecord{}
		after, _, err := o.applyTarget(tg, src, src != "", rec)
		if err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		if _, _, err := parseYAML(after); err != nil || !strings.Contains(after, "ocluso:") {
			t.Fatalf("%q -> %q: %v", src, after, err)
		}
		if again, _, err := o.applyTarget(tg, after, true, rec); err != nil || again != after {
			t.Errorf("%q: second run %q %v", src, again, err)
		}
		back, del, _, err := o.revertTarget(tg, &FileRecord{Created: src == "", CreatedKeys: rec.CreatedKeys}, after)
		if err != nil || (src == "" && !del) || (src != "" && back != src) {
			t.Errorf("%q came back as %q (delete %v) %v", src, back, del, err)
		}
	}
	// goose rewrites its file and drops our layout: still ours, brought back to one form.
	rewritten := "extensions:\n  ocluso:\n    enabled: true\n    type: stdio\n    name: ocluso\n    cmd: /opt/it's/ocluso\n    args:\n    - mcp\n"
	after, _, err := o.applyTarget(tg, rewritten, true, &FileRecord{})
	if err != nil || !strings.Contains(after, `args: ["mcp"]`) || strings.Count(after, "ocluso:") != 1 {
		t.Errorf("%v\n%s", err, after)
	}
}

// Setup, then what Tools says, then a key in each tool's settings.
func TestNewToolsReportAndList(t *testing.T) {
	home, o := newToolHome(t)
	bin := filepath.Join(home, "bin", "ocluso")
	os.MkdirAll(filepath.Dir(bin), 0o755)
	os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)
	o.Bin = bin
	o.Only = nil
	status := func() map[string]Tool {
		m := map[string]Tool{}
		for _, tl := range Tools(o) {
			m[tl.ID] = tl
		}
		return m
	}
	for _, id := range []string{"opencode", "jetbrains", "zed", "cline", "amp", "goose"} {
		if s := status()[id].Status; s != "missing" {
			t.Errorf("%s before: %s", id, s)
		}
	}
	o.Only = []string{"shell", "opencode", "jetbrains", "zed", "cline", "amp", "goose"}
	os.WriteFile(filepath.Join(home, ".zshrc"), nil, 0o644)
	runPlan(t, o, PlanSetup, true)
	o.Only = nil
	for id, tl := range status() {
		switch id {
		case "opencode", "jetbrains", "zed", "cline", "amp", "goose":
			if tl.Status != "connected" {
				t.Errorf("%s: %s %+v", id, tl.Status, tl.Parts)
			}
			guard := false
			for _, p := range tl.Parts {
				guard = guard || p.Name == partGuard
			}
			if guard != (id == "jetbrains") {
				t.Errorf("%s: guard part %v", id, guard)
			}
		}
	}
	if n := status()["jetbrains"].Note; !strings.Contains(n, "AI Assistant") || !strings.Contains(n, `"mcpServers"`) {
		t.Errorf("note: %q", n)
	}
	// Turn ocluso's entry off in Zed: no longer connected.
	p := filepath.Join(home, ".config/zed/settings.json")
	b, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.Replace(string(b), `"command": "`+bin+`"`, `"command": "`+bin+`", "enabled": false`, 1)), 0o644)
	if s := status()["zed"].Status; s == "connected" {
		t.Error("an entry that is off counts")
	}
}

func TestNewToolsListKeys(t *testing.T) {
	home := t.TempDir()
	key := "ghp_" + strings.Repeat("aB3dE5", 6)
	files := map[string]string{
		".config/opencode/opencode.json":               `{"mcp": {"gh": {"type": "local", "command": ["npx", "gh-mcp"], "environment": {"GITHUB_TOKEN": "` + key + `"}}, "off": {"enabled": false}}}`,
		".config/zed/settings.json":                    "{\n // c\n \"context_servers\": {\"gh\": {\"command\": \"npx\", \"env\": {\"GITHUB_TOKEN\": \"" + key + "\"}}}\n}",
		".config/amp/settings.json":                    `{"amp.mcpServers": {"gh": {"command": "npx", "args": ["x"], "env": {"GITHUB_TOKEN": "` + key + `"}}}}`,
		".junie/mcp/mcp.json":                          `{"mcpServers": {"gh": {"command": "npx", "env": {"GITHUB_TOKEN": "` + key + `"}}}}`,
		".cline/data/settings/cline_mcp_settings.json": `{"mcpServers": {"gh": {"command": "npx", "env": {"GITHUB_TOKEN": "` + key + `"}}}}`,
		".config/goose/config.yaml":                    "extensions:\n  developer:\n    type: builtin\n    name: developer\n  gh:\n    type: stdio\n    name: gh\n    cmd: npx\n    envs: {GITHUB_TOKEN: \"" + key + "\"}\n",
	}
	for p, c := range files {
		os.MkdirAll(filepath.Dir(filepath.Join(home, p)), 0o755)
		os.WriteFile(filepath.Join(home, p), []byte(c), 0o600)
	}
	found := map[string]MCPEntry{}
	for _, c := range MCPConfigs(home) {
		es, err := ListMCP(c)
		if err != nil {
			t.Fatalf("%s: %v", c.Path, err)
		}
		for _, e := range es {
			if e.Name == "off" || e.Name == "developer" {
				t.Errorf("%s: %s is not a server of its own", c.App, e.Name)
			}
			found[c.App] = e
		}
	}
	for _, app := range []string{"opencode", "Zed", "Amp", "Junie", "Cline", "goose"} {
		e := found[app]
		if len(e.Keys) != 1 || len(e.Doubts) != 0 {
			t.Errorf("%s: %+v", app, e)
		}
		wantMove := app == "Amp" || app == "Junie" || app == "Cline"
		if e.Move != wantMove {
			t.Errorf("%s: move %v, why %q", app, e.Move, e.Why)
		}
	}
	// Moving a key where the format allows it.
	srv, err := ScanMCP(filepath.Join(home, ".junie/mcp/mcp.json"))
	if err != nil || len(srv) != 1 {
		t.Fatalf("%v %v", srv, err)
	}
	out, err := MoveMCP(files[".junie/mcp/mcp.json"], "/opt/ocluso", []string{"mcp-run", "--"}, srv, map[string]string{key: "GITHUB_TOKEN"})
	if err != nil || strings.Contains(out, key) || !strings.Contains(out, "{{ocluso:GITHUB_TOKEN}}") {
		t.Errorf("%v %s", err, out)
	}
	srv, err = ScanMCP(filepath.Join(home, ".config/amp/settings.json"))
	if err != nil || len(srv) != 1 || srv[0].Reason != "" {
		t.Fatalf("amp: %v %v", srv, err)
	}
	if _, err := ScanMCP(filepath.Join(home, ".config/zed/settings.json")); err == nil {
		t.Error("Zed's settings have comments: the file must be left to the user")
	}
	// ocluso's own entries are recognised in every shape.
	bin := filepath.Join(home, "ocluso")
	os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)
	oo := Options{Home: home, Bin: bin, ConfigDir: filepath.Join(home, ".config", "ocluso"), Only: []string{"opencode", "goose", "zed", "amp"}}
	for _, p := range []string{".config/opencode/opencode.json", ".config/goose/config.yaml", ".config/zed/settings.json", ".config/amp/settings.json"} {
		os.Remove(filepath.Join(home, p))
	}
	runPlan(t, oo, PlanSetup, true)
	if !oo.each("opencode") || !oo.each("goose") || !oo.each("zed") || !oo.each("amp") {
		t.Error("ocluso's own entry is not recognised")
	}
}

// A list under "extensions" must not get a named entry: the file would be broken.
func TestGooseExtensionsThatAreNoMapping(t *testing.T) {
	for _, src := range []string{"extensions:\n- a\n- b\n", "extensions:\n  - a\n", "extensions: text\n"} {
		if out, _, err := gooseAdd(src, "/x/ocluso", newKeySet(nil)); err == nil {
			t.Errorf("%q became %q", src, out)
		}
	}
	for _, src := range []string{"extensions:\nother: 1\n", "other: 1\n", "other: 1"} {
		ck := newKeySet(nil)
		out, _, err := gooseAdd(src, "/x/ocluso", ck)
		if err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		if o, _, err := parseYAML(out); err != nil || o.M["extensions"].(*Obj).M["ocluso"] == nil {
			t.Errorf("%q became %q: %v", src, out, err)
		}
		if back, ok := gooseRemove(out, ck); !ok || back != src {
			t.Errorf("%q came back as %q", src, back)
		}
	}
}
