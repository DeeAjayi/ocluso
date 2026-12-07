package setup

// Order-preserving JSON, so editing ~/.claude/settings.json and friends keeps
// the user's keys in their original order and produces minimal diffs.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// Obj is a JSON object that remembers key order.
type Obj struct {
	Keys []string
	M    map[string]any
}

func NewObj() *Obj { return &Obj{M: map[string]any{}} }

func (o *Obj) Get(k string) (any, bool) { v, ok := o.M[k]; return v, ok }

func (o *Obj) Set(k string, v any) {
	if _, ok := o.M[k]; !ok {
		o.Keys = append(o.Keys, k)
	}
	o.M[k] = v
}

func (o *Obj) Delete(k string) {
	if _, ok := o.M[k]; !ok {
		return
	}
	delete(o.M, k)
	for i, x := range o.Keys {
		if x == k {
			o.Keys = append(o.Keys[:i], o.Keys[i+1:]...)
			break
		}
	}
}

// ParseJSON decodes b preserving object key order. Empty input is {}.
func ParseJSON(b []byte) (any, error) {
	if len(bytes.TrimSpace(b)) == 0 {
		return NewObj(), nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	v, err := parseValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing data after JSON value")
	}
	return v, nil
}

func parseValue(dec *json.Decoder) (any, error) {
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch x := t.(type) {
	case json.Delim:
		switch x {
		case '{':
			o := NewObj()
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k := kt.(string)
				v, err := parseValue(dec)
				if err != nil {
					return nil, err
				}
				o.Set(k, v)
			}
			_, err := dec.Token()
			return o, err
		case '[':
			arr := []any{}
			for dec.More() {
				v, err := parseValue(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			_, err := dec.Token()
			return arr, err
		}
	}
	return t, nil // string, json.Number, bool, nil
}

// DetectIndent guesses the indent unit of a pretty-printed JSON document.
func DetectIndent(b []byte) string {
	for _, line := range strings.Split(string(b), "\n")[1:] {
		trimmed := strings.TrimLeft(line, " \t")
		if trimmed == "" || len(trimmed) == len(line) {
			continue
		}
		return line[:len(line)-len(trimmed)]
	}
	return "  "
}

// MarshalJSON renders v like JavaScript's JSON.stringify(v, null, indent),
// which is how Claude Code, Cursor and most tools write these files.
func MarshalJSON(v any, indent string) []byte {
	var b bytes.Buffer
	writeValue(&b, v, indent, "")
	return b.Bytes()
}

func writeValue(b *bytes.Buffer, v any, indent, cur string) {
	next := cur + indent
	switch x := v.(type) {
	case *Obj:
		if len(x.Keys) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteString("{\n")
		for i, k := range x.Keys {
			b.WriteString(next)
			writeString(b, k)
			b.WriteString(": ")
			writeValue(b, x.M[k], indent, next)
			if i < len(x.Keys)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(cur + "}")
	case []any:
		if len(x) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteString("[\n")
		for i, e := range x {
			b.WriteString(next)
			writeValue(b, e, indent, next)
			if i < len(x)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(cur + "]")
	case string:
		writeString(b, x)
	case json.Number:
		b.WriteString(x.String())
	case bool:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case nil:
		b.WriteString("null")
	case int:
		fmt.Fprint(b, x)
	default:
		enc, _ := json.Marshal(x)
		b.Write(enc)
	}
}

// writeString escapes like JSON.stringify (no HTML or U+2028 escaping).
func writeString(b *bytes.Buffer, s string) {
	b.WriteByte('"')
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r < 0x20:
			fmt.Fprintf(b, `\u%04x`, r)
		case r == utf8.RuneError && size == 1:
			b.WriteString(`�`)
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	b.WriteByte('"')
}

// path helpers -------------------------------------------------------------

// objAt returns the object at key under o, creating it if needed. created
// reports whether it was created.
func objAt(o *Obj, key string) (child *Obj, created bool, err error) {
	if v, ok := o.Get(key); ok {
		c, ok := v.(*Obj)
		if !ok {
			return nil, false, fmt.Errorf("%q is not an object", key)
		}
		return c, false, nil
	}
	c := NewObj()
	o.Set(key, c)
	return c, true, nil
}

func arrAt(o *Obj, key string) ([]any, bool, error) {
	if v, ok := o.Get(key); ok {
		a, ok := v.([]any)
		if !ok {
			return nil, false, fmt.Errorf("%q is not an array", key)
		}
		return a, false, nil
	}
	return []any{}, true, nil
}

// strField returns o[k] as string.
func strField(v any, k string) string {
	if o, ok := v.(*Obj); ok {
		if s, ok := o.M[k].(string); ok {
			return s
		}
	}
	return ""
}
