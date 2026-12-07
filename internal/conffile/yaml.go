package conffile

import (
	"regexp"
	"strings"
)

// YAML is followed line by line, by indentation. Only the everyday shapes are
// offered: "key: value" and "- value" on one line. Block text (| and >),
// {...} and [...], and values over several lines are stepped over whole, so
// nothing inside them is mistaken for a key. Anything else ends the reading.

const yamlOwnLine = "write it as key: ocluso://NAME on a line of its own"

var (
	yamlBlockRe = regexp.MustCompile(`^[|>][-+0-9]*[ \t]*(?:#.*)?$`)
	yamlPropRe  = regexp.MustCompile(`^(?:&[A-Za-z0-9_.-]+|![^\s\[\]{},<>]*)(?:[ \t]+|$)`)
	// Unquoted text that some YAML reader takes for a number, date, yes/no or null.
	yamlTypedRe = regexp.MustCompile(`(?i)^(?:[-+.]?[0-9][-+.0-9_:a-fA-FxXoOtTzZ ]*|[-+]?\.(?:inf|nan)|~|null|true|false|yes|no|on|off|y|n|=|<<)$`)
)

type yamlNode struct {
	col  int
	name string
	list bool
}

type yamlReader struct {
	*scanner
	lineEnd int // where the current line ends, without \r
	next    int // where the next line starts
	stack   []yamlNode
}

// line moves to the line at p.next. false = end of file.
func (y *yamlReader) line() bool {
	if y.next >= len(y.s) {
		return false
	}
	y.pos = y.next
	end := len(y.s)
	y.next = end
	if i := strings.IndexByte(y.s[y.pos:], '\n'); i >= 0 {
		end = y.pos + i
		y.next = end + 1
	}
	if end > y.pos && y.s[end-1] == '\r' {
		end--
	}
	y.lineEnd = end
	return true
}

// peekLine returns the next line and its indentation.
func (y *yamlReader) peekLine() (l string, indent int, ok bool) {
	if y.next >= len(y.s) {
		return "", 0, false
	}
	l = y.s[y.next:]
	if i := strings.IndexByte(l, '\n'); i >= 0 {
		l = l[:i]
	}
	l = strings.TrimSuffix(l, "\r")
	return l, len(l) - len(strings.TrimLeft(l, " ")), true
}

func blank(l string) bool { return strings.TrimSpace(l) == "" }

// rest skips what may follow a value: nothing, or a comment.
func (y *yamlReader) rest(at int) bool {
	t := strings.TrimLeft(y.s[at:y.lineEnd], " \t")
	if t == "" {
		return true
	}
	from := y.lineEnd - len(t)
	if t[0] == '#' && from > at {
		y.f.skip(from, y.lineEnd)
		return true
	}
	return false
}

