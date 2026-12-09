package broker

import (
	"fmt"
	"strings"
	"text/template"
)

// InstallPlan describes running the broker as a separate macOS user — the
// Phase-2 boundary (see docs/BROKER.md). The steps need administrator rights
// (create a user, create a keychain, load a LaunchDaemon), so ocluso prints a
// script for the user to review and run with sudo; it never performs them
// itself. Creating a user and loading a system daemon are changes only the
// person should make.
type InstallPlan struct {
	Label        string // launchd label, e.g. com.ocluso.broker
	DaemonUser   string // the service account, e.g. _ocluso
	OwnerUID     int    // the human uid allowed to connect
	Exe          string // absolute path to the ocluso binary the daemon runs
	Socket       string // control socket path
	Keychain     string // dedicated keychain file for the daemon
	PasswordFile string // root/_ocluso-only file holding the keychain password
	PlistPath    string // where the LaunchDaemon plist is written
}

// DefaultPlan fills in the conventional paths for a daemon user named user,
// a human owner uid, and the ocluso binary at exe.
func DefaultPlan(user string, ownerUID int, exe string) InstallPlan {
	home := "/Users/" + user
	return InstallPlan{
		Label:        "com.ocluso.broker",
		DaemonUser:   user,
		OwnerUID:     ownerUID,
		Exe:          exe,
		Socket:       "/var/run/ocluso-broker.sock",
		Keychain:     home + "/Library/Keychains/ocluso.keychain-db",
		PasswordFile: home + "/.ocluso-keychain-pw",
		PlistPath:    "/Library/LaunchDaemons/com.ocluso.broker.plist",
	}
}

var plistTmpl = template.Must(template.New("plist").Parse(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>{{.Label}}</string>
  <key>UserName</key><string>{{.DaemonUser}}</string>
  <key>ProgramArguments</key>
  <array>
    <string>{{.Exe}}</string>
    <string>broker</string>
    <string>serve</string>
    <string>--socket</string><string>{{.Socket}}</string>
    <string>--owner</string><string>{{.OwnerUID}}</string>
    <string>--keychain</string><string>{{.Keychain}}</string>
    <string>--keychain-password-file</string><string>{{.PasswordFile}}</string>
  </array>
  <key>KeepAlive</key><true/>
  <key>RunAtLoad</key><true/>
</dict>
</plist>
`))

// Plist is the LaunchDaemon that runs the broker as the daemon user.
func (p InstallPlan) Plist() string {
	var b strings.Builder
	_ = plistTmpl.Execute(&b, p)
	return b.String()
}

// Script is a reviewable shell script that performs the privileged setup. It
// is idempotent where it can be. The user runs it with sudo; ocluso does not.
func (p InstallPlan) Script() string {
	return fmt.Sprintf(`#!/bin/sh
# ocluso broker — Phase 2 install (run with sudo; review first).
# Creates a service account, a dedicated keychain it alone can read, and a
# LaunchDaemon. Move your tokens into it afterwards with: ocluso broker migrate
set -eu

USER=%[1]s
KEYCHAIN=%[2]s
PWFILE=%[3]s
PLIST=%[4]s
SOCKET=%[5]s

# 1. Service account (no login, no shell), if absent.
if ! dscl . -read /Users/$USER >/dev/null 2>&1; then
  sysadminctl -addUser "$USER" -fullName "ocluso broker" -home "/Users/$USER" -shell /usr/bin/false
  dscl . -create /Users/$USER IsHidden 1
fi
install -d -o "$USER" -g staff -m 700 "/Users/$USER/Library/Keychains"

# 2. Random keychain password in a file only the daemon user can read.
if [ ! -f "$PWFILE" ]; then
  umask 077
  openssl rand -hex 32 > "$PWFILE"
  chown "$USER" "$PWFILE"
  chmod 600 "$PWFILE"
fi
PW=$(cat "$PWFILE")

# 3. Dedicated keychain, created and unlocked as the daemon user.
if [ ! -f "$KEYCHAIN" ]; then
  sudo -u "$USER" /usr/bin/security create-keychain -p "$PW" "$KEYCHAIN"
fi
sudo -u "$USER" /usr/bin/security set-keychain-settings "$KEYCHAIN"   # no auto-lock timeout
sudo -u "$USER" /usr/bin/security unlock-keychain -p "$PW" "$KEYCHAIN"

# 4. LaunchDaemon owned by root.
cat > "$PLIST" <<'PLIST'
%[6]s
PLIST
chown root:wheel "$PLIST"
chmod 644 "$PLIST"
launchctl bootstrap system "$PLIST" 2>/dev/null || launchctl load "$PLIST"

echo "broker installed: socket $SOCKET, owner uid %[7]d"
echo "next: ocluso broker migrate   # copy your tokens into the daemon keychain"
`, p.DaemonUser, p.Keychain, p.PasswordFile, p.PlistPath, p.Socket, p.Plist(), p.OwnerUID)
}

// MigrateScript copies the user's tokens from their login keychain into the
// daemon's dedicated keychain. Values are read by the user (their login
// keychain) and written as the daemon user over stdin (never on argv). The
// user runs it; ocluso does not touch the daemon keychain itself.
func (p InstallPlan) MigrateScript() string {
	return fmt.Sprintf(`#!/bin/sh
# ocluso broker — move tokens into the daemon keychain (run as yourself; it
# calls sudo for the daemon-user write). Review first.
set -eu
KEYCHAIN=%[1]s
PWFILE=%[2]s
USER=%[3]s
PW=$(sudo cat "$PWFILE")
sudo -u "$USER" /usr/bin/security unlock-keychain -p "$PW" "$KEYCHAIN"
for NAME in $(ocluso list --quiet); do
  VALUE=$(/usr/bin/security find-generic-password -s ocluso -a "$NAME" -w 2>/dev/null) || continue
  HEX=$(printf %%s "$VALUE" | xxd -p | tr -d '\n'); unset VALUE
  printf 'add-generic-password -U -s ocluso -a %%s -l "ocluso: %%s" -X %%s %%s\n' "$NAME" "$NAME" "$HEX" "$KEYCHAIN" \
    | sudo -u "$USER" /usr/bin/security -i
  echo "moved $NAME"
done
echo "done. Verify: ocluso broker http SOME_TOKEN api.example.com"
`, p.Keychain, p.PasswordFile, p.DaemonUser)
}

// UninstallScript reverses Script. The user runs it with sudo.
func (p InstallPlan) UninstallScript() string {
	return fmt.Sprintf(`#!/bin/sh
# ocluso broker — Phase 2 uninstall (run with sudo).
set -u
launchctl bootout system %[1]s 2>/dev/null || launchctl unload %[1]s 2>/dev/null || true
rm -f %[1]s
sudo -u %[2]s /usr/bin/security delete-keychain %[3]s 2>/dev/null || true
rm -f %[4]s %[5]s
echo "broker daemon removed. The account %[2]s and its home are left in place;"
echo "remove them yourself with: sudo sysadminctl -deleteUser %[2]s"
`, p.PlistPath, p.DaemonUser, p.Keychain, p.PasswordFile, p.Socket)
}
