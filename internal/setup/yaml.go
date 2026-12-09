package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// goose keeps its settings in YAML. Two small tools for that one file:
//
//   - parseYAML reads the plain subset that goose writes (block mappings and
//     lists, quoted and plain text, [a, b] and {a: b}). It only reads. Anything
//     else is an error: a server must not be called safe because its entry
//     was misread.
//   - gooseAdd and gooseRemove put one extension entry into the "extensions:"
//     mapping, as whole lines, and take exactly those lines out again. The
//     user's comments and layout are not touched. goose writes the file again
//     itself when its settings change, and then drops comments, so no markers
//     are used: the entry is recognised by what it runs.

var errYAML = errors.New("it is not written in a way ocluso knows")

type yline struct {
	indent int
	text   string
}

type yparser struct {
	ls    []yline
	i     int
	depth int
}

// yamlComment cuts a # comment off a line.
func yamlComment(line string) (body, comment string) {
	quote := byte(0)
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case quote == '"' && c == '\\':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			if i == 0 || strings.IndexByte(" \t[{,:-", line[i-1]) >= 0 {
				quote = c
			}
		case c == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t'):
			return line[:i], line[i:]
		}
	}
	return line, ""
}

// parseYAML returns the document and the text of its comments.
func parseYAML(src string) (*Obj, string, error) {
	if !utf8.ValidString(src) || strings.Contains(src, "\x00") {
		return nil, "", errYAML
	}
	src = strings.ReplaceAll(strings.TrimPrefix(src, "\xef\xbb\xbf"), "\r\n", "\n")
	var ls []yline
	var comments strings.Builder
	for _, raw := range strings.Split(src, "\n") {
		body, cm := yamlComment(raw)
		if cm != "" {
			comments.WriteString(cm + "\n")
		}
		t := strings.TrimLeft(body, " ")
		if strings.TrimSpace(t) == "" {
			continue
		}
		if strings.HasPrefix(t, "\t") {
			return nil, "", errYAML
		}
		t = strings.TrimRight(t, " \t")
		if t == "---" && len(ls) == 0 {
			continue
		}
		if t == "---" || t == "..." || strings.HasPrefix(t, "%") {
			return nil, "", errYAML
		}
		ls = append(ls, yline{len(body) - len(strings.TrimLeft(body, " ")), t})
	}
	if len(ls) == 0 {
		return NewObj(), comments.String(), nil
	}
	p := &yparser{ls: ls}
	if ls[0].indent != 0 {
		return nil, "", errYAML
	}
	v, err := p.block(-1)
	if err != nil || p.i < len(ls) {
		return nil, "", errYAML
	}
	o, ok := v.(*Obj)
	if !ok {
		return nil, "", errYAML
	}
	return o, comments.String(), nil
}

func isSeqLine(t string) bool { return t == "-" || strings.HasPrefix(t, "- ") }

// block parses the node that starts at the current line.
func (p *yparser) block(parent int) (any, error) {
	if p.depth++; p.depth > maxDepth {
		return nil, errYAML
	}
	defer func() { p.depth-- }()
	l := p.ls[p.i]
	if l.indent <= parent {
		return nil, errYAML
	}
	ind := l.indent
	if isSeqLine(l.text) {
		var out []any
		for p.i < len(p.ls) && p.ls[p.i].indent == ind && isSeqLine(p.ls[p.i].text) {
			l := p.ls[p.i]
			rest := strings.TrimLeft(l.text[1:], " ")
			if rest == "" {
				p.i++
				if p.i < len(p.ls) && p.ls[p.i].indent > ind {
					v, err := p.block(ind)
					if err != nil {
						return nil, err
					}
					out = append(out, v)
				} else {
					out = append(out, nil)
				}
				continue
			}
			p.ls[p.i] = yline{ind + len(l.text) - len(rest), rest}
			if _, _, ok := splitYAMLKey(rest); ok && !strings.HasPrefix(rest, "[") && !strings.HasPrefix(rest, "{") {
				v, err := p.block(ind)
				if err != nil {
					return nil, err
				}
				out = append(out, v)
				continue
			}
			v, err := yamlScalarOrFlow(rest)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
			p.i++
		}
		if out == nil {
			out = []any{}
		}
		return out, nil
	}
	o := NewObj()
	for p.i < len(p.ls) && p.ls[p.i].indent == ind {
		l := p.ls[p.i]
		if isSeqLine(l.text) {
			return nil, errYAML
		}
		key, rest, ok := splitYAMLKey(l.text)
		if !ok {
			return nil, errYAML
		}
		if _, dup := o.Get(key); dup {
			return nil, errYAML
		}
		p.i++
		if rest == "" {
			switch {
			case p.i < len(p.ls) && p.ls[p.i].indent > ind:
				v, err := p.block(ind)
				if err != nil {
					return nil, err
				}
				o.Set(key, v)
			case p.i < len(p.ls) && p.ls[p.i].indent == ind && isSeqLine(p.ls[p.i].text): // a list as deep as its key
				v, err := p.block(ind - 1)
				if err != nil {
					return nil, err
				}
				o.Set(key, v)
			default:
				o.Set(key, nil)
			}
			continue
		}
		v, err := yamlScalarOrFlow(rest)
		if err != nil {
			return nil, err
		}
		o.Set(key, v)
	}
	if p.i < len(p.ls) && p.ls[p.i].indent > ind {
		return nil, errYAML
	}
	return o, nil
}

