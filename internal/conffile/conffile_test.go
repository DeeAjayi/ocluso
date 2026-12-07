package conffile

import (
	"encoding/json"
	"encoding/xml"
	"reflect"
	"strings"
	"testing"
)

const nasty = "a\"b\\c'd #e: {f} \u00e9\U0001f600 ${g} %{h} <&>\t,]"

func refs(t *testing.T, format, src string) map[string]string {
	t.Helper()
	f, err := Parse(format, src)
	if err != nil {
		t.Fatalf("%s: %v\n%s", format, err, src)
	}
	r, err := f.Refs()
	if err != nil {
		t.Fatalf("%s: %v\n%s", format, err, src)
	}
	return r
}

func fill(t *testing.T, format, src, val string) string {
	t.Helper()
	f, err := Parse(format, src)
	if err != nil {
		t.Fatal(err)
	}
	out, forms, err := f.Fill(map[string]string{"K": val})
	if err != nil {
		t.Fatalf("%s: %v", format, err)
	}
	if len(forms["K"]) == 0 || !strings.Contains(out, forms["K"][0]) {
		t.Fatalf("%s: the written form is needed for masking", format)
	}
	return out
}

func TestRefs(t *testing.T) {
	for _, c := range []struct {
		format, src string
		want        map[string]string
	}{
		{JSON, `{"a": {"b": "ocluso://K"}, "l": [{"t": "ocluso://X"}, {"t": "ocluso://K"}], "n": 1.5e3, "z": null} // ocluso://no`,
			map[string]string{"a.b": "K", "l[].t": "K", "l[].t (2)": "X"}},
		{YAML, "a:\n  b: ocluso://K # ocluso://no\n# ocluso://no\nl:\n- t: 'ocluso://X'\n- \"ocluso://K\"\nx: &a ocluso://K\ntext: |\n  key: value\n  - x\n\n  more\nlast: !!str ocluso://K\n",
			map[string]string{"a.b": "K", "l[].t": "X", "l[]": "K", "x": "K", "last": "K"}},
		{TOML, "top = 'ocluso://K'\n[a.\"b c\"]\nk = [ \"x\", # ocluso://no\n \"ocluso://K\" ]\nt = { u = \"ocluso://X\", v = 1979-05-27 }\nm = \"\"\"\n[no]\nq = 1\"\"\"\n[[z]]\nk = \"ocluso://K\"\r\n",
			map[string]string{"top": "K", "a.b c.k[]": "K", "a.b c.t.u": "X", "z[].k": "K"}},
		{XML, `<?xml version="1.0"?><!-- ocluso://no --><c><add key="Api" value="ocluso://K"/><p> ocluso://X </p></c>`,
			map[string]string{"c.add[Api]@value": "K", "c.p": "X"}},
		{HCL, "# ocluso://no\nk = \"ocluso://K\"\nh = <<EOT\nx = \"${\nEOT\nb \"c\" {\n  l = [\"a\", \"ocluso://X\"]\n  m = { n = \"ocluso://K\", \"o\" : \"ocluso://X\" }\n  s = \"${f(\"x}\")}\"\n}\n",
			map[string]string{"k": "K", "b.c.l[]": "X", "b.c.m.n": "K", "b.c.m.o": "X"}},
		{Text, "; ocluso://no\n[s]\nk = ocluso://K\nq=\"ocluso://X\"\nrequirepass ocluso://K\nh:5432:db:u:ocluso://X\n  proxy_set_header ocluso://K;\n",
			map[string]string{"s.k": "K", "s.q": "X", "s.requirepass": "K", "s.h": "X", "s.proxy_set_header": "K"}},
		{NPM, "; ocluso://no\n//r.example/:_authToken=ocluso://K\n", map[string]string{"//r.example/:_authToken": "K"}},
	} {
		if got := refs(t, c.format, c.src); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.format, got, c.want)
		}
	}
}

// Where the program would not get exactly the key, it is an error.
func TestUnusableRefs(t *testing.T) {
	for _, c := range [][2]string{
		{JSON, `{"u": "http://x/ocluso://K"}`}, {JSON, `{"ocluso://K": 1}`}, {JSON, `{"a": "OCLUSO://K"}`},
		{YAML, "a: |\n  ocluso://K\n"}, {YAML, "a: [ocluso://K]\n"}, {YAML, "a: {b: ocluso://K}\n"}, {YAML, "a: foo\n  - ocluso://K\n"},
		{YAML, "a: ocluso://K\n  more\n"}, {YAML, "a:\n  ocluso://K\n"}, {YAML, "a: !vault ocluso://K\n"}, {YAML, "ocluso://K: 1\n"},
		{YAML, "a: \"x\n  b: ocluso://K\n  \"\n"}, {YAML, "? x\n: ocluso://K\n"}, {YAML, "a: b\rc: ocluso://K\n"}, {YAML, "a: ocluso://K extra\n"},
		{TOML, "a = \"\"\"ocluso://K\"\"\"\n"}, {TOML, "\"ocluso://K\" = 1\n"},
		{XML, `<a><![CDATA[ocluso://K]]></a>`}, {XML, `<a>x<b/>ocluso://K</a>`},
		{HCL, "a = \"x${\"ocluso://K\"}\"\n"}, {HCL, "a = \"ocluso://K\" == b\n"}, {HCL, "a = <<E\nocluso://K\nE\n"},
		{Text, "u=postgres://me:ocluso://K@host\n"}, {Text, "a = x \\\n ocluso://K\n"}, {Text, "a=\"ocluso://K\n"},
	} {
		f, err := Parse(c[0], c[1])
		if err != nil {
			continue
		}
		if r, err := f.Refs(); err == nil {
			t.Errorf("%s %q: accepted %v", c[0], c[1], r)
		}
	}
}

