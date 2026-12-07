// Package config resolves ocluso's on-disk locations.
//
// Nothing stored under these paths ever contains a token value: values live
// only in the OS keychain (see package keyring).
package config

import (
	"os"
	"path/filepath"
)

// Home returns the user's home directory (honours $HOME so tests can sandbox).
func Home() string {
	if h := os.Getenv("HOME"); h != "" {
		return h
	}
	h, _ := os.UserHomeDir()
	return h
}

// Dir is ocluso's config directory: $OCLUSO_HOME, else
// $XDG_CONFIG_HOME/ocluso, else ~/.config/ocluso.
func Dir() string {
	if d := os.Getenv("OCLUSO_HOME"); d != "" {
		return d
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "ocluso")
	}
	return filepath.Join(Home(), ".config", "ocluso")
}

// LegacyDir is where the config lived before the rename to ocluso.
func LegacyDir() string {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "tokenward")
	}
	return filepath.Join(Home(), ".config", "tokenward")
}

// TokensFile holds token metadata (names, dates, policy). Never values.
func TokensFile() string { return filepath.Join(Dir(), "tokens.json") }

// ShimDir holds the generated command shims (tofu, gh, ...).
func ShimDir() string { return filepath.Join(Dir(), "shims") }

// ShellInit is the generated shell integration script sourced from rc files.
func ShellInit() string { return filepath.Join(Dir(), "shell", "init.sh") }

// SetupManifest records what `ocluso setup` changed so it can be undone.
func SetupManifest() string { return filepath.Join(Dir(), "setup-manifest.json") }

// BackupDir holds pre-change copies of files touched by setup.
func BackupDir() string { return filepath.Join(Dir(), "backups") }

// TrustedProjects records which repositories' .ocluso.toml files the user
// has approved on this machine. Kept here, never in the repository.
func TrustedProjects() string { return filepath.Join(Dir(), "trusted-projects.json") }

// ScrubFile lists variable NAMES removed from shell files by `ocluso
// cleanup`, one per line. Open terminals unset them at their next prompt.
func ScrubFile() string { return filepath.Join(Dir(), "shell", "scrub") }

// ClipboardMarker records (without the value) until when a token is on the clipboard.
func ClipboardMarker() string { return filepath.Join(Dir(), "clipboard.json") }

// EnsureDir creates the config dir with private permissions.
func EnsureDir() error { return os.MkdirAll(Dir(), 0o700) }

// KeychainService is the keychain service name items are stored under.
func KeychainService() string {
	if s := os.Getenv("OCLUSO_SERVICE"); s != "" {
		return s
	}
	return "ocluso"
}
