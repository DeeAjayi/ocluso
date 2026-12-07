package setup

import (
	"fmt"
	"testing"
)

func TestCountLines(t *testing.T) {
	var big []string
	for i := range 9000 {
		big = append(big, fmt.Sprint("line ", i%700))
	}
	edit := func(at ...int) []string {
		b := append([]string{}, big...)
		for _, i := range at {
			b[i] = "new"
		}
		return b
	}
	for _, c := range []struct {
		a, b           []string
		added, removed int
	}{
		{big, big, 0, 0}, {big, edit(7964), 1, 1}, {big, edit(3, 8990), 2, 2}, {big, append(edit(), "x"), 1, 0},
		{nil, []string{"a", "b"}, 2, 0}, {[]string{"a", "b", "c"}, []string{"a", "c"}, 0, 1}, {[]string{"a", "b"}, []string{"b", "a"}, 1, 1},
	} {
		if x, y := countLines(c.a, c.b); x != c.added || y != c.removed {
			t.Errorf("%d and %d lines: +%d -%d, want +%d -%d", len(c.a), len(c.b), x, y, c.added, c.removed)
		}
	}
}