// splitYAMLKey splits "key: rest".
func splitYAMLKey(t string) (key, rest string, ok bool) {
	if t == "" {
		return "", "", false
	}
	if t[0] == '"' || t[0] == '\'' {
		end := -1
		for i := 1; i < len(t); i++ {
			if t[i] == '\\' && t[0] == '"' {
				i++
			} else if t[i] == t[0] {
				if t[0] == '\'' && i+1 < len(t) && t[i+1] == '\'' {
					i++
					continue
				}
				end = i
				break
			}
		}
		if end < 0 {
			return "", "", false
		}
		k, err := yamlQuoted(t[:end+1])
		after := t[end+1:]
		if err != nil || !strings.HasPrefix(after, ":") || len(after) > 1 && after[1] != ' ' {
			return "", "", false
		}
		return k, strings.TrimSpace(after[1:]), true
	}
	if strings.ContainsAny(t[:1], "[{&*!|>%@`?") {
		return "", "", false
	}
	if strings.HasSuffix(t, ":") && !strings.Contains(t[:len(t)-1], ": ") {
		return t[:len(t)-1], "", true
	}
	i := strings.Index(t, ": ")
	if i <= 0 {
		return "", "", false
	}
	return t[:i], strings.TrimSpace(t[i+2:]), true
}

func yamlQuoted(s string) (string, error) {
	if len(s) < 2 || s[len(s)-1] != s[0] {
		return "", errYAML
	}
	if s[0] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'"), nil
	}
	var out string
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return "", errYAML
	}
	return out, nil
}

var yamlNumRe = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][-+]?[0-9]+)?$`)

func yamlPlain(s string) any {
	switch s {
	case "true", "True", "TRUE":
		return true
	case "false", "False", "FALSE":
		return false
	case "null", "Null", "NULL", "~":
		return nil
	}
	if yamlNumRe.MatchString(s) {
		return json.Number(s)
	}
	return s
}

func yamlScalarOrFlow(s string) (any, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if s[0] == '[' || s[0] == '{' {
		f := &yflow{s: s}
		v, err := f.value()
		if err != nil {
			return nil, err
		}
		f.ws()
		if f.pos != len(f.s) {
			return nil, errYAML
		}
		return v, nil
	}
	return yamlLeaf(s)
}

func yamlLeaf(s string) (any, error) {
	switch s[0] {
	case '"', '\'':
		return yamlQuoted(s)
	case '&', '*', '!', '|', '>', '%', '@', '`':
		return nil, errYAML
	}
	if strings.Contains(s, ": ") || strings.HasSuffix(s, ":") {
		return nil, errYAML
	}
	return yamlPlain(s), nil
}

// yflow reads [a, b] and {a: b}.
type yflow struct {
	s     string
	pos   int
	depth int
}

func (f *yflow) ws() {
	for f.pos < len(f.s) && f.s[f.pos] == ' ' {
		f.pos++
	}
}

