package store

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"time"
)

// When a value is rotated out, ocluso keeps a short fingerprint of it, never
// the value, so that an old key turning up in a file or on the clipboard can
// be recognised as old.

// Replaced is one value a token used to have.
type Replaced struct {
	Print   string    `json:"print"`
	At      time.Time `json:"at"`
	Version int       `json:"version,omitempty"` // Token.Version of the value replaced; 0 before it was counted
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

// Fingerprint recognises a value that is kept somewhere else. "" if it is too
// simple, or if EnsurePrintKey was never called.
func (f *File) Fingerprint(v string) string { return f.fingerprint(v) }

// EnsurePrintKey makes this machine's key for fingerprints if there is none.
func (f *File) EnsurePrintKey() { f.ensureKey() }

// Retire remembers that old was t's value until now.
func (f *File) Retire(t *Token, old string, now time.Time) {
	f.ensureKey()
	t.retire(f.fingerprint(old), now)
}

func (f *File) ensureKey() {
	if f.Settings.PrintKey == "" {
		b := make([]byte, 32)
		rand.Read(b)
		f.Settings.PrintKey = hex.EncodeToString(b)
	}
}

// Seen reports whether v is the value noted last, or can't be told apart.
func (f *File) Seen(t *Token, v string) bool {
	if len(v) < 20 || !strings.ContainsAny(v, "0123456789") {
		return t.LastPrint == ordinary
	}
	p := f.fingerprint(v)
	return p != "" && p == t.LastPrint
}

// ordinary as a LastPrint means: seen, and too short or simple to look for.
const ordinary = "-"

// Remember notes v as t's value, for recognising it without reading it again.
func (f *File) Remember(t *Token, v string) {
	f.ensureKey()
	if t.LastPrint = f.fingerprint(v); t.LastPrint == "" {
		t.LastPrint = ordinary
	}
}

// Note records v as the value t has now in another secret manager. changed
// reports whether it differs from the one noted before; known is false if
// that can't be told.
func (f *File) Note(t *Token, v string, now time.Time) (changed, known bool) {
	f.ensureKey()
	old := t.LastPrint
	f.Remember(t, v)
	if old == "" || old == ordinary || t.LastPrint == ordinary {
		return false, false
	}
	if old == t.LastPrint {
		return false, true
	}
	f.Unretire(v)
	t.retire(old, now)
	return true, true
}

// Locked finds the Touch ID token whose value is v, without asking for it.
func (f *File) Locked(v string) *Token {
	p := f.fingerprint(v)
	for _, t := range f.Tokens {
		if p != "" && t.Store == "touch-id" && t.LastPrint == p {
			return t
		}
	}
	return nil
}

var wordRe = regexp.MustCompile(`[A-Za-z0-9_.+/=~@%:!$&*-]{20,400}`)

// Printed finds values of keys that are kept behind Touch ID or in another
// manager, by their fingerprint: start, end and name of each.
func (f *File) Printed(b []byte, found func(start, end int, name string)) {
	names := map[string]string{}
	for _, t := range f.Tokens {
		if t.LastPrint != "" && t.LastPrint != ordinary {
			names[t.LastPrint] = t.Name
		}
	}
	if len(names) == 0 {
		return
	}
	for _, m := range wordRe.FindAllIndex(b, -1) {
		w := b[m[0]:m[1]]
		if !bytes.ContainsAny(w, "0123456789") {
			continue
		}
		// The word itself, after NAME= or user:, and before a full stop.
		for _, from := range []int{0, bytes.IndexByte(w, '=') + 1, bytes.LastIndexByte(w, ':') + 1} {
			for _, to := range []int{len(w), len(bytes.TrimRight(w, ".:!,"))} {
				if from < to {
					if n := names[f.fingerprint(string(w[from:to]))]; n != "" {
						found(m[0]+from, m[0]+to, n)
						from = len(w)
					}
				}
			}
			if from == len(w) {
				break
			}
		}
	}
}

func (t *Token) retire(p string, now time.Time) {
	if p != "" {
		t.Replaced = append(t.Replaced, Replaced{p, now, t.Ver()})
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

const sealed = "sealed:"

// Seal hides a text that is only ever compared, such as an approved server's
// argument, which may hold a password ocluso doesn't manage.
func (f *File) Seal(s string) string {
	f.ensureKey()
	m := hmac.New(sha256.New, []byte(f.Settings.PrintKey))
	m.Write([]byte("seal\x00" + s))
	return sealed + hex.EncodeToString(m.Sum(nil)[:16])
}

// Sealed reports whether s came from Seal.
func Sealed(s string) bool { return strings.HasPrefix(s, sealed) }

// newID is a random key id: 16 hex digits.
func newID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}
