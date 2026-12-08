// Package keyfile knows the files that are keys: SSH keys, signing keys,
// service accounts, certificate bundles.
//
// A keychain's command-line tool takes short, one-line values. So a key file
// is kept as a box: encrypted in ocluso's own folder, with a random key of 32
// bytes that is stored like any other value (keychain, 1Password, Touch ID).
// The box is of no use without it.
package keyfile

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
)

// MaxSize is the largest file that counts as a key.
const MaxSize = 256 << 10

const boxVersion = "ocluso-box-1\n"

// NewKey returns a key for a box.
func NewKey() string {
	b := make([]byte, 32)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func seal(key string) (cipher.AEAD, error) {
	k, err := hex.DecodeString(key)
	if err != nil || len(k) != 32 {
		return nil, errors.New("the stored value is not the key of a key file")
	}
	c, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(c)
}

// WriteBox encrypts data into path, which must be new. name is bound to it, so one
// box can't be passed off as another.
func WriteBox(path, key, name string, data []byte) error {
	g, err := seal(key)
	if err != nil {
		return err
	}
	nonce := make([]byte, g.NonceSize())
	rand.Read(nonce)
	out := append([]byte(boxVersion), nonce...)
	out = g.Seal(out, nonce, data, []byte(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".box-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(out)
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	if err := os.Link(tmp.Name(), path); err != nil { // never over another one
		return err
	}
	return SyncDir(filepath.Dir(path))
}

// SyncDir makes sure that a name just added to dir survives a power cut.
func SyncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

// ReadBox opens a box.
func ReadBox(path, key, name string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	g, err := seal(key)
	if err != nil {
		return nil, err
	}
	n := len(boxVersion) + g.NonceSize()
	if len(b) < n || string(b[:len(boxVersion)]) != boxVersion {
		return nil, errors.New("the stored key file is damaged")
	}
	out, err := g.Open(nil, b[len(boxVersion):n], b[n:], []byte(name))
	if err != nil {
		return nil, errors.New("the stored key file is damaged, or its key was replaced")
	}
	return out, nil
}
