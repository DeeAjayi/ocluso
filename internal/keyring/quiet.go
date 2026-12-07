package keyring

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

// Some work happens without the user asking for it: a git hook, a health
// check. It may only touch stores that answer by themselves. 1Password asks
// for Touch ID, and any store added later counts as asking until it is listed
// here.

// Quiet reports whether the named store hands out values without asking.
func Quiet(store string) bool {
	if store == "macos-keychain" || store == "secret-service" {
		return true
	}
	extraMu.Lock()
	defer extraMu.Unlock()
	_, ok := extraBackends[store] // test builds only
	return ok
}

// ErrSlow means that a store did not answer in time.
var ErrSlow = errors.New("no answer from the keychain")

// Has reports whether b holds a value for name without reading it, where the
// store allows that, and without ever asking the user anything. Use it only
// with Quiet stores.
func Has(b Backend, name string, wait time.Duration) (bool, error) {
	if err := ValidateName(name); err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	var out, errb bytes.Buffer
	switch k := b.(type) {
	case *macOS:
		// Without -w this prints the item's attributes only, which works even
		// while the keychain is locked.
		cmd := exec.CommandContext(ctx, k.bin, "find-generic-password", "-s", k.service, "-a", name)
		cmd.Stderr = &errb
		err := cmd.Run()
		var ee *exec.ExitError
		switch {
		case err == nil:
			return true, nil
		case ctx.Err() != nil:
			return false, ErrSlow
		case errors.As(err, &ee) && ee.ExitCode() == 44:
			return false, nil
		}
		return false, errors.New(firstLine(strings.TrimSpace(errb.String()), err))
	case *secretService:
		bin, err := k.bin()
		if err != nil {
			return false, err
		}
		// Unlike lookup, search never asks to unlock. Each item it finds starts
		// with a line like "[/org/freedesktop/secrets/collection/login/1]".
		cmd := exec.CommandContext(ctx, bin, "search", "service", k.service, "account", name)
		cmd.Stdout, cmd.Stderr = &out, &errb
		err = cmd.Run()
		switch {
		case strings.HasPrefix(out.String(), "[/") || strings.HasPrefix(errb.String(), "[/"):
			return true, nil
		case ctx.Err() != nil:
			return false, ErrSlow
		case err != nil && errb.Len() > 0:
			return false, errors.New("secret-tool could not reach the Secret Service")
		}
		return false, nil
	}
	_, err := b.Get(name)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}
