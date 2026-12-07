package setup

// Byte-exact JSON editing. Instead of re-serialising a user's config file
// (which would normalise indentation and escapes everywhere), we parse it
// into a tree that remembers byte offsets and splice in / cut out only the
// members and elements ocluso owns. Every other byte is left untouched,
// and removing what we inserted restores the original bytes exactly.

import (
	"encoding/json"
	"fmt"
	"strings"
)

type jnode struct {
	kind    byte // '{' '[' '"' 'n'(number) 't' 'f' 'l'(null)
	start   int
	end     int // exclusive
	members []jmember
	elems   []*jnode
}

type jmember struct {
	key      string
	keyStart int
	val      *jnode
}

type spanParser struct {
	s   string
	pos int
}

func (p *spanParser) ws() {
	for p.pos < len(p.s) {
		switch p.s[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

func (p *spanParser) errf(f string, a ...any) error {
	return fmt.Errorf("JSON offset %d: %s", p.pos, fmt.Sprintf(f, a...))
}

func (p *spanParser) value() (*jnode, error) {
	p.ws()
	if p.pos >= len(p.s) {
		return nil, p.errf("unexpected end")
	}
	n := &jnode{start: p.pos}
	switch c := p.s[p.pos]; {
	case c == '{':
		n.kind = '{'
		p.pos++
		p.ws()
		if p.pos < len(p.s) && p.s[p.pos] == '}' {
			p.pos++
			break
		}
		for {
			p.ws()
			ks := p.pos
			kn, err := p.str()
			if err != nil {
				return nil, err
			}
			var key string
			if err := json.Unmarshal([]byte(p.s[kn.start:kn.end]), &key); err != nil {
				return nil, p.errf("bad key")
			}
			p.ws()
			if p.pos >= len(p.s) || p.s[p.pos] != ':' {
				return nil, p.errf("expected ':'")
			}
			p.pos++
			v, err := p.value()
			if err != nil {
				return nil, err
			}
			n.members = append(n.members, jmember{key: key, keyStart: ks, val: v})
			p.ws()
			if p.pos < len(p.s) && p.s[p.pos] == ',' {
				p.pos++
				continue
			}
			if p.pos < len(p.s) && p.s[p.pos] == '}' {
				p.pos++
				break
			}
			return nil, p.errf("expected ',' or '}'")
		}
	case c == '[':
		n.kind = '['
		p.pos++
		p.ws()
		if p.pos < len(p.s) && p.s[p.pos] == ']' {
			p.pos++
			break
		}
		for {
			v, err := p.value()
			if err != nil {
				return nil, err
			}
			n.elems = append(n.elems, v)
			p.ws()
			if p.pos < len(p.s) && p.s[p.pos] == ',' {
				p.pos++
				continue
			}
			if p.pos < len(p.s) && p.s[p.pos] == ']' {
				p.pos++
				break
			}
			return nil, p.errf("expected ',' or ']'")
		}
	case c == '"':
		return p.str()
	case c == 't' || c == 'f' || c == 'n':
		for _, lit := range []string{"true", "false", "null"} {
			if strings.HasPrefix(p.s[p.pos:], lit) {
				n.kind = map[string]byte{"true": 't', "false": 'f', "null": 'l'}[lit]
				p.pos += len(lit)
				n.end = p.pos
				return n, nil
			}
		}
		return nil, p.errf("bad literal")
	case c == '-' || (c >= '0' && c <= '9'):
		n.kind = 'n'
		for p.pos < len(p.s) && strings.IndexByte("+-0123456789.eE", p.s[p.pos]) >= 0 {
			p.pos++
		}
	default:
		return nil, p.errf("unexpected %q", c)
	}
	n.end = p.pos
	return n, nil
}

func (p *spanParser) str() (*jnode, error) {
	if p.pos >= len(p.s) || p.s[p.pos] != '"' {
		return nil, p.errf("expected string")
	}
	n := &jnode{kind: '"', start: p.pos}
	p.pos++
	for p.pos < len(p.s) {
		switch p.s[p.pos] {
		case '\\':
			p.pos += 2
		case '"':
			p.pos++
			n.end = p.pos
			return n, nil
		default:
			p.pos++
		}
	}
	return nil, p.errf("unterminated string")
}

// jdoc is a JSON document edited in place.
type jdoc struct {
	src   string
	unit  string // indentation unit
	loose bool   // comments and trailing commas are allowed
}

func newJdoc(src string) (*jdoc, error) {
	if strings.TrimSpace(strings.TrimPrefix(src, "\xef\xbb\xbf")) == "" {
		src = "{}\n"
	}
	d := &jdoc{src: src, unit: DetectIndent([]byte(src))}
	if _, err := d.root(); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *jdoc) root() (*jnode, error) {
	s := d.src
	if d.loose {
		var err error
		if s, err = relaxJSON(s); err != nil {
			return nil, err
		}
	}
	p := &spanParser{s: s}
	if strings.HasPrefix(s, "\xef\xbb\xbf") { // a byte order mark, which stays where it is
		p.pos = 3
	}
	n, err := p.value()
	if err != nil {
		return nil, err
	}
	p.ws()
	if p.pos != len(d.src) {
		return nil, p.errf("trailing data")
	}
	if n.kind != '{' {
		return nil, fmt.Errorf("top-level JSON value is not an object")
	}
	return n, nil
}

// at returns the object node at path (nil if any segment is missing or not an object).
func (d *jdoc) at(path ...string) *jnode {
	n, err := d.root()
	if err != nil {
		return nil
	}
	for _, k := range path {
		var next *jnode
		for _, m := range n.members {
			if m.key == k {
				next = m.val
			}
		}
		if next == nil {
			return nil
		}
		n = next
	}
	return n
}

func (n *jnode) member(k string) (int, *jmember) {
	for i := range n.members {
		if n.members[i].key == k {
			return i, &n.members[i]
		}
	}
	return -1, nil
}

func (d *jdoc) lineIndent(pos int) string {
	ls := strings.LastIndexByte(d.src[:pos], '\n') + 1
	i := ls
	for i < len(d.src) && (d.src[i] == ' ' || d.src[i] == '\t') {
		i++
	}
	return d.src[ls:i]
}

func (d *jdoc) splice(start, end int, text string) {
	d.src = d.src[:start] + text + d.src[end:]
}

// render serialises v at the given indentation (first line unindented).
func (d *jdoc) render(v any, indent string) string {
	s := string(MarshalJSON(v, d.unit))
	return strings.ReplaceAll(s, "\n", "\n"+indent)
}

func quoteKey(k string) string { b, _ := json.Marshal(k); return string(b) }

// setMember inserts or replaces obj[key] = v, where obj is at path (created
// as needed; created paths are reported to onCreate).
func (d *jdoc) setMember(path []string, key string, v any, onCreate func(string)) error {
	obj := d.at(path...)
	if obj == nil {
		if len(path) == 0 {
			return fmt.Errorf("no root object")
		}
		wrap := NewObj()
		wrap.Set(key, v)
		if onCreate != nil {
			onCreate(strings.Join(path, "."))
		}
		return d.setMember(path[:len(path)-1], path[len(path)-1], wrap, onCreate)
	}
	if obj.kind != '{' {
		return fmt.Errorf("%q is not an object", strings.Join(path, "."))
	}
	if _, m := obj.member(key); m != nil {
		ind := d.lineIndent(m.keyStart)
		d.splice(m.val.start, m.val.end, d.render(v, ind))
		return nil
	}
	if d.noted() && (len(obj.members) > 0 || strings.TrimSpace(d.src[obj.start+1:obj.end-1]) != "") {
		d.addFirst(obj, key, v)
		return nil
	}
	if len(obj.members) == 0 {
		outer := d.lineIndent(obj.start)
		inner := outer + d.unit
		d.splice(obj.start, obj.end, "{\n"+inner+quoteKey(key)+": "+d.render(v, inner)+"\n"+outer+"}")
		return nil
	}
	last := obj.members[len(obj.members)-1]
	ind := d.lineIndent(last.keyStart)
	d.splice(last.val.end, last.val.end, ",\n"+ind+quoteKey(key)+": "+d.render(v, ind))
	return nil
}

// removeMember deletes obj[key] (obj at path); returns whether it existed.
func (d *jdoc) removeMember(path []string, key string) bool {
	obj := d.at(path...)
	if obj == nil || obj.kind != '{' {
		return false
	}
	i, _ := obj.member(key)
	if i < 0 {
		return false
	}
	ms := obj.members
	if d.noted() {
		d.cut(obj, i)
		return true
	}
	switch {
	case len(ms) == 1:
		d.splice(obj.start, obj.end, "{}")
	case i > 0:
		d.splice(ms[i-1].val.end, ms[i].val.end, "")
	default:
		d.splice(ms[0].keyStart, ms[1].keyStart, "")
	}
	return true
}

// elements returns the decoded elements of the array at path.
func (d *jdoc) elements(path ...string) ([]any, *jnode) {
	arr := d.at(path...)
	if arr == nil || arr.kind != '[' {
		return nil, nil
	}
	out, src := make([]any, len(arr.elems)), d.plain()
	for i, e := range arr.elems {
		out[i], _ = ParseJSON([]byte(src[e.start:e.end]))
	}
	return out, arr
}

// upsertElem replaces the first element matching isOurs, or appends v.
func (d *jdoc) upsertElem(path []string, v any, isOurs func(any) bool, onCreate func(string)) error {
	vals, arr := d.elements(path...)
	if arr == nil {
		if d.at(path...) != nil {
			return fmt.Errorf("%q is not an array", strings.Join(path, "."))
		}
		if onCreate != nil {
			onCreate(strings.Join(path, "."))
		}
		return d.setMember(path[:len(path)-1], path[len(path)-1], []any{v}, onCreate)
	}
	for i, e := range vals {
		if isOurs(e) {
			if string(MarshalJSON(e, d.unit)) == string(MarshalJSON(v, d.unit)) {
				return nil
			}
			el := arr.elems[i]
			d.splice(el.start, el.end, d.render(v, d.lineIndent(el.start)))
			return nil
		}
	}
	if len(arr.elems) == 0 {
		outer := d.lineIndent(arr.start)
		inner := outer + d.unit
		d.splice(arr.start, arr.end, "[\n"+inner+d.render(v, inner)+"\n"+outer+"]")
		return nil
	}
	last := arr.elems[len(arr.elems)-1]
	ind := d.lineIndent(last.start)
	d.splice(last.end, last.end, ",\n"+ind+d.render(v, ind))
	return nil
}

// removeElems deletes every element of the array at path matching isOurs.
func (d *jdoc) removeElems(path []string, isOurs func(any) bool) (removed, nowEmpty bool) {
	for {
		vals, arr := d.elements(path...)
		if arr == nil {
			return removed, false
		}
		idx := -1
		for i, e := range vals {
			if isOurs(e) {
				idx = i
				break
			}
		}
		if idx < 0 {
			return removed, len(arr.elems) == 0
		}
		removed = true
		es := arr.elems
		switch {
		case len(es) == 1:
			d.splice(arr.start, arr.end, "[]")
		case idx > 0:
			d.splice(es[idx-1].end, es[idx].end, "")
		default:
			d.splice(es[0].start, es[1].start, "")
		}
	}
}

// isEmptyObj reports whether the node at path is an empty object.
func (d *jdoc) isEmptyObj(path ...string) bool {
	n := d.at(path...)
	return n != nil && n.kind == '{' && len(n.members) == 0
}