func (f *yflow) value() (any, error) {
	if f.depth++; f.depth > maxDepth {
		return nil, errYAML
	}
	defer func() { f.depth-- }()
	f.ws()
	if f.pos >= len(f.s) {
		return nil, errYAML
	}
	switch f.s[f.pos] {
	case '[':
		f.pos++
		out := []any{}
		for {
			f.ws()
			if f.pos < len(f.s) && f.s[f.pos] == ']' {
				f.pos++
				return out, nil
			}
			v, err := f.value()
			if err != nil {
				return nil, err
			}
			out = append(out, v)
			f.ws()
			if f.pos < len(f.s) && f.s[f.pos] == ',' {
				f.pos++
			} else if f.pos >= len(f.s) || f.s[f.pos] != ']' {
				return nil, errYAML
			}
		}
	case '{':
		f.pos++
		o := NewObj()
		for {
			f.ws()
			if f.pos < len(f.s) && f.s[f.pos] == '}' {
				f.pos++
				return o, nil
			}
			k, err := f.item(true)
			if err != nil {
				return nil, err
			}
			ks, _ := k.(string)
			if _, dup := o.Get(ks); dup {
				return nil, errYAML
			}
			f.ws()
			var v any
			if f.pos < len(f.s) && f.s[f.pos] == ':' {
				f.pos++
				if v, err = f.value(); err != nil {
					return nil, err
				}
			}
			o.Set(ks, v)
			f.ws()
			if f.pos < len(f.s) && f.s[f.pos] == ',' {
				f.pos++
			} else if f.pos >= len(f.s) || f.s[f.pos] != '}' {
				return nil, errYAML
			}
		}
	}
	return f.item(false)
}

// item reads one quoted or plain word.
func (f *yflow) item(key bool) (any, error) {
	f.ws()
	if f.pos >= len(f.s) {
		return nil, errYAML
	}
	if q := f.s[f.pos]; q == '"' || q == '\'' {
		end := -1
		for i := f.pos + 1; i < len(f.s); i++ {
			if f.s[i] == '\\' && q == '"' {
				i++
			} else if f.s[i] == q {
				if q == '\'' && i+1 < len(f.s) && f.s[i+1] == '\'' {
					i++
					continue
				}
				end = i
				break
			}
		}
		if end < 0 {
			return nil, errYAML
		}
		v, err := yamlQuoted(f.s[f.pos : end+1])
		f.pos = end + 1
		return v, err
	}
	start := f.pos
	for f.pos < len(f.s) && !strings.ContainsRune(",]}", rune(f.s[f.pos])) && !(f.s[f.pos] == ':' && (f.pos+1 >= len(f.s) || f.s[f.pos+1] == ' ')) {
		f.pos++
	}
	w := strings.TrimSpace(f.s[start:f.pos])
	if w == "" || strings.ContainsAny(w[:1], "[{&*!|>%@`") {
		return nil, errYAML
	}
	if key {
		return w, nil
	}
	return yamlPlain(w), nil
}

// --- the extension entry ---------------------------------------------------------

var (
	extensionsRe = regexp.MustCompile(`^extensions\s*:`)
	extBlockRe   = regexp.MustCompile(`^extensions:[ \t]*(?:#.*)?$`)
)

// gooseEntry is what ocluso puts under "extensions:", at indent c.
func gooseEntry(bin string, c int) []string {
	in, in2 := strings.Repeat(" ", c), strings.Repeat(" ", 2*c)
	return []string{
		in + "ocluso:",
		in2 + "type: stdio",
		in2 + "name: ocluso",
		in2 + "enabled: true",
		in2 + "cmd: " + quoteJSON(bin),
		in2 + `args: ["mcp"]`,
		in2 + `envs: {OCLUSO_AGENT: "goose"}`,
		in2 + "timeout: 360", // seconds; the user needs longer than the default to make a key
	}
}

func gooseSnippet(bin string) string {
	return "extensions:\n" + strings.Join(gooseEntry(bin, 2), "\n")
}

type ylines struct {
	l     []string
	eol   string
	endNL bool
}

func splitYLines(src string) *ylines {
	y := &ylines{eol: "\n"}
	if strings.Contains(src, "\r\n") {
		y.eol = "\r\n"
	}
	y.l = strings.Split(src, y.eol)
	if y.l[len(y.l)-1] == "" {
		y.l, y.endNL = y.l[:len(y.l)-1], true
	}
	return y
}

func (y *ylines) String() string {
	s := strings.Join(y.l, y.eol)
	if y.endNL && len(y.l) > 0 {
		s += y.eol
	}
	return s
}

func lineIndent(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }

func blankOrNote(s string) bool {
	t := strings.TrimSpace(s)
	return t == "" || strings.HasPrefix(t, "#")
}

