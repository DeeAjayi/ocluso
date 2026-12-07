package keyring

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func standIn(t *testing.T, name, script string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// Has must never ask for the value (-w, -g) or for the keychain to be unlocked.
func TestHasMacOS(t *testing.T) {
	k := newMacOS("ocluso")
	k.bin = standIn(t, "security", `case "$*" in
"find-generic-password -s ocluso -a YES") exit 0 ;;
"find-generic-password -s ocluso -a NO") exit 44 ;;
"find-generic-password -s ocluso -a SLOW") exec sleep 5 ;;
esac
echo "security: broken" >&2; exit 1
`)
	for name, want := range map[string]bool{"YES": true, "NO": false} {
		if has, err := Has(k, name, 5*time.Second); has != want || err != nil {
			t.Errorf("%s: %v %v", name, has, err)
		}
	}
	if _, err := Has(k, "SLOW", 100*time.Millisecond); !errors.Is(err, ErrSlow) {
		t.Errorf("slow: %v", err)
	}
	if _, err := Has(k, "OTHER", 5*time.Second); err == nil || err.Error() != "security: broken" {
		t.Errorf("broken: %v", err)
	}
	if _, err := Has(k, "-w", time.Second); err == nil {
		t.Error("an option passed as a name")
	}
}

func TestHasSecretService(t *testing.T) {
	bin := standIn(t, "secret-tool", `case "$*" in
"search service ocluso account YES") echo "[/org/freedesktop/secrets/collection/login/1]"; echo "secret = value"; exit 0 ;;
"search service ocluso account LOCKED") echo "[/1]"; exit 0 ;;
"search service ocluso account NO") exit 0 ;;
esac
echo "secret-tool: Cannot autolaunch D-Bus" >&2; exit 1
`)
	t.Setenv("PATH", filepath.Dir(bin)+":/usr/bin:/bin")
	s := newSecretService("ocluso")
	for name, want := range map[string]bool{"YES": true, "LOCKED": true, "NO": false} {
		if has, err := Has(s, name, 5*time.Second); has != want || err != nil {
			t.Errorf("%s: %v %v", name, has, err)
		}
	}
	if _, err := Has(s, "OTHER", 5*time.Second); err == nil {
		t.Error("no D-Bus: no error")
	}
}

// A store that is not known to be quiet counts as one that asks.
func TestQuiet(t *testing.T) {
	for name, want := range map[string]bool{"macos-keychain": true, "secret-service": true, OnePasswordName: false, "aws-profile": false, "vault": false, "": false} {
		if Quiet(name) != want {
			t.Errorf("Quiet(%q) = %v", name, !want)
		}
	}
}

// A locked keychain is not waited for, and the program asking is stopped.
func TestGetWithin(t *testing.T) {
	k := newMacOS("ocluso")
	left := filepath.Join(t.TempDir(), "left")
	k.bin = standIn(t, "security", `case "$*" in
"find-generic-password -s ocluso -a YES -w") echo "a value" ;;
"find-generic-password -s ocluso -a SLOW -w") sleep 2; touch '`+left+`' ;;
*) exit 44 ;;
esac
`)
	if v, err := GetWithin(k, "YES", 5*time.Second); v != "a value" || err != nil {
		t.Errorf("%q %v", v, err)
	}
	if _, err := GetWithin(k, "NO", 5*time.Second); err == nil {
		t.Error("no error for a missing value")
	}
	start := time.Now()
	if _, err := GetWithin(k, "SLOW", 100*time.Millisecond); !errors.Is(err, ErrSlow) || time.Since(start) > 1500*time.Millisecond {
		t.Errorf("%v after %s", err, time.Since(start))
	}
	time.Sleep(2500 * time.Millisecond)
	if _, err := os.Stat(left); err == nil {
		t.Error("the program went on")
	}
}
