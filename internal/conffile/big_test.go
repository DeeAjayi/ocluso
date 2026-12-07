package conffile

import (
	"strings"
	"testing"
	"time"
)

// The largest file that is read (1 MB) must not keep a command waiting.
func TestLargeFilesAreQuick(t *testing.T) {
	fill := func(s string) string { return strings.Repeat(s, (1<<20)/len(s)) }
	for _, c := range [][2]string{
		{JSON, `{"a": [` + fill(`"x",`) + `]}`}, {JSON, fill("[")},
		{YAML, fill("a: b\n")}, {YAML, fill("- ")}, {YAML, fill("a: 'b\n")}, {YAML, "a: " + fill("[")}, {YAML, fill("a: {}\n")}, {YAML, fill("- \"\n")},
		{YAML, fill("a:\n ")}, {YAML, strings.Repeat("x ", 1<<19)}, {YAML, fill("a: |\n b\n")},
		{TOML, fill("a = 'b'\n")}, {TOML, "a = " + fill("[")}, {TOML, fill("a.")},
		{XML, "<a>" + fill("<b c='d'/>") + "</a>"}, {XML, fill("<b>")}, {XML, "<a " + fill("b='c' ") + "/>"}, {XML, fill("<b>x</b>")},
		{HCL, fill("a = \"b\"\n")}, {HCL, "a = " + fill("[")}, {HCL, "a = \"" + fill("${\"")}, {HCL, fill("a ")}, {HCL, fill("\"a\" ")}, {HCL, fill("+")},
		{Text, fill("a = b\n")}, {Text, fill("ocluso://a ")}, {NPM, fill("a=b\n")}, {NPM, fill("ocluso://a\n")},
	} {
		start := time.Now()
		if f, err := Parse(c[0], c[1]); err == nil {
			f.Refs()
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%s %.20q took %v", c[0], c[1], d)
		} else if testing.Verbose() {
			t.Logf("%s %.20q %v", c[0], c[1], d)
		}
	}
}
