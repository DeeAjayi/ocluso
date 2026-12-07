package standin

import (
	"bytes"
	"io"
	"time"
)

// mask replaces every form of the key in b by as many stars.
func mask(b []byte, forms [][]byte) []byte {
	for _, f := range forms {
		for from := 0; ; {
			i := bytes.Index(b[from:], f)
			if i < 0 {
				break
			}
			from += i
			for j := range f {
				b[from+j] = '*'
			}
			from += len(f)
		}
	}
	return b
}

// A stream may stop in the middle of what could be the key. Those bytes wait
// for the next ones, but not for long: a chat answer must not hang because it
// ends in "s". If they have to go out early, few of them go as they are, and
// what follows is still recognised.
const (
	idle     = 60 * time.Millisecond
	showable = 12 // this many bytes of a key in a row are no coincidence
)

type masker struct {
	src     io.Reader
	forms   [][]byte
	longest int
	in      chan []byte
	errc    chan error
	reading bool

	sent []byte // the end of what went out, as it was
	held []byte // not yet out
	out  []byte // ready to be read
	err  error
	hit  func() // called when something was masked

	patient bool // nobody watches: never let bytes go early
}

func newMasker(src io.Reader, forms [][]byte) io.Reader {
	m := &masker{src: src, forms: forms, in: make(chan []byte, 1), errc: make(chan error, 1)}
	for _, f := range forms {
		m.longest = max(m.longest, len(f))
	}
	if m.longest == 0 {
		return src
	}
	return m
}

// Read starts one read of the source at a time, in the background, so that
// it can give up waiting for it.
func (m *masker) Read(p []byte) (int, error) {
	for len(m.out) == 0 {
		if m.err != nil {
			return 0, m.err
		}
		if !m.reading {
			m.reading = true
			go func() {
				buf := make([]byte, 32<<10)
				n, err := m.src.Read(buf)
				if err != nil {
					m.errc <- err
				}
				m.in <- buf[:n]
			}()
		}
		var timer <-chan time.Time
		if len(m.held) > 0 && !m.patient {
			timer = time.After(idle)
		}
		select {
		case b := <-m.in:
			m.reading = false
			select {
			case m.err = <-m.errc:
			default:
			}
			m.take(b, m.err != nil)
		case <-timer:
			m.take(nil, true)
		}
	}
	n := copy(p, m.out)
	m.out = m.out[n:]
	return n, nil
}

// take adds b and moves on whatever can't be the start of the key. With all
// set nothing is held back.
func (m *masker) take(b []byte, all bool) {
	sent := len(m.sent)
	plain := append(append(append([]byte{}, m.sent...), m.held...), b...)
	shown := mask(bytes.Clone(plain), m.forms)
	if m.hit != nil && !bytes.Equal(shown, plain) {
		m.hit()
	}
	tail := m.partial(shown)
	end := len(shown) - tail
	if end < sent {
		end = sent
	}
	if all {
		if tail >= showable {
			for i := max(len(shown)-tail, sent); i < len(shown); i++ {
				shown[i] = '*'
			}
		}
		end = len(shown)
	}
	m.out = append(m.out, shown[sent:end]...)
	m.held = bytes.Clone(plain[end:])
	// Keep only what can still be the start of the key.
	keep := max(0, end-(len(shown)-tail))
	m.sent = bytes.Clone(plain[end-keep : end])
}

// partial returns how many bytes at the end of b could start a form.
func (m *masker) partial(b []byte) int {
	best := 0
	for _, f := range m.forms {
		for n := min(len(f)-1, len(b)); n > best; n-- {
			if bytes.HasSuffix(b, f[:n]) {
				best = n
			}
		}
	}
	return best
}
