package sources

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// Keeper, Proton Pass, Dashlane and LastPass.

const (
	keeperRef = "keeper://EG6KdJaaLG7esRZbMnfbFA/field/password"
	protonRef = "pass://AbCd1234==/EfGh5678/password"
	dlRef     = "dl://3a1f6b2c-0d4e-4f5a-9b8c-7d6e5f4a3b2c/password"
	lpassRef  = "lastpass://1234567890/password"
)

func TestFourMoreManagersRead(t *testing.T) {
	for _, c := range []struct{ ref, bin, argv string }{
		{keeperRef, "ksm", "secret|notation|" + keeperRef},
		{"keeper://EG6KdJaaLG7esRZbMnfbFA/custom_field/api key", "ksm", "secret|notation|keeper://EG6KdJaaLG7esRZbMnfbFA/custom_field/api key"},
		{protonRef, "pass-cli", "item|view|" + protonRef},
		{"pass://My Vault/My Item/Staging.password", "pass-cli", "item|view|pass://My Vault/My Item/Staging.password"},
		{dlRef, "dcli", "read|" + dlRef},
		{lpassRef, "lpass", "show|--color=never|--password|1234567890"},
		{"lastpass://12/api key", "lpass", "show|--color=never|--field=api key|12"},
	} {
		o, argv := tool(t, c.bin, "echo "+secret)
		if v, err := read(o, c.ref); v != secret || err != nil {
			t.Errorf("%s: %q %v", c.ref, v, err)
		}
		if argv() != c.argv {
			t.Errorf("%s ran\n  %s, want\n  %s", c.ref, argv(), c.argv)
		}
	}
}

func TestFourMoreManagersRejectHostileReferences(t *testing.T) {
	for _, r := range []string{
		"keeper://", "keeper://EG6KdJaaLG7esRZbMnfbFA", "keeper://EG6KdJaaLG7esRZbMnfbFA/field", "keeper://My Title/field/password", "keeper://EG6KdJaaLG7esRZbMnfbFA/file/x",
		"keeper://EG6KdJaaLG7esRZbMnfbFA/field/password[0]", "keeper://EG6KdJaaLG7esRZbMnfbFA/field/pass\\word", "keeper://EG6KdJaaLG7esRZbMnfbFA/field/-x", "keeper://EG6KdJaaLG7esRZbMnfbFA/field/../x",
		"keeper://EG6KdJaaLG7esRZbMnfbFA/field/a\nb", "keeper://EG6KdJaaLG7esRZbMnfbFA/field/password/x",
		"pass://", "pass://a/b", "pass://a/b/", "pass://a/b/c?totp=uri", "pass://a/b/c/d", "pass://a/b/-c", "pass://a/b /c", "pass://a /b/c", "pass://a/b/%2e", "pass://a/b/c%20d", "pass://a/../c", "pass://a/b/$HOME", "pass://a/b/`id`", "pass://a/b/c;id", "pass://a//c", "pass://a/b/c\n", "pass://a/b/c#x",
		"dl://", "dl://x/password", "dl://My Title/password", "dl://3a1f6b2c-0d4e-4f5a-9b8c-7d6e5f4a3b2c", "dl://3a1f6b2c-0d4e-4f5a-9b8c-7d6e5f4a3b2c/password?otp", "dl://3a1f6b2c-0d4e-4f5a-9b8c-7d6e5f4a3b2c/-x",
		"dl://3a1f6b2c-0d4e-4f5a-9b8c-7d6e5f4a3b2c/a/b", "dl://{3a1f6b2c-0d4e-4f5a-9b8c-7d6e5f4a3b2c}/password", "dl://3a1f6b2c-0d4e-4f5a-9b8c-7d6e5f4a3b2c/pass word",
		"lastpass://", "lastpass://x/password", "lastpass://-1/password", "lastpass://12", "lastpass://12/", "lastpass://12/-x", "lastpass://12/a/b", "lastpass://12/$X", "lastpass://12/a;b", "lastpass://My Entry/password", "lastpass://12/a\n",
		"lastpass://" + strings.Repeat("1", 30) + "/password",
	} {
		if _, err := Parse(r); err == nil {
			t.Errorf("accepted %q", r)
		}
	}
}

