package conffile

import (
	"regexp"
	"strings"
)

var (
	hclIdent   = regexp.MustCompile(`^[\pL_][\pL\pN_-]*`)
	hclHeredoc = regexp.MustCompile(`^<<-?([\pL_][\pL\pN_-]*)\r?\n`)
)

// parseHCL reads Terraform's language as tokens. A string is a value if it is
// the whole expression: nothing but an opening or separating sign before it,
// and the end of the item after it.
func (f *File) parseHCL() error {
	p := &scanner{f: f, s: f.Src}
	if p.has("\ufeff") {
		p.pos = 3
	}
	type level struct {
		path  string
		close byte
	}
	stack := []level{{}}
	prev := byte('\n')    // the last token: a sign, 'a' for a name, 's' for a string, '0' for anything else
	var words []string    // names and strings since the line or item began
	attr := ""            // the attribute whose value is being read
	pending := -1         // a string value waiting for what follows it
	attrFrom, at := 0, "" // for Attrs
	settle := func(c byte) {
		if pending >= 0 && strings.IndexByte("\n,)]}", c) < 0 {
			p.f.Values[pending].Problem = "it is part of an expression"
		}
		pending = -1
	}
	endAttr := func() {
		if at != "" {
			f.Attrs[at] = strings.TrimSpace(f.Src[attrFrom:p.pos])
		}
		at = ""
	}
	for p.pos < len(p.s) {
		top := &stack[len(stack)-1]
		c := p.peek()
		switch {
		case c == ' ' || c == '\t' || c == '\r':
			p.pos++
		case c == '#' || p.has("//"):
			if len(stack) == 1 || top.close == '}' {
				endAttr()
			}
			from := p.pos
			if i := strings.IndexByte(p.s[p.pos:], '\n'); i >= 0 {
				p.pos += i
			} else {
				p.pos = len(p.s)
			}
			p.f.skip(from, p.pos)
		case p.has("/*"):
			if !p.to("*/") {
				return p.bad("a comment is never closed")
			}
		case c == '\n':
			settle(c)
			if top.close != ')' && top.close != ']' {
				endAttr()
				words, attr, prev = nil, "", '\n'
			}
			p.pos++
		case c == '"':
			start := p.pos
			text, plain, err := p.hclString()
			if err != nil {
				return err
			}
			settle('s')
			in := firstOf(attr, top.path)
			if top.close == ']' {
				in = top.path
			}
			v := Value{Path: in, start: start, end: p.pos, quote: '"', Text: text}
			v.Key = v.Path[strings.LastIndexByte(v.Path, '.')+1:]
			if !plain {
				v.Problem = "it has ${...} or an escape that can't be followed"
			}
			if strings.IndexByte("=:[,(", prev) >= 0 && (attr != "" || len(stack) > 1 && top.close != '}') {
				pending = len(f.Values)
				f.Values = append(f.Values, v)
			}
			words = append(words, text)
			prev = 's'
		case p.has("<<"):
			m := hclHeredoc.FindStringSubmatch(p.s[p.pos:])
			if m == nil {
				return p.bad("it is not valid HCL")
			}
			p.pos += len(m[0])
			for {
				end := strings.IndexByte(p.s[p.pos:], '\n')
				l := p.s[p.pos:]
				if end >= 0 {
					l = l[:end]
				}
				if strings.TrimSpace(l) == m[1] {
					p.pos += len(strings.TrimRight(l, " \t\r"))
					break
				}
				if end < 0 {
					return p.bad("a heredoc is never closed")
				}
				p.pos += end + 1
			}
			prev = '0'
		case hclIdent.MatchString(p.s[p.pos:]):
			settle('a')
			w := hclIdent.FindString(p.s[p.pos:])
			p.pos += len(w)
			words = append(words, w)
			prev = 'a'
		case c == '{' || c == '[' || c == '(':
			settle(c)
			l := level{path: firstOf(attr, top.path), close: map[byte]byte{'{': '}', '[': ']', '(': ')'}[c]}
			if c == '{' && attr == "" && len(words) > 0 && (prev == 'a' || prev == 's') {
				l.path = join(top.path, strings.Join(words, "."))
				f.Attrs[l.path] = ""
			} else if c == '[' {
				l.path += "[]"
			}
			stack = append(stack, l)
			if len(stack) > maxDepth {
				return p.bad("it is nested too deeply")
			}
			p.pos++
			if c == '{' {
				words, attr = nil, ""
			}
			prev = c
		case c == '}' || c == ']' || c == ')':
			settle(c)
			if top.close != c || len(stack) == 1 {
				return p.bad("the brackets don't match")
			}
			if c == '}' {
				endAttr()
				words, attr = nil, ""
			}
			stack = stack[:len(stack)-1]
			p.pos++
			prev = '0'
		case (c == '=' && !p.has("==") && !p.has("=>") || c == ':' && top.close == '}') && len(words) == 1 && attr == "" && (prev == 'a' || prev == 's'):
			settle(c)
			p.pos++
			attr = join(top.path, words[0])
			at, attrFrom = attr, p.pos
			prev = '='
		case c == ',':
			settle(c)
			p.pos++
			if top.close == '}' {
				endAttr()
				words, attr = nil, ""
			}
			prev = ','
		default:
			settle('0')
			p.pos++
			prev = '0'
			if c == ':' {
				prev = ':'
			}
		}
	}
	settle('\n')
	endAttr()
	if len(stack) > 1 {
		return p.bad("a bracket is never closed")
	}
	return nil
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// hclString reads a quoted template. plain is false if it has ${...} or %{...}.
func (p *scanner) hclString() (text string, plain bool, err error) {
	start := p.pos
	plain = true
	for p.pos++; p.pos < len(p.s); p.pos++ {
		switch c := p.s[p.pos]; {
		case c == '\\':
			p.pos++
		case c == '\n':
			return "", false, p.bad("a string is never closed")
		case p.has("$${") || p.has("%%{"):
			p.pos += 2
		case p.has("${") || p.has("%{"):
			plain = false
			p.pos += 2
			for depth := 1; ; p.pos++ {
				if p.pos >= len(p.s) {
					return "", false, p.bad("a string is never closed")
				}
				if c := p.s[p.pos]; c == '{' {
					depth++
				} else if c == '}' {
					if depth--; depth == 0 {
						break
					}
				} else if c == '"' {
					if _, _, err := p.hclString(); err != nil {
						return "", false, err
					}
					p.pos--
				}
			}
		case c == '"':
			p.pos++
			body := p.s[start+1 : p.pos-1]
			if !plain {
				return "", false, nil
			}
			body = strings.NewReplacer("$${", "${", "%%{", "%{").Replace(body)
			text, ok := unescape(body)
			return text, ok, nil
		}
	}
	return "", false, p.bad("a string is never closed")
}
