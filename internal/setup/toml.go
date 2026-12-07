package setup

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// A small TOML reader, used to look at Codex's config.toml. The file is only
// read, never written. Anything it doesn't understand is an error: a server
// must not be reported as having no key because its entry was misread.

type tomlParser struct {
	s     string
	pos   int
	depth int
	// Tables written with a [header] or inline can't be defined again.
	defined, closed map[*Obj]bool
	lists           map[string]bool // paths of [[lists]], joined with NUL
	comments        strings.Builder
}

var errTOML = errors.New("it is not valid TOML")

const maxDepth = 100

// parseTOML returns the document and the text of its comments.
func parseTOML(src string) (*Obj, string, error) {
	if !utf8.ValidString(src) || strings.Contains(src, "\x00") {
		return nil, "", errTOML
	}
	p := &tomlParser{s: strings.ReplaceAll(strings.TrimPrefix(src, "\xef\xbb\xbf"), "\r\n", "\n"),
		defined: map[*Obj]bool{}, closed: map[*Obj]bool{}, lists: map[string]bool{}}
	root := NewObj()
	cur := root
	for {
		p.space(true)
		if p.pos >= len(p.s) {
			return root, p.comments.String(), nil
		}
		if p.eat("[") {
			list := p.eat("[")
			path, err := p.key()
			if err != nil || !p.eat("]") || list && !p.eat("]") {
				return nil, "", errTOML
			}
			if cur, err = p.table(root, path, list); err != nil {
				return nil, "", err
			}
		} else if err := p.pair(cur); err != nil {
			return nil, "", err
		}
		p.space(false)
		if p.pos < len(p.s) && p.s[p.pos] != '\n' {
			return nil, "", errTOML
		}
	}
}

// table finds or makes the table a [header] names.
func (p *tomlParser) table(root *Obj, path []string, list bool) (*Obj, error) {
	if len(path) > maxDepth {
		return nil, errTOML
	}
	o := root
	for i, k := range path {
		last, id := i == len(path)-1, strings.Join(path[:i+1], "\x00")
		v, ok := o.Get(k)
		switch x := v.(type) {
		case []any:
			if !p.lists[id] || last && !list {
				return nil, errTOML
			}
			if last {
				n := NewObj()
				o.Set(k, append(x, n))
				return n, nil
			}
			o = x[len(x)-1].(*Obj)
		case *Obj:
			if p.closed[x] || last && (list || p.defined[x]) {
				return nil, errTOML
			}
			o = x
		default:
			if ok {
				return nil, errTOML
			}
			n := NewObj()
			if last && list {
				p.lists[id] = true
				o.Set(k, []any{n})
				return n, nil
			}
			o.Set(k, n)
			o = n
		}
	}
	p.defined[o] = true
	return o, nil
}

func (p *tomlParser) eat(c string) bool {
	if strings.HasPrefix(p.s[p.pos:], c) {
		p.pos += len(c)
		return true
	}
	return false
}

// space skips blanks and comments, and newlines too if lines is set.
func (p *tomlParser) space(lines bool) {
	for p.pos < len(p.s) {
		switch c := p.s[p.pos]; {
		case c == ' ' || c == '\t' || c == '\n' && lines:
			p.pos++
		case c == '#':
			for p.pos < len(p.s) && p.s[p.pos] != '\n' {
				p.comments.WriteByte(p.s[p.pos])
				p.pos++
			}
			p.comments.WriteByte('\n')
		default:
			return
		}
	}
}

func (p *tomlParser) blank() {
	for p.pos < len(p.s) && (p.s[p.pos] == ' ' || p.s[p.pos] == '\t') {
		p.pos++
	}
}

var tomlKeyRe = regexp.MustCompile(`^[A-Za-z0-9_-]+`)

func (p *tomlParser) key() ([]string, error) {
	var out []string
	for {
		p.blank()
		if p.pos >= len(p.s) {
			return nil, errTOML
		}
		k := tomlKeyRe.FindString(p.s[p.pos:])
		p.pos += len(k)
		if k == "" {
			q := p.s[p.pos : p.pos+1]
			if q != `"` && q != "'" || strings.HasPrefix(p.s[p.pos:], q+q+q) {
				return nil, errTOML
			}
			var err error
			if k, err = p.str(); err != nil {
				return nil, err
			}
		}
		out = append(out, k)
		p.blank()
		if !p.eat(".") {
			return out, nil
		}
	}
}