func TestFourMoreManagersFail(t *testing.T) {
	for _, c := range []struct{ name, ref, bin, script, kind, says string }{
		{"keeper missing", keeperRef, "ksm", "echo \"ksm had a problem: Notation error - no records match record UID/Title: 'x'\" >&2; exit 1", NotFound, "no such secret"},
		{"keeper field", keeperRef, "ksm", "echo \"ksm had a problem: Notation error - Record EG6KdJaaLG7esRZbMnfbFA has no fields matching the search criteria 'password'\" >&2; exit 1", NoField, "no such field"},
		{"keeper signed out", keeperRef, "ksm", "echo 'ksm had a problem: The Keeper SDK client has not been loaded. The INI config might not be set.' >&2; exit 1", SignedOut, "ksm profile init"},
		{"keeper no profile", keeperRef, "ksm", "echo 'ksm had a problem: Cannot determine the active profile.' >&2; exit 1", SignedOut, "ksm profile init"},
		{"keeper several records", keeperRef, "ksm", "echo \"ksm had a problem: Notation error - multiple records match record 'x'\" >&2; exit 1", Failed, "multiple records match"},
		{"proton signed out", protonRef, "pass-cli", "echo 'Error: This operation requires an authenticated client' >&2; exit 1", SignedOut, "pass-cli login"},
		{"proton locked keyring", protonRef, "pass-cli", "echo 'Error: Could not get local key from keyring' >&2; exit 1", SignedOut, "pass-cli login"},
		{"proton missing", protonRef, "pass-cli", "echo 'Error: Error retrieving item\n\nCaused by: Item not found' >&2; exit 1", NotFound, "no such secret"},
		{"proton session ended", protonRef, "pass-cli", "echo 'Your session has been invalidated and you have been logged out automatically.' >&2; exit 1", SignedOut, "pass-cli login"},
		{"proton agent session", protonRef, "pass-cli", "echo 'Agent sessions must set the PROTON_PASS_AGENT_REASON environment variable before running commands.' >&2; exit 1", Failed, "PROTON_PASS_AGENT_REASON"},
		{"proton field", protonRef, "pass-cli", "echo 'Field does not exist' >&2; exit 1", NoField, "no such field"},
		{"dashlane signed out", dlRef, "dcli", "echo 'error: User force closed the prompt with 0 null' >&2; exit 1", SignedOut, "dcli sync"},
		{"dashlane locked", dlRef, "dcli", "echo 'Please enter your master password:' >&2; exit 1", SignedOut, "dcli sync"},
		{"dashlane presence", dlRef, "dcli", "echo 'User presence verification failed: cancelled' >&2; exit 1", SignedOut, "dcli sync"},
		{"dashlane missing", dlRef, "dcli", `echo 'error: No matching item found for "{3a1f6b2c}"' >&2; exit 1`, NotFound, "no such secret"},
		{"dashlane field", dlRef, "dcli", `echo 'error: No matching field found for "password" in "x"' >&2; exit 1`, NoField, "no such field"},
		{"lastpass signed out", lpassRef, "lpass", "echo 'Error: Could not find decryption key. Perhaps you need to login with `lpass login`.' >&2; exit 1", SignedOut, "lpass login"},
		{"lastpass locked", lpassRef, "lpass", "echo 'Please enter the LastPass master password for <me@example.com>.' >&2; echo 'Error: Could not find decryption key. Perhaps you need to login.' >&2; exit 1", SignedOut, "lpass login"},
		{"lastpass no session", lpassRef, "lpass", "echo 'Could not find session. Perhaps you need to login with `lpass login`.' >&2; exit 1", SignedOut, "lpass login"},
		{"lastpass missing", lpassRef, "lpass", "echo 'Could not find specified account(s).' >&2; exit 1", NotFound, "no such secret"},
		{"lastpass field", lpassRef, "lpass", "echo \"Could not find specified field 'x'.\" >&2; exit 1", NoField, "no such field"},
		{"lastpass several matches", lpassRef, "lpass", "echo 'Multiple matches found.'; echo 'a [id: 1]'", NotFound, "use the entry's ID"},
		{"keeper several lines", keeperRef, "ksm", "echo one; echo " + secret, BadValue, "several lines"},
		{"proton several lines", protonRef, "pass-cli", "echo one; echo " + secret, BadValue, "several lines"},
		{"dashlane several lines", dlRef, "dcli", "echo one; echo " + secret, BadValue, "several lines"},
		{"lastpass several lines", lpassRef, "lpass", "echo one; echo " + secret, BadValue, "several lines"},
		{"keeper missing tool", keeperRef, "other", "", NotInstalled, "ksm"},
		{"proton missing tool", protonRef, "other", "", NotInstalled, "pass-cli"},
		{"dashlane missing tool", dlRef, "other", "", NotInstalled, "dcli"},
		{"lastpass missing tool", lpassRef, "other", "", NotInstalled, "lpass"},
	} {
		t.Run(c.name, func(t *testing.T) {
			o, _ := tool(t, c.bin, c.script)
			v, err := read(o, c.ref)
			var e *Error
			if v != "" || !errors.As(err, &e) || e.Kind != c.kind || !strings.Contains(e.Msg, c.says) {
				t.Fatalf("%q, %v", v, err)
			}
			if (c.kind == SignedOut || c.kind == NotInstalled) != Passing(err) || strings.Contains(err.Error(), secret) {
				t.Fatal("wrong Passing, or the error shows the value")
			}
		})
	}
}