// extensionsAt finds the "extensions:" line and where its lines end.
func (y *ylines) extensionsAt() (at, end int, err error) {
	at = -1
	for i, l := range y.l {
		if extensionsRe.MatchString(l) {
			if at >= 0 {
				return 0, 0, errors.New("it lists \"extensions\" twice; add the entry by hand")
			}
			if !extBlockRe.MatchString(l) {
				return 0, 0, errors.New("\"extensions\" is written in one line; add the entry by hand")
			}
			at = i
		}
	}
	if at < 0 {
		return -1, 0, nil
	}
	end = len(y.l)
	for i := at + 1; i < len(y.l); i++ {
		if !blankOrNote(y.l[i]) && lineIndent(y.l[i]) == 0 && !strings.HasPrefix(y.l[i], "- ") {
			end = i
			break
		}
	}
	return at, end, nil
}

// childIndent is how far the entries under "extensions:" are indented.
func (y *ylines) childIndent(at, end int) int {
	for _, l := range y.l[at+1 : end] {
		if !blankOrNote(l) {
			return lineIndent(l)
		}
	}
	return 2
}

// entryAt finds our entry's lines [from, to) among those of "extensions:".
func (y *ylines) entryAt(at, end, c int) (from, to int) {
	from = -1
	key := strings.Repeat(" ", c) + "ocluso:"
	for i := at + 1; i < end; i++ {
		if from < 0 {
			if strings.HasPrefix(y.l[i], key) && strings.TrimSpace(y.l[i][len(key):]) == "" || strings.HasPrefix(y.l[i], key+" #") {
				from = i
			}
			continue
		}
		if !blankOrNote(y.l[i]) && lineIndent(y.l[i]) <= c {
			to = i
			break
		}
	}
	if from < 0 {
		return -1, -1
	}
	if to <= from {
		to = end
	}
	for to > from+1 && blankOrNote(y.l[to-1]) { // blank lines and comments after it belong to what follows
		to--
	}
	return from, to
}

// runsOcluso reports whether the entry's lines start ocluso.
func runsOcluso(lines []string) bool {
	for _, l := range lines {
		if t, ok := strings.CutPrefix(strings.TrimSpace(l), "cmd:"); ok {
			t, _ = yamlComment(t)
			if v, err := yamlLeaf(strings.TrimSpace(t)); err == nil {
				s, _ := v.(string)
				return filepath.Base(s) == "ocluso"
			}
		}
	}
	return false
}

// gooseAdd puts ocluso's extension into goose's config.yaml.
func gooseAdd(src, bin string, ck *keySet) (string, string, error) {
	if src != "" {
		o, _, err := parseYAML(src)
		if err != nil {
			return "", "", fmt.Errorf("goose's settings can't be changed safely: %v. Add this by hand:\n%s", err, gooseSnippet(bin))
		}
		if _, isMap := o.M["extensions"].(*Obj); !isMap && o.M["extensions"] != nil {
			return "", "", fmt.Errorf("\"extensions\" in goose's settings is not a list of named entries; add this by hand:\n%s", gooseSnippet(bin))
		}
	}
	if src == "" {
		ck.add("extensions")
		return gooseSnippet(bin) + "\n", "", nil
	}
	y := splitYLines(src)
	at, end, err := y.extensionsAt()
	if err != nil {
		return "", "", fmt.Errorf("%v:\n%s", err, gooseSnippet(bin))
	}
	if at < 0 {
		ck.add("extensions")
		y.l = append(y.l, "extensions:")
		y.l = append(y.l, gooseEntry(bin, 2)...)
		return y.String(), "", nil
	}
	c := y.childIndent(at, end)
	entry := gooseEntry(bin, c)
	from, to := y.entryAt(at, end, c)
	if from < 0 {
		y.l = append(y.l[:at+1], append(entry, y.l[at+1:]...)...)
		return y.String(), "", nil
	}
	if strings.Join(y.l[from:to], "\n") == strings.Join(entry, "\n") {
		return src, "", nil
	}
	if !runsOcluso(y.l[from:to]) {
		return src, "an extension named \"ocluso\" already exists; left unchanged", nil
	}
	y.l = append(y.l[:from], append(entry, y.l[to:]...)...)
	return y.String(), "", nil
}

// gooseRemove takes our entry out again.
func gooseRemove(src string, ck *keySet) (string, bool) {
	y := splitYLines(src)
	at, end, err := y.extensionsAt()
	if err != nil || at < 0 {
		return src, false
	}
	c := y.childIndent(at, end)
	from, to := y.entryAt(at, end, c)
	if from < 0 || !runsOcluso(y.l[from:to]) {
		return src, false
	}
	y.l = append(y.l[:from], y.l[to:]...)
	end -= to - from
	if ck.has("extensions") && end == at+1 { // we made it, and nothing else is in it
		y.l = append(y.l[:at], y.l[at+1:]...)
	}
	return y.String(), true
}
