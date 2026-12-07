package conffile

import (
	"encoding/json"
	"fmt"
	"strings"
)

const maxDepth = 200

// scanner is shared by the formats that are read character by character.
type scanner struct {
	f   *File
	s   string
	pos int
}

func (p *scanner) bad(what string) error {
	return fmt.Errorf("line %d: %s", p.f.line(min(p.pos, len(p.s))), what)
}

func (p *scanner) peek() byte {
	if p.pos < len(p.s) {
		return p.s[p.pos]
	}
	return 0
}

func (p *scanner) has(s string) bool { return strings.HasPrefix(p.s[p.pos:], s) }

// to skips a comment that ends with end, or with the file.
func (p *scanner) to(end string) bool {
	from := p.pos
	i := strings.Index(p.s[p.pos:], end)
	if i < 0 {
		p.pos = len(p.s)
	} else {
		p.pos += i + len(end)
	}
	p.f.skip(from, p.pos)
	return i >= 0
}

// --- JSON, also with comments and trailing commas ------------------------------

func (f *File) parseJSON() error {
	p := &scanner{f: f, s: f.Src}
	if p.has("\ufeff") {
		p.pos = 3
	}
	if err := p.jsonSpace(); err != nil {
		return err
	}
	if err := p.jsonValue("", "", 0); err != nil {
		return err
	}
	if err := p.jsonSpace(); err != nil {
		return err
	}
	if p.pos < len(p.s) {
		return p.bad("there is more after the end of the JSON")
	}
	return nil
}

func (p *scanner) jsonSpace() error {
	for p.pos < len(p.s) {
		switch {
		case strings.IndexByte(" \t\r\n", p.peek()) >= 0:
			p.pos++
		case p.has("//"):
			p.to("\n")
		case p.has("/*"):
			if !p.to("*/") {
				return p.bad("a comment is never closed")
			}
		default:
			return nil
		}
	}
	return nil
}

func (p *scanner) jsonString() (string, error) {
	start := p.pos
	for p.pos++; p.pos < len(p.s) && p.s[p.pos] != '"'; p.pos++ {
		if p.s[p.pos] == '\\' {
			p.pos++
		}
	}
	if p.pos >= len(p.s) {
		return "", p.bad("a string is never closed")
	}
	p.pos++
	var out string
	if json.Unmarshal([]byte(p.s[start:p.pos]), &out) != nil {
		return "", p.bad("a string is not valid JSON")
	}
	return out, nil
}

func (p *scanner) jsonValue(path, key string, depth int) error {
	if depth > maxDepth {
		return p.bad("it is nested too deeply")
	}
	switch c := p.peek(); {
	case c == '"':
		start := p.pos
		s, err := p.jsonString()
		if err != nil {
			return err
		}
		p.f.Values = append(p.f.Values, Value{Path: path, Key: key, Text: s, start: start, end: p.pos, quote: '"'})
		return nil
	case c == '{' || c == '[':
		end := byte('}')
		if c == '[' {
			end = ']'
		}
		p.pos++
		for {
			if err := p.jsonSpace(); err != nil {
				return err
			}
			if p.peek() == end {
				p.pos++
				return nil
			}
			at, k := path+"[]", key
			if c == '{' {
				if p.peek() != '"' {
					return p.bad("it is not valid JSON")
				}
				var err error
				if k, err = p.jsonString(); err != nil {
					return err
				}
				at = join(path, k)
				if err := p.jsonSpace(); err != nil {
					return err
				}
				if p.peek() != ':' {
					return p.bad("it is not valid JSON")
				}
				p.pos++
				if err := p.jsonSpace(); err != nil {
					return err
				}
			}
			if err := p.jsonValue(at, k, depth+1); err != nil {
				return err
			}
			if err := p.jsonSpace(); err != nil {
				return err
			}
			switch p.peek() {
			case ',':
				p.pos++
			case end:
			default:
				return p.bad("it is not valid JSON")
			}
		}
	}
	start := p.pos
	for p.pos < len(p.s) && strings.IndexByte("+-.0123456789truefalsnE", p.s[p.pos]) >= 0 {
		p.pos++
	}
	if !json.Valid([]byte(p.s[start:p.pos])) {
		return p.bad("it is not valid JSON")
	}
	return nil
}