func TestFourMoreManagersHangOnce(t *testing.T) {
	for _, c := range []struct{ ref, bin string }{{keeperRef, "ksm"}, {protonRef, "pass-cli"}, {dlRef, "dcli"}, {lpassRef, "lpass"}} {
		o, _ := tool(t, c.bin, "/bin/sleep 30")
		o.Timeout = 2 * time.Second
		s, _ := Parse(c.ref)
		b := NewBackend(s, map[string]string{"A": c.ref, "B": c.ref}, o)
		start := time.Now()
		for _, n := range []string{"A", "B"} {
			if _, err := b.Get(n); !Passing(err) || !strings.Contains(err.Error(), "did not answer") {
				t.Fatalf("%s: %v", c.bin, err)
			}
		}
		if time.Since(start) > 6*time.Second {
			t.Fatalf("%s asked twice: %v", c.bin, time.Since(start))
		}
	}
}

// None of them gets a way to sign in or to ask for a password, and none is
// given a terminal to ask on.
func TestFourMoreManagersNeverAsk(t *testing.T) {
	for k, v := range map[string]string{"KSM_TOKEN": "x", "KSM_CLI_TOKEN": "x", "PROTON_PASS_PERSONAL_ACCESS_TOKEN": "x", "DASHLANE_MASTER_PASSWORD": "x", "LPASS_PINENTRY": "/bin/evil", "PROTON_PASS_EXTRA_PASSWORD_FILE": "/x", "PROTON_PASS_EXTRA_PASSWORD": "x",
		"LPASS_ASKPASS": "/bin/evil", "LPASS_DISABLE_PINENTRY": "0", "OTHER_TOKEN": "x", "KSM_CLI_PROFILE": "mine", "LPASS_HOME": "/mine"} {
		t.Setenv(k, v)
	}
	for _, c := range []struct{ ref, bin, check string }{
		{keeperRef, "ksm", `[ -z "$KSM_TOKEN$KSM_CLI_TOKEN$OTHER_TOKEN" ] && [ "$KSM_CLI_PROFILE" = mine ]`},
		{protonRef, "pass-cli", `[ -z "$PROTON_PASS_PERSONAL_ACCESS_TOKEN$PROTON_PASS_EXTRA_PASSWORD$PROTON_PASS_EXTRA_PASSWORD_FILE$OTHER_TOKEN" ]`},
		{lpassRef, "lpass", `[ -z "$LPASS_ASKPASS$LPASS_PINENTRY$OTHER_TOKEN" ] && [ "$LPASS_DISABLE_PINENTRY" = 1 ] && [ "$LPASS_HOME" = /mine ]`},
		{dlRef, "dcli", `[ -z "$DASHLANE_MASTER_PASSWORD$OTHER_TOKEN" ]`},
	} {
		o, _ := tool(t, c.bin, c.check+" && echo "+secret+` && ! ( : > /dev/tty ) 2>/dev/null`)
		if v, err := read(o, c.ref); v != secret {
			t.Errorf("%s: %v", c.bin, err)
		}
	}
}
