// Package touchid keeps a value so that reading it needs the person at the
// Mac. The value is encrypted with a secret that only a key inside this Mac's
// Secure Enclave can work out again, and that key asks for Touch ID or the
// login password each time.
//
// No value is ever entrusted to a lock that was not opened once: NewLock has
// the user open it before there is anything in it.
package touchid

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/DeeAjayi/ocluso/internal/keyring"
)

// StoreName is the Store of tokens kept this way.
const StoreName = "touch-id"

// Wait is how long a prompt stays up.
const Wait = 60 * time.Second

const prefix = "ocluso-touch-id:1:"

// ErrDeclined means that the person said no or didn't answer.
type ErrDeclined struct{ Why string }

func (e ErrDeclined) Error() string { return e.Why }

// Backend stores sealed values in the OS keychain.
type Backend struct {
	Inner  keyring.Backend                // holds the sealed text
	Reason func(name, what string) string // the text in the prompt
	Before func(name string) error        // may refuse before a prompt appears
	Asking func(name string)              // the prompt is about to appear
	After  func(name string, err error)   // told how a prompt ended
	Locks  string                         // a file that makes prompts wait for each other
	ready  map[string]*Lock
	opened map[string]string // sealed texts this process saw open or made in a proven lock
}

func (b *Backend) Description() string { return "Touch ID on this Mac" }

// Asks tells the keyring router that reading prompts the user.
func (b *Backend) Asks() string { return "Touch ID" }

// Helper finds the program that talks to the Secure Enclave. It belongs to
// this very ocluso; PATH and the environment have no say.
func Helper() (string, error) {
	if p := testHelper(); p != "" {
		return p, nil
	}
	if runtime.GOOS != "darwin" {
		return "", errors.New("Touch ID keys need a Mac. On this system use --no-agents, or keep the key in a secret manager that asks you: ocluso sources")
	}
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(self); err == nil {
		self = r
	}
	dir := filepath.Dir(self)
	for _, p := range []string{filepath.Join(dir, "ocluso-touch-id"), filepath.Join(filepath.Dir(dir), "libexec", "ocluso-touch-id")} {
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", errors.New("the Touch ID helper (ocluso-touch-id) is missing next to ocluso; reinstall ocluso. Your Touch ID keys are still there")
}

type request struct {
	Do     string  `json:"do"`
	Blob   []byte  `json:"blob,omitempty"`
	Eph    []byte  `json:"eph,omitempty"`
	Reason string  `json:"reason,omitempty"`
	Wait   float64 `json:"wait,omitempty"`
	Quiet  bool    `json:"quiet,omitempty"`
	Plain  bool    `json:"plain,omitempty"`
}

type reply struct {
	Enclave bool   `json:"enclave"`
	Person  string `json:"person"`
	Blob    []byte `json:"blob"`
	Pub     []byte `json:"pub"`
	Secret  []byte `json:"secret"`
	Error   string `json:"error"`
	Detail  string `json:"detail"`
}

func call(r request, limit time.Duration) (*reply, error) {
	bin, err := Helper()
	if err != nil {
		return nil, err
	}
	in, _ := json.Marshal(r)
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin)
	cmd.Env = helperEnv()
	cmd.Stdin = bytes.NewReader(in)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ErrDeclined{"nobody answered the Touch ID prompt"}
	}
	var o reply
	if err != nil || json.Unmarshal(out, &o) != nil {
		return nil, errors.New("the Touch ID helper did not work; see: ocluso doctor")
	}
	switch o.Error {
	case "":
		return &o, nil
	case "nobody":
		return nil, nobody(o.Detail)
	case "cancelled":
		return nil, ErrDeclined{"the Touch ID prompt was declined"}
	case "timeout":
		return nil, ErrDeclined{"nobody answered the Touch ID prompt"}
	case "no-enclave":
		return nil, errors.New("this Mac has no Secure Enclave, which Touch ID keys need")
	case "other-mac":
		return nil, ErrGone
	case "refused":
		return nil, fmt.Errorf("this Mac did not open the key (%s). If it came from another Mac or from before this one was erased, it can't be opened here", o.Detail)
	}
	return nil, fmt.Errorf("the Touch ID helper failed: %s", strings.TrimSpace(o.Error+" "+o.Detail))
}