func (f *File) parseYAML() {
	y := &yamlReader{scanner: &scanner{f: f, s: f.Src}}
	if y.has("\ufeff") {
		y.next = 3
	}
	if strings.ContainsAny(f.Src, "\u0085\u2028\u2029\ufffe") || strings.Count(f.Src, "\r") != strings.Count(f.Src, "\r\n") {
		f.lost = "the file has unusual line breaks"
		return
	}
	for y.line() {
		l := y.s[y.pos:y.lineEnd]
		t := strings.TrimLeft(l, " ")
		col := len(l) - len(t)
		switch {
		case blank(l):
		case strings.TrimLeft(t, "\t")[0] == '#':
			f.skip(y.pos, y.lineEnd)
		case l == "---" || l == "..." || strings.HasPrefix(l, "--- #"):
			y.stack = nil
		case strings.HasPrefix(l, "%YAML") || strings.HasPrefix(l, "%TAG"):
		default:
			if why := y.item(y.pos+col, col); why != "" {
				f.lost = "ocluso can't follow this YAML from line " + itoa(f.line(y.pos)) + " on (" + why + ")"
				return
			}
		}
	}
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func (y *yamlReader) path() string {
	p := ""
	for _, n := range y.stack {
		if n.list {
			p += "[]"
		} else {
			p = join(p, n.name)
		}
	}
	return p
}

func (y *yamlReader) key() string {
	for i := len(y.stack) - 1; i >= 0; i-- {
		if !y.stack[i].list {
			return y.stack[i].name
		}
	}
	return ""
}

// item reads a line's dashes, key and value. A reason back means the reader
// is lost.
func (y *yamlReader) item(at, col int) string {
	for y.s[at] == '-' && (at+1 == y.lineEnd || y.s[at+1] == ' ') {
		for n := len(y.stack); n > 0 && (y.stack[n-1].col > col || y.stack[n-1].col == col && y.stack[n-1].list); n-- {
			y.stack = y.stack[:n-1]
		}
		y.stack = append(y.stack, yamlNode{col: col, list: true})
		if len(y.stack) > maxDepth {
			return "it is nested too deeply"
		}
		at++
		from := at
		for at < y.lineEnd && y.s[at] == ' ' {
			at++
		}
		if at == y.lineEnd || y.s[at] == '#' && at > from {
			y.rest(from)
			return ""
		}
		if y.s[at] == '\t' {
			return "a tab"
		}
		dash := col
		col += 1 + at - from
		if !y.isKey(at) && !(y.s[at] == '-' && (at+1 == y.lineEnd || y.s[at+1] == ' ')) {
			return y.value(at, dash)
		}
	}
	if y.s[at] == '\t' {
		return "a tab"
	}
	if !y.isKey(at) {
		// A value on the line after its key, or a file that is one value.
		parent := -1
		if n := len(y.stack); n > 0 {
			parent = y.stack[n-1].col
		}
		if parent >= col {
			return "a line without a key"
		}
		n := len(y.f.Values)
		why := y.value(at, parent)
		for i := n; i < len(y.f.Values); i++ {
			y.f.Values[i].Problem = yamlOwnLine
		}
		return why
	}
	name, after := y.readKey(at)
	for n := len(y.stack); n > 0 && y.stack[n-1].col >= col; n-- {
		y.stack = y.stack[:n-1]
	}
	y.stack = append(y.stack, yamlNode{col: col, name: name})
	if len(y.stack) > maxDepth {
		return "it is nested too deeply"
	}
	v := after
	for v < y.lineEnd && (y.s[v] == ' ' || y.s[v] == '\t') {
		v++
	}
	if v == y.lineEnd || y.s[v] == '#' && v > after {
		y.rest(after)
		return ""
	}
	return y.value(v, col)
}

func (y *yamlReader) isKey(at int) bool { _, after := y.readKey(at); return after > 0 }

// readKey reads "name:" at at. after is 0 if there is no key there.
func (y *yamlReader) readKey(at int) (name string, after int) {
	l := y.s[at:y.lineEnd]
	if l == "" {
		return "", 0
	}
	if q := l[0]; q == '"' || q == '\'' {
		end := closing(l, q)
		if end < 0 {
			return "", 0
		}
		rest := strings.TrimLeft(l[end+1:], " \t")
		if rest == ":" || strings.HasPrefix(rest, ": ") || strings.HasPrefix(rest, ":\t") {
			return l[1:end], y.lineEnd - len(rest) + 1
		}
		return "", 0
	}
	if strings.IndexByte("&*!|>%@`#{}[],?", l[0]) >= 0 {
		return "", 0
	}
	for i := 0; i < len(l); i++ {
		if l[i] == '#' && i > 0 && (l[i-1] == ' ' || l[i-1] == '\t') {
			return "", 0
		}
		if l[i] == ':' && (i+1 == len(l) || l[i+1] == ' ' || l[i+1] == '\t') {
			return strings.TrimRight(l[:i], " \t"), at + i + 1
		}
	}
	return "", 0
}

// closing finds the quote that ends the string starting at s[0].
func closing(s string, q byte) int {
	for i := 1; i < len(s); i++ {
		switch {
		case q == '"' && s[i] == '\\':
			i++
		case s[i] == q && q == '\'' && i+1 < len(s) && s[i+1] == '\'':
			i++
		case s[i] == q:
			return i
		}
	}
	return -1
}

// value reads the value at at. Lines that belong to it are indented further
// than parent.
func (y *yamlReader) value(at, parent int) string {
	tagged := false
	for {
		m := yamlPropRe.FindString(y.s[at:y.lineEnd])
		if m == "" {
			break
		}
		tagged = tagged || m[0] == '!' && strings.TrimSpace(m) != "!!str"
		at += len(m)
	}
	if at >= y.lineEnd {
		return ""
	}
	v := Value{Path: y.path(), Key: y.key(), start: at}
	if tagged {
		v.Problem = "it has a YAML tag (!...)"
	}
	l := y.s[at:y.lineEnd]
	switch c := l[0]; {
	case c == '#':
		y.rest(at - 1)
		return ""
	case yamlBlockRe.MatchString(l):
		y.more(parent, true)
		return ""
	case c == '&' || c == '!' || c == '|' || c == '>' || c == '@' || c == '`' || c == '%' || c == ',' || c == ']' || c == '}':
		return "an unexpected " + string(c)
	case c == '?' && (len(l) == 1 || l[1] == ' '):
		return "a ? key"
	case c == '"' || c == '\'':
		end := closing(y.s[at:], c)
		if end < 0 {
			return "a quote that is never closed"
		}
		v.end, v.quote = at+end+1, c
		for y.lineEnd < v.end {
			if !y.line() {
				return "a quote that is never closed"
			}
			v.Problem = "it spans several lines"
		}
		body := y.s[at+1 : v.end-1]
		if c == '\'' {
			v.Text = strings.ReplaceAll(body, "''", "'")
		} else if t, ok := unescape(body); ok {
			v.Text = t
		} else if v.Problem == "" {
			v.Problem = "it has an escape that can't be followed"
		}
		y.f.Values = append(y.f.Values, v)
		if !y.rest(v.end) {
			return "text after a closing quote"
		}
		if y.more(parent, false) {
			return "a line that goes on after a closing quote"
		}
		return ""
	case c == '{' || c == '[':
		return y.flow(at)
	case c == '*':
		return ""
	}
	end := len(l)
	for i := 1; i < len(l); i++ {
		if l[i] == '#' && (l[i-1] == ' ' || l[i-1] == '\t') {
			end = i
			y.f.skip(at+i, y.lineEnd)
			break
		}
	}
	t := strings.TrimRight(l[:end], " \t")
	if strings.Contains(t, ": ") || strings.HasSuffix(t, ":") || strings.Contains(t, ":\t") {
		return "two colons on a line"
	}
	v.Text, v.end = t, at+len(t)
	if v.Problem == "" && yamlTypedRe.MatchString(t) {
		v.Problem = "it is a number, date or yes/no to YAML; put quotes around it first"
	}
	i := len(y.f.Values)
	y.f.Values = append(y.f.Values, v)
	if end == len(l) && y.more(parent, false) {
		y.f.Values[i].Problem = "it spans several lines"
	}
	return ""
}

// more steps over the lines that belong to the value just read.
func (y *yamlReader) more(parent int, block bool) bool {
	any := false
	for {
		l, indent, ok := y.peekLine()
		if !ok {
			return any
		}
		if blank(l) {
			// Blank lines belong to it only if more of it follows; skipping
			// them does no harm either way.
			y.line()
			continue
		}
		if indent <= parent || parent < 0 && (strings.HasPrefix(l, "---") || strings.HasPrefix(l, "...")) ||
			!block && strings.HasPrefix(strings.TrimLeft(l, " \t"), "#") {
			return any
		}
		y.line()
		any = true
	}
}

// flow steps over {...} or [...], over as many lines as it takes.
func (y *yamlReader) flow(at int) string {
	depth, first := 0, y.f.line(at)
	for i := at; ; i++ {
		for i >= y.lineEnd {
			if !y.line() {
				return "a bracket that is never closed"
			}
			i = y.pos
		}
		switch c := y.s[i]; {
		case c == '{' || c == '[':
			depth++
		case c == '}' || c == ']':
			if depth--; depth == 0 {
				if !blank(strings.Trim(y.s[at:i+1], "{}[] \t\r\n")) {
					y.f.Unread = append(y.f.Unread, first)
				}
				if !y.rest(i + 1) {
					return "text after a closing bracket"
				}
				return ""
			}
		case (c == '"' || c == '\'') && (i == y.pos || strings.IndexByte(" \t{[,:", y.s[i-1]) >= 0):
			end := closing(y.s[i:], c)
			if end < 0 {
				return "a quote that is never closed"
			}
			for i += end; i >= y.lineEnd; {
				if !y.line() {
					return "a quote that is never closed"
				}
			}
		case c == '#' && (i == y.pos || y.s[i-1] == ' ' || y.s[i-1] == '\t'):
			y.f.skip(i, y.lineEnd)
			i = y.lineEnd - 1
		}
	}
}
