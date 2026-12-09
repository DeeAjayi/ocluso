package commitcheck

import (
	"strings"
	"testing"
)

func TestRandom(t *testing.T) {
	body := "q7Zr2KfX9mVb4TnC8sLd1WpY6hGj3RkE5uQa" // 36
	for v, want := range map[string]bool{
		"ghp_" + body:               true,
		"gsk_" + body + body[:16]:   true,
		"dapi" + "3f9c1b7e5a2d8046": false, // too short
		"AIza" + body[:35]:          true,
		"ghs_123_" + body + "." + strings.Repeat(body, 5) + "." + strings.Repeat(body, 2): true,
		"ghp_" + body + " ":                   false,
		" ghp_" + body:                        false,
		"ghp_" + body + "\nhunter2":           false,
		"ghp_" + strings.Repeat("a", 36):      false,
		"ghp_myexamplepasswordthatistoolong1": false,
		"hunter2hunter2":                      false,
		"correct horse battery staple":        false,
		body:                                  false, // random, but nobody can tell
		"AKIA" + "Q3EGR7K2MZPL5XWT":           false, // public
		"":                                    false,
	} {
		if Random(v) != want {
			t.Errorf("%q: want %v", v, want)
		}
	}
}
