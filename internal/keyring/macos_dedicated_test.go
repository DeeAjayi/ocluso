//go:build darwin

package keyring

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// TestDedicatedKeychain exercises the broker daemon's keychain backend against
// a real, temporary keychain file (no login keychain, no root needed).
func TestDedicatedKeychain(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ocluso-test.keychain-db")
	const pw = "unlock-pw-not-a-secret"

	if out, err := exec.Command("/usr/bin/security", "create-keychain", "-p", pw, path).CombinedOutput(); err != nil {
		t.Fatalf("create-keychain: %v: %s", err, out)
	}
	t.Cleanup(func() { exec.Command("/usr/bin/security", "delete-keychain", path).Run() })

	k := newMacOSKeychain("ocluso-test", path, pw)

	if _, err := k.Get("MISSING"); err != ErrNotFound {
		t.Fatalf("Get missing: got %v, want ErrNotFound", err)
	}
	const val = "ghp_dedicated_value_123456"
	if err := k.Set("TOK", val); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, err := k.Get("TOK")
	if err != nil || got != val {
		t.Fatalf("Get after Set: got %q, err %v", got, err)
	}
	if err := k.Delete("TOK"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := k.Get("TOK"); err != ErrNotFound {
		t.Fatalf("Get after Delete: got %v, want ErrNotFound", err)
	}
}