// ErrGone means that the sealed value belongs to another Mac.
var ErrGone = errors.New("it was locked on another Mac, or before this one was erased, and can't be opened here")

func nobody(why string) error {
	switch why {
	case "locked":
		return keyring.ErrNotRead{Store: "Touch ID", Why: "needs Touch ID, and the screen is locked"}
	case "away":
		return keyring.ErrNotRead{Store: "Touch ID", Why: "needs Touch ID, and nobody has used this Mac for 10 minutes. Move the mouse and try again"}
	}
	return keyring.ErrNotRead{Store: "Touch ID", Why: "needs Touch ID, which works only at the Mac itself, not over SSH or from a background service"}
}

// Ready reports why a prompt can't be shown right now. It shows none.
func Ready() error {
	if _, err := Helper(); err != nil {
		return err
	}
	if os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "" {
		return nobody("ssh")
	}
	s, err := call(request{Do: "status"}, 10*time.Second)
	switch {
	case err != nil:
		return err
	case !s.Enclave:
		return errors.New("this Mac has no Secure Enclave, which Touch ID keys need")
	case s.Person != "":
		return nobody(s.Person)
	}
	return nil
}

// Lock is a Secure Enclave key plus the secret it was seen to give back.
type Lock struct{ blob, eph, secret []byte }

func derive(shared, eph []byte) ([]byte, error) {
	return hkdf.Key(sha256.New, shared, eph, "ocluso-touch-id-1", 32)
}

// newLock makes a lock without trying it.
func newLock(plain bool) (*Lock, error) {
	k, err := call(request{Do: "new", Plain: plain}, 15*time.Second)
	if err != nil {
		return nil, err
	}
	pub, err := ecdh.P256().NewPublicKey(k.Pub)
	if err != nil || len(k.Blob) == 0 {
		return nil, errors.New("the Touch ID helper gave an unusable key")
	}
	e, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	shared, err := e.ECDH(pub)
	if err != nil {
		return nil, err
	}
	l := &Lock{blob: k.Blob, eph: e.PublicKey().Bytes()}
	l.secret, err = derive(shared, l.eph)
	return l, err
}

// Prepare has the user open a new lock for name, so that the next Set can
// store into it without asking. Call it before there is a value to lose.
func (b *Backend) Prepare(name string) error {
	if b.ready[name] != nil {
		return nil
	}
	if err := Ready(); err != nil {
		return err
	}
	l, err := newLock(false)
	if err != nil {
		return err
	}
	got, err := b.ask(name, "check that you can open ", l.blob, l.eph)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(got, l.secret) != 1 {
		return errors.New("the test opening gave a wrong result, so Touch ID was not used")
	}
	if b.ready == nil {
		b.ready = map[string]*Lock{}
	}
	b.ready[name] = l
	return nil
}

// ask shows the prompt. Prompts of several commands come one after another.
func (b *Backend) ask(name, what string, blob, eph []byte) (secret []byte, err error) {
	if b.Before != nil {
		if err := b.Before(name); err != nil {
			return nil, err
		}
	}
	if b.Locks != "" {
		f, err := os.OpenFile(b.Locks, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		for end := time.Now().Add(Wait); ; time.Sleep(100 * time.Millisecond) {
			if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
				break
			}
			if time.Now().After(end) {
				return nil, keyring.ErrNotRead{Store: "Touch ID", Why: "needs Touch ID, and another prompt is still waiting for an answer"}
			}
		}
		if b.Before != nil { // the prompt before this one may have been declined
			if err := b.Before(name); err != nil {
				return nil, err
			}
		}
	}
	if b.Asking != nil {
		b.Asking(name)
	}
	r, err := call(request{Do: "open", Blob: blob, Eph: eph, Reason: b.Reason(name, what), Wait: Wait.Seconds()}, Wait+10*time.Second)
	if b.After != nil {
		b.After(name, err)
	}
	if err != nil {
		return nil, err
	}
	if len(r.Secret) != 32 {
		return nil, errors.New("the Touch ID helper gave no usable answer")
	}
	return r.Secret, nil
}

