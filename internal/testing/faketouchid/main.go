// Command faketouchid stands in for the Secure Enclave helper in tests. Its
// keys live in $FAKE_TOUCHID_DIR ("this Mac"). The file "answer" there says
// what the person does: yes (default), cancelled, timeout, locked or away.
// Every prompt's text is added to "prompts".
package main

import (
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	dir := os.Getenv("FAKE_TOUCHID_DIR")
	var r struct {
		Do, Reason string
		Blob, Eph  []byte
	}
	json.NewDecoder(os.Stdin).Decode(&r)
	out := func(m map[string]any) { json.NewEncoder(os.Stdout).Encode(m); os.Exit(0) }
	b, _ := os.ReadFile(filepath.Join(dir, "answer"))
	say := strings.TrimSpace(string(b))
	person := map[string]string{"locked": "locked", "away": "away"}[say]
	switch r.Do {
	case "status":
		out(map[string]any{"enclave": say != "no-enclave", "person": person})
	case "new":
		k, _ := ecdh.P256().GenerateKey(rand.Reader)
		id := make([]byte, 140)
		rand.Read(id)
		os.WriteFile(filepath.Join(dir, hex.EncodeToString(id[:8])), k.Bytes(), 0o600)
		out(map[string]any{"blob": id, "pub": k.PublicKey().Bytes()})
	case "open":
		if person != "" {
			out(map[string]any{"error": "nobody", "detail": person})
		}
		raw, err := os.ReadFile(filepath.Join(dir, hex.EncodeToString(r.Blob[:8])))
		if err != nil {
			out(map[string]any{"error": "other-mac"})
		}
		f, _ := os.OpenFile(filepath.Join(dir, "prompts"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		fmt.Fprintln(f, strings.ReplaceAll(r.Reason, "\n", " ")) // one prompt per line
		f.Close()
		if say == "cancelled" || say == "timeout" {
			out(map[string]any{"error": say})
		}
		k, _ := ecdh.P256().NewPrivateKey(raw)
		e, _ := ecdh.P256().NewPublicKey(r.Eph)
		s, _ := k.ECDH(e)
		key, _ := hkdf.Key(sha256.New, s, r.Eph, "ocluso-touch-id-1", 32)
		if say == "wrong" {
			key[0] ^= 1
		}
		out(map[string]any{"secret": key})
	}
}
