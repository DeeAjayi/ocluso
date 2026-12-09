package broker

import (
	"encoding/xml"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

func TestInstallPlan(t *testing.T) {
	p := DefaultPlan("_ocluso", 501, "/usr/local/bin/ocluso")
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}

	plist := p.Plist()
	for _, want := range []string{
		"<key>UserName</key><string>_ocluso</string>",
		"<string>" + p.Exe + "</string>",
		"<string>broker</string>",
		"<string>serve</string>",
		"<string>--owner</string><string>501</string>",
		"<string>--policy</string><string>" + p.Policy + "</string>",
		"<string>--keychain</string>",
		"<key>OCLUSO_HOME</key><string>" + p.Home + "</string>",
		p.Socket,
		p.Keychain,
	} {
		if !strings.Contains(plist, want) {
			t.Errorf("plist missing %q:\n%s", want, plist)
		}
	}
	// The daemon must not run the copy in the person's folders: anything
	// running as them could replace it, and with it the daemon.
	if strings.Contains(plist, "/usr/local/bin/ocluso") {
		t.Error("the LaunchDaemon runs the user's own copy of ocluso")
	}

	script := p.Script()
	for _, want := range []string{
		"sysadminctl -addUser",
		"create-keychain",
		`install -o root -g wheel -m 755 "$SRC" "$EXE"`,
		"launchctl bootstrap system",
		p.PlistPath,
		p.PasswordFile,
		p.Policy,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("install script missing %q", want)
		}
	}
	// The install script must embed the exact plist it loads.
	if !strings.Contains(script, plist) {
		t.Error("install script does not embed the plist")
	}

	if un := p.UninstallScript(); !strings.Contains(un, "bootout") || !strings.Contains(un, "delete-keychain") {
		t.Errorf("uninstall script incomplete:\n%s", un)
	}
	m := p.MigrateScript()
	if !strings.Contains(m, "ocluso list --quiet") || !strings.Contains(m, "sudo -u") {
		t.Errorf("migrate script incomplete:\n%s", m)
	}
	// It copies; saying "moved" would tell people their login keychain is clean.
	if strings.Contains(m, "moved") || !strings.Contains(m, "ocluso remove NAME") {
		t.Error("the migrate script must say that the originals stay until removed")
	}
}

// A keychain password or a key on a command line can be read by every user of
// the machine with ps. They may only ever travel on stdin.
func TestScriptsKeepSecretsOffCommandLines(t *testing.T) {
	p := DefaultPlan("_ocluso", 501, "/usr/local/bin/ocluso")
	onArgv := regexp.MustCompile(`security +[a-z-]+ .*(-p|-w|-X) +"?\$`)
	for name, s := range map[string]string{"install": p.Script(), "migrate": p.MigrateScript(), "uninstall": p.UninstallScript()} {
		for _, line := range strings.Split(s, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "#") {
				continue
			}
			if onArgv.MatchString(line) {
				t.Errorf("%s script passes a secret as an argument: %s", name, line)
			}
		}
	}
}

func TestScriptsAreValidShell(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	// Names that would break out of an unquoted assignment.
	p := DefaultPlan("_ocluso", 501, "/Users/o'brien/My Apps/ocluso & co")
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]string{"install": p.Script(), "migrate": p.MigrateScript(), "uninstall": p.UninstallScript()} {
		cmd := exec.Command(sh, "-n")
		cmd.Stdin = strings.NewReader(s)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s script is not valid sh: %v\n%s", name, err, out)
		}
	}
	if !strings.Contains(p.Script(), `SRC='/Users/o'\''brien/My Apps/ocluso & co'`) {
		t.Error("the path is not quoted for sh")
	}
	// And the plist stays XML whatever is in a path.
	p.Socket = "/var/db/a<b>&c/broker.sock"
	dec := xml.NewDecoder(strings.NewReader(p.Plist()))
	for {
		if _, err := dec.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("plist is not XML: %v\n%s", err, p.Plist())
		}
	}
}

func TestPlanValidate(t *testing.T) {
	bad := []InstallPlan{
		DefaultPlan("_ocluso; rm -rf /", 501, "/x"),
		DefaultPlan("", 501, "/x"),
		DefaultPlan("Root", 501, "/x"),
		DefaultPlan("_ocluso", 0, "/x"),       // sudo ocluso broker install: the owner would be root
		DefaultPlan("_ocluso", 501, "ocluso"), // not a full path
		DefaultPlan("_ocluso", 501, "/a\"b"),
		DefaultPlan("_ocluso", 501, "/a\nb"),
	}
	for _, p := range bad {
		if err := p.Validate(); err == nil {
			t.Errorf("Validate accepted user %q, uid %d, exe %q", p.DaemonUser, p.OwnerUID, p.SourceExe)
		}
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
	if p.Socket != SystemSocket || p.Policy != SystemPolicy {
		t.Errorf("socket %s, policy %s", p.Socket, p.Policy)
	}
}
