package codekeys

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func put(t *testing.T, dir, name, text string) {
	t.Helper()
	p := filepath.Join(dir, name)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func names(us []Use) string {
	var out []string
	for _, u := range us {
		out = append(out, u.Name)
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

func all(string) bool { return true }

func TestLanguages(t *testing.T) {
	for file, c := range map[string][2]string{
		"a.ts":      {"const k = process.env.JS_DOT!;\nconst b = process.env['JS_IDX'];\nconst {\n  JS_TAKE,\n  JS_AS: x,\n} = process.env;\n", "JS_AS JS_DOT JS_IDX JS_TAKE"},
		"b.mjs":     {`Deno.env.get("DENO_KEY"); import.meta.env.META_KEY; process.env?.OPT_KEY`, "DENO_KEY META_KEY OPT_KEY"},
		"c.py":      {"a = os.environ[\"PY_A\"]\nb = os.getenv('PY_B')\nc = os.environ.get( 'PY_C', '')\nd = config('PY_D')\ne = env.str('PY_E')\n# os.getenv('NOTE')\n", "PY_A PY_B PY_C PY_D PY_E"},
		"d.rb":      {"ENV['RB_A']\nENV.fetch(\"RB_B\") { nil }\n", "RB_A RB_B"},
		"e.go":      {"os.Getenv(\"GO_A\")\nv, ok := os.LookupEnv(\"GO_B\")\n", "GO_A GO_B"},
		"f.rs":      {"std::env::var(\"RS_A\")?; env!(\"RS_B\");", "RS_A RS_B"},
		"g.php":     {"<?php getenv('PHP_A'); env('PHP_B', null); $_ENV['PHP_C'];", "PHP_A PHP_B PHP_C"},
		"h.java":    {"System.getenv(\"JAVA_A\");", "JAVA_A"},
		"i.cs":      {"Environment.GetEnvironmentVariable(\"CS_A\")", "CS_A"},
		"j.exs":     {"System.get_env(\"EX_A\")\nSystem.fetch_env!(\"EX_B\")", "EX_A EX_B"},
		"k.prisma":  {"url = env(\"PRISMA_A\")", "PRISMA_A"},
		"l.swift":   {"ProcessInfo.processInfo.environment[\"SW_A\"]", "SW_A"},
		"p.ts":      {"env.WORKER_KEY; process.env.SET_KEY = 'x'; delete process.env.GONE_KEY; process.env.ELSE_KEY || 'dev'; process.env.EMPTY_KEY ?? ''; f(process.env.ARG_KEY, 'x'); if (process.env.CMP_KEY === 'x') {}", "ARG_KEY CMP_KEY EMPTY_KEY WORKER_KEY"},
		"q.py":      {"os.getenv('HAS_ELSE', 'dev')\nos.getenv('NO_ELSE', '')\nos.environ['SET'] = x", "NO_ELSE"},
		"r.go":      {"type C struct {\n\tK string `json:\"k\" env:\"TAG_KEY,required\"`\n}", "TAG_KEY"},
		"s.svelte":  {"import { SVELTE_KEY } from '$env/static/private';", "SVELTE_KEY"},
		"m.test.ts": {"process.env.TEST_ONLY", ""},
		"n.txt":     {"process.env.TEXT", ""},
		"o.js":      {"process.env[name]; env(lower); myprocess.envX.NOPE; config(\"lower\")", ""},
	} {
		d := t.TempDir()
		put(t, d, file, c[0])
		if us, whole := Scan(d, all); names(us) != c[1] || !whole {
			t.Errorf("%s: %q, want %q", file, names(us), c[1])
		}
	}
}

func TestPlaces(t *testing.T) {
	d := t.TempDir()
	put(t, d, "src/pay.ts", "\nprocess.env.PAY_KEY\nprocess.env.PAY_KEY\nprocess.env.NO\n")
	for _, p := range []string{"node_modules/x/a.js", "tests/a.py", ".next/a.js", "vendor/a.go", "examples/a.ts"} {
		put(t, d, p, "process.env.OTHER_KEY; os.getenv('OTHER_KEY')")
	}
	put(t, d, "sub/a.js", "process.env.NESTED_KEY") // a repository of its own
	put(t, d, "sub/.git/HEAD", "x")
	put(t, d, "big.js", strings.Repeat("x\n", int(maxSize)/2+9)+"process.env.BIG_KEY")
	os.Symlink(filepath.Join(d, "node_modules/x/a.js"), filepath.Join(d, "link.js"))
	us, whole := Scan(d, func(n string) bool { return strings.HasSuffix(n, "_KEY") })
	if !whole || len(us) != 1 || us[0] != (Use{"PAY_KEY", filepath.Join("src", "pay.ts"), 2}) {
		t.Errorf("%+v %v", us, whole)
	}
}

func TestLimits(t *testing.T) {
	d := t.TempDir()
	old := maxFiles
	maxFiles = 5
	defer func() { maxFiles = old }()
	for _, n := range strings.Split("abcdefghij", "") {
		put(t, d, n+".js", "x")
	}
	if _, whole := Scan(d, all); whole {
		t.Error("says it looked at everything")
	}
	put(t, t.TempDir(), "x", "")
	start := time.Now()
	d = t.TempDir() // text made to be slow
	put(t, d, "a.js", strings.Repeat("{A,", 150000)+"env")
	put(t, d, "b.js", "env "+strings.Repeat("{ ", 200000))
	Scan(d, all)
	if time.Since(start) > 3*time.Second {
		t.Error(time.Since(start))
	}
}
