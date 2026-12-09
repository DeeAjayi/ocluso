package broker

import (
	"strings"
	"testing"
)

func TestInstallPlan(t *testing.T) {
	p := DefaultPlan("_ocluso", 501, "/usr/local/bin/ocluso")

	plist := p.Plist()
	for _, want := range []string{
		"<key>UserName</key><string>_ocluso</string>",
		"<string>/usr/local/bin/ocluso</string>",
		"<string>broker</string>",
		"<string>serve</string>",
		"<string>--owner</string><string>501</string>",
		"<string>--keychain</string>",
		p.Socket,
		p.Keychain,
	} {
		if !strings.Contains(plist, want) {
			t.Errorf("plist missing %q:\n%s", want, plist)
		}
	}

	script := p.Script()
	for _, want := range []string{
		"sysadminctl -addUser",
		"create-keychain",
		"unlock-keychain",
		"launchctl bootstrap system",
		p.PlistPath,
		p.PasswordFile,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("install script missing %q", want)
		}
	}
	// The install script must embed the exact plist it loads.
	if !strings.Contains(script, strings.TrimSpace(plist)) {
		t.Error("install script does not embed the plist")
	}

	if un := p.UninstallScript(); !strings.Contains(un, "bootout") || !strings.Contains(un, "delete-keychain") {
		t.Errorf("uninstall script incomplete:\n%s", un)
	}
	if m := p.MigrateScript(); !strings.Contains(m, "ocluso list --quiet") || !strings.Contains(m, "sudo -u") {
		t.Errorf("migrate script incomplete:\n%s", m)
	}
}

func TestDefaultPlanPaths(t *testing.T) {
	p := DefaultPlan("_ocluso", 501, "/x")
	if !strings.HasPrefix(p.Keychain, "/Users/_ocluso/Library/Keychains/") {
		t.Errorf("keychain path: %s", p.Keychain)
	}
	if p.OwnerUID != 501 {
		t.Errorf("owner: %d", p.OwnerUID)
	}
}