func (p *tomlParser) pair(o *Obj) error {
	path, err := p.key()
	if err != nil || len(path) > maxDepth || !p.eat("=") {
		return errTOML
	}
	for _, k := range path[:len(path)-1] {
		v, ok := o.Get(k)
		if !ok {
			n := NewObj()
			p.defined[n] = true
			o.Set(k, n)
			o = n
			continue
		}
		x, isObj := v.(*Obj)
		if !isObj || p.closed[x] {
			return errTOML
		}
		o = x
	}
	k := path[len(path)-1]
	if _, dup := o.Get(k); dup {
		return errTOML
	}
	v, err := p.value()
	if err != nil {
		return err
	}
	o.Set(k, v)
	return nil
}

var (
	tomlBareRe   = regexp.MustCompile(`^[A-Za-z0-9+_.:-]+(?: [0-9][0-9:.Zz+-]*)?`)
	tomlScalarRe = regexp.MustCompile(`^(?:[+-]?(?:inf|nan|[0-9][0-9A-Fa-fxo_.+-]*)|[0-9]{2,4}[-:][0-9TtZz:. +-]+)$`)
)

func (p *tomlParser) value() (any, error) {
	if p.depth++; p.depth > maxDepth {
		return nil, errTOML
	}
	defer func() { p.depth-- }()
	p.blank()
	switch {
	case p.pos >= len(p.s):
		return nil, errTOML
	case p.s[p.pos] == '"' || p.s[p.pos] == '\'':
		return p.str()
	case p.eat("["):
		out := []any{}
		for {
			p.space(true)
			if p.eat("]") {
				return out, nil
			}
			v, err := p.value()
			if err != nil {
				return nil, err
			}
			out = append(out, v)
			p.space(true)
			if !p.eat(",") {
				if !p.eat("]") {
					return nil, errTOML
				}
				return out, nil
			}
		}
	case p.eat("{"):
		o := NewObj()
		for {
			p.space(true)
			if p.eat("}") {
				break
			}
			if err := p.pair(o); err != nil {
				return nil, err
			}
			p.space(true)
			if !p.eat(",") {
				if !p.eat("}") {
					return nil, errTOML
				}
				break
			}
		}
		p.closed[o] = true
		return o, nil
	}
	v := tomlBareRe.FindString(p.s[p.pos:])
	p.pos += len(v)
	switch {
	case v == "true" || v == "false":
		return v == "true", nil
	case tomlScalarRe.MatchString(v):
		return v, nil // numbers and dates: kept as text, only looked at
	}
	return nil, errTOML
}

var tomlEscapes = map[byte]byte{'b': '\b', 't': '\t', 'n': '\n', 'f': '\f', 'r': '\r', 'e': 0x1b, '"': '"', '\\': '\\'}

func (p *tomlParser) str() (string, error) {
	q := p.s[p.pos : p.pos+1]
	end := q
	long := p.eat(q + q + q)
	if long {
		end = q + q + q
		p.eat("\n")
	} else {
		p.pos++
	}
	var b strings.Builder
	for p.pos < len(p.s) {
		if p.eat(end) {
			for i := 0; long && i < 2 && p.eat(q); i++ { // """a"""" ends with a quote
				b.WriteString(q)
			}
			return b.String(), nil
		}
		c := p.s[p.pos]
		p.pos++
		if c == '\n' && !long {
			return "", errTOML
		}
		if c != '\\' || q == "'" {
			b.WriteByte(c)
			continue
		}
		if p.pos >= len(p.s) {
			return "", errTOML
		}
		c = p.s[p.pos]
		p.pos++
		n := map[byte]int{'x': 2, 'u': 4, 'U': 8}[c]
		switch {
		case tomlEscapes[c] != 0:
			b.WriteByte(tomlEscapes[c])
		case n > 0:
			if p.pos+n > len(p.s) {
				return "", errTOML
			}
			r, err := strconv.ParseUint(p.s[p.pos:p.pos+n], 16, 32)
			if err != nil || r > utf8.MaxRune || !utf8.ValidRune(rune(r)) {
				return "", errTOML
			}
			p.pos += n
			b.WriteRune(rune(r))
		case long && (c == ' ' || c == '\t' || c == '\n'): // the line continues on the next
			rest := strings.TrimLeft(p.s[p.pos-1:], " \t")
			if !strings.HasPrefix(rest, "\n") {
				return "", errTOML
			}
			p.pos = len(p.s) - len(strings.TrimLeft(rest, " \t\n"))
		default:
			return "", errTOML
		}
	}
	return "", errTOML
}