func gcm(secret []byte) (cipher.AEAD, error) {
	c, err := aes.NewCipher(secret)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(c)
}

// seal encrypts value. The name is part of it: a sealed value moved to
// another name, whose prompt you might accept, does not open.
func (l *Lock) seal(name, value string) (string, error) {
	g, err := gcm(l.secret)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	e := base64.RawStdEncoding.EncodeToString
	return prefix + e(l.blob) + ":" + e(l.eph) + ":" + e(g.Seal(nonce, nonce, []byte(value), []byte(name))), nil
}

func split(s string) (blob, eph, box []byte, err error) {
	rest, ok := strings.CutPrefix(s, prefix)
	p := strings.Split(rest, ":")
	if !ok || len(p) != 3 {
		return nil, nil, nil, errors.New("the stored Touch ID copy is damaged or from a newer ocluso")
	}
	var out [3][]byte
	for i := range p {
		if out[i], err = base64.RawStdEncoding.DecodeString(p[i]); err != nil || len(out[i]) == 0 {
			return nil, nil, nil, errors.New("the stored Touch ID copy is damaged")
		}
	}
	return out[0], out[1], out[2], nil
}

func unseal(secret []byte, name string, box []byte) (string, error) {
	g, err := gcm(secret)
	if err != nil {
		return "", err
	}
	if len(box) < g.NonceSize() {
		return "", errors.New("the stored Touch ID copy is damaged")
	}
	v, err := g.Open(nil, box[:g.NonceSize()], box[g.NonceSize():], []byte(name))
	if err != nil {
		return "", errors.New("the stored Touch ID copy is not " + name + "'s, or was changed")
	}
	return string(v), nil
}

// Set replaces name's value. The old one stays until the new one is stored in
// a lock the user has opened.
func (b *Backend) Set(name, value string) error {
	if err := b.Prepare(name); err != nil {
		return err
	}
	l := b.ready[name]
	s, err := l.seal(name, value)
	if err != nil {
		return err
	}
	before, berr := b.Inner.Get(name)
	if err := b.Inner.Set(name, s); err != nil {
		return err
	}
	// What is in the keychain now, opened with the secret the enclave gave.
	got, err := b.Inner.Get(name)
	if err == nil {
		var blob, eph, box []byte
		if blob, eph, box, err = split(got); err == nil {
			got, err = unseal(l.secret, name, box)
			if !bytes.Equal(blob, l.blob) || !bytes.Equal(eph, l.eph) || got != value {
				err = errors.New("it reads back differently")
			}
		}
	}
	if err != nil {
		if berr == nil {
			_ = b.Inner.Set(name, before)
		}
		return fmt.Errorf("the Touch ID copy could not be verified: %w", err)
	}
	b.note(name, s)
	return nil // the lock stays usable for name while this command runs
}

func (b *Backend) note(name, sealed string) {
	if b.opened == nil {
		b.opened = map[string]string{}
	}
	b.opened[name] = sealed
}

// Proven reports whether the keychain still holds the very copy that this
// process stored or opened. Check it before giving up any other copy.
func (b *Backend) Proven(name string) bool {
	s, err := b.Inner.Get(name)
	return err == nil && s != "" && b.opened[name] == s
}

// Get asks the user and returns the value.
func (b *Backend) Get(name string) (string, error) {
	s, err := b.Inner.Get(name)
	if err != nil {
		return "", err
	}
	blob, eph, box, err := split(s)
	if err != nil {
		return "", err
	}
	if err := Ready(); err != nil {
		return "", err
	}
	secret, err := b.ask(name, "", blob, eph)
	if err != nil {
		return "", err
	}
	v, err := unseal(secret, name, box)
	if err == nil {
		b.note(name, s)
	}
	return v, err
}

func (b *Backend) Delete(name string) error { return b.Inner.Delete(name) }
