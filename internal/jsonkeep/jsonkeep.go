// Package jsonkeep carries JSON fields this version doesn't know through a
// load and save, so that an older ocluso that is still running can't drop
// what a newer one wrote.
package jsonkeep

import (
	"bytes"
	"encoding/json"
	"reflect"
	"sort"
	"strings"
)

// Rest is what was left over: field name -> its JSON.
type Rest map[string]json.RawMessage

// Unknown returns the fields of the JSON object b that v's type doesn't have.
func Unknown(b []byte, v any) Rest {
	var m Rest
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	t := reflect.TypeOf(v)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	for i := range t.NumField() {
		if !t.Field(i).IsExported() {
			continue
		}
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name == "" {
			name = t.Field(i).Name
		}
		for k := range m { // encoding/json ignores case
			if strings.EqualFold(k, name) {
				delete(m, k)
			}
		}
	}
	if len(m) == 0 {
		return nil
	}
	return m
}

// Add puts the fields back at the end of the JSON object b.
func (r Rest) Add(b []byte) []byte {
	if len(r) == 0 {
		return b
	}
	names := make([]string, 0, len(r))
	for k := range r {
		names = append(names, k)
	}
	sort.Strings(names)
	b = bytes.TrimSpace(b)
	out := append([]byte{}, b[:len(b)-1]...)
	for _, k := range names {
		if len(bytes.TrimSpace(out)) > 1 {
			out = append(out, ',')
		}
		q, _ := json.Marshal(k)
		out = append(append(append(out, q...), ':'), r[k]...)
	}
	return append(out, '}')
}