func TestFill(t *testing.T) {
	var j struct{ A struct{ B string } }
	if err := json.Unmarshal([]byte(fill(t, JSON, `{"a": {"b": "ocluso://K"}}`, nasty)), &j); err != nil || j.A.B != nasty {
		t.Errorf("json: %v", err)
	}
	var x struct {
		V string `xml:"v,attr"`
		P string `xml:"p"`
	}
	if err := xml.Unmarshal([]byte(fill(t, XML, `<a v='ocluso://K'><p> ocluso://K </p></a>`, nasty)), &x); err != nil || x.V != nasty || strings.TrimSpace(x.P) != nasty {
		t.Errorf("xml: %v", err)
	}
	// As written; real YAML, TOML and HCL readers were tried with such text.
	esc := `"a\"b\\c'd #e: {f} \` + `u00e9\` + `U0001f600 ${g} %{h} <&>\t,]"`
	if got := fill(t, YAML, "a: 'ocluso://K' # c\r\nb: 1\r\n", nasty); got != "a: "+esc+" # c\r\nb: 1\r\n" {
		t.Errorf("yaml: %q", got)
	}
	if got := fill(t, TOML, "a = 'ocluso://K'\n", nasty); got != "a = "+esc+"\n" {
		t.Errorf("toml: %q", got)
	}
	if got := fill(t, HCL, "a = \"ocluso://K\"\n", nasty); got != "a = "+strings.NewReplacer("${", "$${", "%{", "%%{").Replace(esc)+"\n" {
		t.Errorf("hcl: %q", got)
	}
	if got := fill(t, Text, "a = ocluso://K\n", "abc/d+e=="); got != "a = abc/d+e==\n" {
		t.Errorf("text: %q", got)
	}
	src := map[string]string{Text: "a = ocluso://K", NPM: "a=ocluso://K", JSON: `{"a":"ocluso://K"}`, YAML: "a: ocluso://K"}
	for format, val := range map[string]string{Text: "a;b", NPM: "a b", JSON: "a\nb", YAML: "a\x00b"} {
		f, _ := Parse(format, src[format])
		if _, _, err := f.Fill(map[string]string{"K": val}); err == nil || strings.Contains(err.Error(), val) {
			t.Errorf("%s: %v", format, err)
		}
	}
	f, _ := Parse(Text, "h:1:ocluso://K")
	if _, _, err := f.Fill(map[string]string{"K": "a:b"}); err == nil {
		t.Error("a colon in a field between colons")
	}
}

func TestReplaceKeepsTheRest(t *testing.T) {
	f, _ := Parse(YAML, "# c\r\npassword: 'abc' # d\r\nother:   x\r\n")
	out, err := f.Replace(map[int]string{0: "K"})
	if err != nil || out != "# c\r\npassword: 'ocluso://K' # d\r\nother:   x\r\n" {
		t.Errorf("%v %q", err, out)
	}
	f, _ = Parse(YAML, "a: 0123\nb: yes\nc: 2024-01-01\nd: \"x\"\n")
	for i, v := range f.Values {
		if (v.Problem == "") != (i == 3) {
			t.Errorf("line %d: an unquoted number, date or yes is not a string", v.Line)
		}
	}
}

// Whatever the input: no panic and no endless loop.
func FuzzParse(f *testing.F) {
	for _, s := range []string{"a: [b", "a: 'x\n", "- - - a", "a = \"${", "<a b='", "{\"a\":", "a = [[", "[a", "\"\\", "a: &b", "-", "%", "a: |", "<<E\n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, format := range []string{JSON, YAML, TOML, XML, HCL, Text, NPM} {
			p, err := Parse(format, s)
			if err != nil {
				continue
			}
			if _, err := p.Refs(); err != nil {
				continue
			}
			v := map[string]string{}
			for _, x := range p.Values {
				v[x.Token] = "value"
			}
			p.Fill(v)
		}
	})
}
