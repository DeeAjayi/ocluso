package cli

import (
	"errors"
	"fmt"
	"time"

	"github.com/oladipupo/tokenward/internal/audit"
	"github.com/oladipupo/tokenward/internal/checks"
	"github.com/oladipupo/tokenward/internal/store"
)

// storeNewToken writes value to the token's store and records metadata.
// storeName "" uses the default store. detect fills the provider from the
// value's format. Shared by `add` and the MCP request_token flow.
func (a *App) storeNewToken(t *store.Token, value, storeName string, detect bool, via string) (backendDesc, detected string, err error) {
	if detect && t.Provider == "" {
		if d := checks.Detect(value, t.Env...); d != "" {
			t.Provider, detected = d, d
		}
	}
	jwtExpiry(t, value)
	kr, err := a.keyring()
	if err != nil {
		return "", "", err
	}
	if storeName != "" {
		kr.Assign(t.Name, storeName)
	}
	t.Store = kr.StoreName(t.Name)
	if err := kr.Set(t.Name, value); err != nil {
		return "", "", err
	}
	b, err := kr.For(t.Name)
	if err != nil {
		return "", "", err
	}
	if err := a.update(func(f *store.File) error {
		if err := f.Conflict(t); err != nil {
			return err
		}
		f.Put(t)
		a.syncShims(f)
		return nil
	}); err != nil {
		return "", "", err
	}
	a.audit(audit.Entry{Event: "add", Via: via, Tokens: []string{t.Name}, Result: "provider " + firstNonEmpty(t.Provider, "none")})
	return b.Description(), detected, nil
}

// rotateValue replaces a token's value and records the rotation.
// expires (optional) sets a manual expiry. Shared by `rotate` and MCP.
func (a *App) rotateValue(name, value string, expires *time.Time, via string) (time.Time, error) {
	kr, err := a.keyring()
	if err != nil {
		return time.Time{}, err
	}
	if old, err := kr.Get(name); err == nil && old == value {
		return time.Time{}, errors.New("the new value is identical to the stored one; nothing rotated")
	}
	if err := kr.Set(name, value); err != nil {
		return time.Time{}, err
	}
	now := a.Now().UTC()
	return now, a.recordRotation(name, value, expires, now, via)
}

// recordRotation updates the metadata after a new value was stored.
func (a *App) recordRotation(name, value string, expires *time.Time, now time.Time, via string) error {
	err := a.update(func(f *store.File) error {
		t := f.Get(name)
		if t == nil {
			return fmt.Errorf("token %s disappeared", name)
		}
		t.RotatedAt = &now
		t.LastCheck = nil
		if t.ExpirySource != "manual" {
			t.ExpiresAt, t.ExpirySource = nil, ""
		}
		if expires != nil {
			t.ExpiresAt, t.ExpirySource = expires, "manual"
		}
		jwtExpiry(t, value)
		return nil
	})
	if err == nil {
		a.audit(audit.Entry{Event: "rotate", Via: via, Tokens: []string{name}})
	}
	return err
}
