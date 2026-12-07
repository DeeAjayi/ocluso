package keyring

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// macOS backend: generic passwords in the default (login) keychain,
// service=<service>, account=<token name>.
type macOS struct {
	service string
	bin     string
}

func newMacOS(service string) *macOS { return &macOS{service: service, bin: "/usr/bin/security"} }

func (k *macOS) Description() string { return "macOS Keychain (service " + k.service + ")" }

// maxInteractiveLine is the line limit of `security -i`.
const maxInteractiveLine = 4000

func (k *macOS) Set(name, value string) error {
	if err := ValidateName(name); err != nil {
		return err
	}
	// `security -i` reads commands from stdin, so the value never appears in
	// argv. -X takes the password as hex, which avoids any quoting issues.
	line := fmt.Sprintf("add-generic-password -U -s %s -a %s -l %s -X %s\n",
		k.service, name, quote("tokenward: "+name), hex.EncodeToString([]byte(value)))
	if len(line) > maxInteractiveLine {
		return fmt.Errorf("value too long for the macOS keychain CLI (%d bytes max)", (maxInteractiveLine-200)/2)
	}
	cmd := exec.Command(k.bin, "-i")
	cmd.Stdin = strings.NewReader(line)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("keychain write failed: %s", sanitize(out.String(), value))
	}
	// `security -i` can exit 0 even when the command failed; verify.
	got, err := k.Get(name)
	if err != nil {
		return fmt.Errorf("keychain write could not be verified: %v (%s)", err, sanitize(out.String(), value))
	}
	if got != value {
		return errors.New("keychain write could not be verified: stored value differs")
	}
	return nil
}

func (k *macOS) Get(name string) (string, error) {
	if err := ValidateName(name); err != nil {
		return "", err
	}
	cmd := exec.Command(k.bin, "find-generic-password", "-s", k.service, "-a", name, "-w")
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 44 {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("keychain read failed: %s", strings.TrimSpace(errb.String()))
	}
	return strings.TrimSuffix(out.String(), "\n"), nil
}

func (k *macOS) Delete(name string) error {
	if err := ValidateName(name); err != nil {
		return err
	}
	cmd := exec.Command(k.bin, "delete-generic-password", "-s", k.service, "-a", name)
	var errb bytes.Buffer
	cmd.Stdout = &bytes.Buffer{}
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 44 {
			return ErrNotFound
		}
		return fmt.Errorf("keychain delete failed: %s", strings.TrimSpace(errb.String()))
	}
	return nil
}

func quote(s string) string { return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"` }

// sanitize makes sure an error message can never carry the value (or its hex).
func sanitize(msg, value string) string {
	msg = strings.TrimSpace(msg)
	if value != "" {
		msg = strings.ReplaceAll(msg, value, "[REDACTED]")
		msg = strings.ReplaceAll(msg, hex.EncodeToString([]byte(value)), "[REDACTED]")
	}
	return msg
}
