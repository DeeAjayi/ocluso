package conffile

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var bareKey = regexp.MustCompile(`^[A-Za-z0-9_-]+`)

func (f *File) parseTOML() error {
	p := &scanner{f: f, s: f.Src}
	if p.has("\ufeff") {
		p.pos = 3
	}
	table := ""
	for {
		p.tomlSpace(true)
		if p.pos >= len(p.s) {
			return nil
		}
		if p.peek() == '[' {
			list := p.has("[[")
			p.pos++
			if list {
				p.pos++
			}
			k, _, err := p.tomlKey()
			if err != nil {
				return err
			}
			if list {
				k += "[]"
				if !p.has("]]") {
					return p.bad("a table header is not valid TOML")
				}
				p.pos++
			}
			if p.peek() != ']' {
				return p.bad("a table header is not valid TOML")
			}
			p.pos++
			table = k
		} else if err := p.tomlPair(table, 0); err != nil {
			return err
		}
		p.tomlSpace(false)
		if p.pos < len(p.s) && p.peek() != '\n' {
			return p.bad("there is more on the line than TOML allows")
		}
	}
}

// tomlSpace skips spaces and comments, and line ends if lines is set.
func (p *scanner) tomlSpace(lines bool) {
	for p.pos < len(p.s) {
		switch c := p.peek(); {
		case c == ' ' || c == '\t' || c == '\r' && p.has("\r\n") || c == '\n' && lines:
			p.pos++
		case c == '#':
			from := p.pos
			if i := strings.IndexByte(p.s[p.pos:], '\n'); i >= 0 {
				p.pos += i
			} else {
				p.pos = len(p.s)
			}
			p.f.skip(from, p.pos)
		default:
			return
		}
	}
}

func (p *scanner) tomlKey() (path, last string, err error) {
	for n := 0; ; n++ {
		if n > maxDepth {
			return "", "", p.bad("it is nested too deeply")
		}
		p.tomlSpace(false)
		if c := p.peek(); c == '"' || c == '\'' {
			last, _, err = p.tomlString()
			if err != nil {
				return "", "", err
			}
		} else if last = bareKey.FindString(p.s[p.pos:]); last == "" {
			return "", "", p.bad("a key is not valid TOML")
		} else {
			p.pos += len(last)
		}
		path = join(path, last)
		p.tomlSpace(false)
		if p.peek() != '.' {
			return path, last, nil
		}
		p.pos++
	}
}

func (p *scanner) tomlPair(path string, depth int) error {
	k, last, err := p.tomlKey()
	if err != nil {
		return err
	}
	if p.peek() != '=' {
		return p.bad("a key has no value")
	}
	p.pos++
	p.tomlSpace(false)
	return p.tomlValue(join(path, k), last, depth)
}

// tomlString reads a string. multi marks the """ and ”' kinds, whose text is
// not worked out.
func (p *scanner) tomlString() (text string, multi bool, err error) {
	q := p.s[p.pos : p.pos+1]
	if three := q + q + q; p.has(three) {
		for p.pos += 3; p.pos < len(p.s); p.pos++ {
			if q == `"` && p.s[p.pos] == '\\' {
				p.pos++
			} else if p.has(three) {
				p.pos += 3
				for i := 0; i < 2 && p.peek() == q[0]; i++ { // quotes just before the end belong to the text
					p.pos++
				}
				return "", true, nil
			}
		}
		return "", true, p.bad("a string is never closed")
	}
	start := p.pos
	for p.pos++; p.pos < len(p.s) && p.s[p.pos] != q[0]; p.pos++ {
		if p.s[p.pos] == '\n' {
			break
		}
		if q == `"` && p.s[p.pos] == '\\' {
			p.pos++
		}
	}
	if p.pos >= len(p.s) || p.s[p.pos] != q[0] {
		return "", false, p.bad("a string is never closed")
	}
	p.pos++
	body := p.s[start+1 : p.pos-1]
	if q == `'` {
		return body, false, nil
	}
	text, ok := unescape(body)
	if !ok {
		return "", false, p.bad("a string has an unknown escape")
	}
	return text, false, nil
}

// unescape reads the escapes that TOML, HCL and YAML have in common.
func unescape(s string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		if i++; i >= len(s) {
			return "", false
		}
		n := 0
		switch s[i] {
		case '"', '\\':
			b.WriteByte(s[i])
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'e':
			b.WriteByte(0x1b)
		case 'x':
			n = 2
		case 'u':
			n = 4
		case 'U':
			n = 8
		default:
			return "", false
		}
		if n > 0 {
			if i+n >= len(s) {
				return "", false
			}
			r, err := strconv.ParseUint(s[i+1:i+1+n], 16, 32)
			if err != nil || !utf8.ValidRune(rune(r)) {
				return "", false
			}
			b.WriteRune(rune(r))
			i += n
		}
	}
	return b.String(), true
}

func (p *scanner) tomlValue(path, key string, depth int) error {
	if depth > maxDepth {
		return p.bad("it is nested too deeply")
	}
	switch c := p.peek(); c {
	case '"', '\'':
		start := p.pos
		s, multi, err := p.tomlString()
		if err != nil {
			return err
		}
		v := Value{Path: path, Key: key, Text: s, start: start, end: p.pos, quote: c}
		if multi {
			v.Problem = "it is a string over several lines (three quotes); use one quote"
		}
		p.f.Values = append(p.f.Values, v)
		return nil
	case '[':
		for p.pos++; ; {
			p.tomlSpace(true)
			if p.peek() == ']' {
				p.pos++
				return nil
			}
			if err := p.tomlValue(path+"[]", key, depth+1); err != nil {
				return err
			}
			p.tomlSpace(true)
			if p.peek() == ',' {
				p.pos++
			} else if p.peek() != ']' {
				return p.bad("a list is not valid TOML")
			}
		}
	case '{':
		for p.pos++; ; {
			p.tomlSpace(true)
			if p.peek() == '}' {
				p.pos++
				return nil
			}
			if err := p.tomlPair(path, depth+1); err != nil {
				return err
			}
			p.tomlSpace(true)
			if p.peek() == ',' {
				p.pos++
			} else if p.peek() != '}' {
				return p.bad("an inline table is not valid TOML")
			}
		}
	}
	start := p.pos
	for p.pos < len(p.s) && strings.IndexByte(",]}#\n\r\"'=", p.s[p.pos]) < 0 {
		p.pos++
	}
	if strings.TrimSpace(p.s[start:p.pos]) == "" {
		return p.bad("a key has no value")
	}
	return nil
}
