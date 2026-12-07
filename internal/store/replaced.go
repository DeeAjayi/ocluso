package store

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
)

// When a value is rotated out, ocluso keeps a short fingerprint of it, never
// the value, so that an old key turning up in a file or on the clipboard can
// be recognised as old.

// Replaced is one value a token used to have.
type Replaced struct {
	Print string    `json:"print"`
	At    time.Time `json:"at"`
}

const keepReplaced = 10

// fingerprint is a truncated HMAC with a random key made on this machine. It
// is "" for short or simple values, which could be guessed from it.
func (f *File) fingerprint(v string) string {
	if f.Settings.PrintKey == "" || len(v) < 20 || !strings.ContainsAny(v, "0123456789") {
		return ""
	}
	m := hmac.New(sha256.New, []byte(f.Settings.PrintKey))
	m.Write([]byte(v))
	return hex.EncodeToString(m.Sum(nil)[:10])
}

// Retire remembers that old was t's value until now.
func (f *File) Retire(t *Token, old string, now time.Time) {
	if f.Settings.PrintKey == "" {
		b := make([]byte, 32)
		rand.Read(b)
		f.Settings.PrintKey = hex.EncodeToString(b)
	}
	if p := f.fingerprint(old); p != "" {
		t.Replaced = append(t.Replaced, Replaced{p, now})
		if n := len(t.Replaced); n > keepReplaced {
			t.Replaced = t.Replaced[n-keepReplaced:]
		}
	}
}

// Retired finds the token that used to have value v, and when it was replaced.
func (f *File) Retired(v string) (*Token, time.Time) {
	p := f.fingerprint(v)
	if p == "" {
		return nil, time.Time{}
	}
	for _, t := range f.Tokens {
		for i := len(t.Replaced) - 1; i >= 0; i-- {
			if t.Replaced[i].Print == p {
				return t, t.Replaced[i].At
			}
		}
	}
	return nil, time.Time{}
}

// Unretire forgets that v was replaced: it is in use again.
func (f *File) Unretire(v string) {
	p := f.fingerprint(v)
	for _, t := range f.Tokens {
		var keep []Replaced
		for _, r := range t.Replaced {
			if p == "" || r.Print != p {
				keep = append(keep, r)
			}
		}
		t.Replaced = keep
	}
}
