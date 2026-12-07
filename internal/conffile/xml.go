package conffile

import (
	"encoding/xml"
	"regexp"
	"strings"
)

var (
	xmlName = regexp.MustCompile(`^[\pL_:][\pL\pN_:.\-]*`)
	labelRe = regexp.MustCompile(`^[A-Za-z][A-Za-z_.:-]{0,59}$`)
)

func (f *File) parseXML() error {
	p := &scanner{f: f, s: f.Src}
	var stack []string
	path := func() (s string) {
		for _, n := range stack {
			s = join(s, n)
		}
		return s
	}
	text := -1 // where the text of the innermost element began, if nothing else is in it
	for p.pos < len(p.s) {
		i := strings.IndexByte(p.s[p.pos:], '<')
		if i < 0 {
			break
		}
		p.pos += i
		switch {
		case p.has("<!--"):
			if !p.to("-->") {
				return p.bad("a comment is never closed")
			}
			text = -1
		case p.has("<![CDATA["), p.has("<?"):
			end := "?>"
			if p.has("<!") {
				end = "]]>"
			}
			i := strings.Index(p.s[p.pos:], end)
			if i < 0 {
				return p.bad("it is not valid XML")
			}
			p.pos += i + len(end)
			text = -1
		case p.has("<!"):
			i := strings.IndexByte(p.s[p.pos:], '>')
			if i < 0 || strings.Contains(p.s[p.pos:p.pos+i], "[") {
				return p.bad("it defines its own XML entities, which ocluso doesn't follow")
			}
			p.pos += i + 1
		case p.has("</"):
			at := p.pos
			p.pos += 2
			n := xmlName.FindString(p.s[p.pos:])
			if len(stack) == 0 || n == "" || stack[len(stack)-1] != n {
				return p.bad("it is not valid XML")
			}
			if text >= 0 {
				raw := p.s[text:at]
				if t := strings.TrimSpace(raw); t != "" {
					from := text + strings.Index(raw, t)
					s, ok := xmlText(t)
					v := Value{Path: path(), Key: n, Text: s, start: from, end: from + len(t)}
					if !ok {
						v.Problem = "it can't be followed as XML"
					}
					f.Values = append(f.Values, v)
				}
			}
			text = -1
			stack = stack[:len(stack)-1]
			p.pos += len(n)
			p.xmlSpace()
			if p.peek() != '>' {
				return p.bad("it is not valid XML")
			}
			p.pos++
		default:
			p.pos++
			n := xmlName.FindString(p.s[p.pos:])
			if n == "" {
				return p.bad("it is not valid XML")
			}
			p.pos += len(n)
			if stack = append(stack, n); len(stack) > maxDepth {
				return p.bad("it is nested too deeply")
			}
			first := len(f.Values)
			label := ""
			for {
				p.xmlSpace()
				if p.peek() == '>' {
					p.pos++
					text = p.pos
					break
				}
				if p.has("/>") {
					p.pos += 2
					stack = stack[:len(stack)-1]
					text = -1
					break
				}
				a := xmlName.FindString(p.s[p.pos:])
				p.pos += len(a)
				p.xmlSpace()
				if a == "" || p.peek() != '=' {
					return p.bad("it is not valid XML")
				}
				p.pos++
				p.xmlSpace()
				q := p.peek()
				end := -1
				if q == '"' || q == '\'' {
					end = strings.IndexByte(p.s[p.pos+1:], q)
				}
				if end < 0 {
					return p.bad("it is not valid XML")
				}
				start := p.pos
				p.pos += end + 2
				s, ok := xmlText(p.s[start+1 : p.pos-1])
				v := Value{Path: path() + "@" + a, Key: a, Text: s, start: start, end: p.pos, quote: q, attr: true}
				if !ok {
					v.Problem = "it can't be followed as XML"
				}
				// <add key="ApiToken" value="..."/>. Only a plain name: it is shown.
				if (a == "key" || a == "name" || a == "id") && labelRe.MatchString(s) {
					label = s
				}
				f.Values = append(f.Values, v)
			}
			for i := first; i < len(f.Values) && label != ""; i++ {
				if v := &f.Values[i]; v.Key == "value" {
					v.Path, v.Key = strings.TrimSuffix(v.Path, "@value")+"["+label+"]@value", label
				}
			}
		}
	}
	if len(stack) > 0 {
		return p.bad("an element is never closed")
	}
	return nil
}

func (p *scanner) xmlSpace() {
	for p.pos < len(p.s) && strings.IndexByte(" \t\r\n", p.s[p.pos]) >= 0 {
		p.pos++
	}
}

func xmlText(s string) (string, bool) {
	if strings.Contains(s, "<") {
		return "", false
	}
	var out struct {
		T string `xml:",chardata"`
	}
	err := xml.Unmarshal([]byte("<a>"+s+"</a>"), &out)
	return out.T, err == nil
}
