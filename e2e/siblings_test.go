package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Only terraform is linked: terragrunt starts it through our wrapper, so it
// gets the key, while terragrunt itself doesn't. Ocluso says so when linking.
func TestUnlinkedSibling(t *testing.T) {
	s := newSandbox(t)
	os.WriteFile(filepath.Join(s.fakebin, "terraform"), []byte("#!/bin/sh\necho \"terraform=${GITHUB_TOKEN:+set}\"\n"), 0o755)
	os.WriteFile(filepath.Join(s.fakebin, "terragrunt"), []byte("#!/bin/sh\necho \"terragrunt=${GITHUB_TOKEN:+set}\"\nterraform plan\n"), 0o755)
	out, errb, code := s.tw(randomToken("ghp_", 35)+"1", nil, "add", "GITHUB_TOKEN", "--for", "terraform")
	must(t, code == 0 && strings.Contains(out, "terragrunt") && strings.Contains(out, "--for terraform,"), "hint: %s %s", out, errb)
	s.tw("", nil, "setup", "--yes", "--only", "shell")
	out, _ = s.shell(s.home, "terragrunt plan")
	must(t, strings.Contains(out, "terragrunt=\n") && strings.Contains(out, "terraform=set"), "before: %s", out)
	s.tw("", nil, "edit", "GITHUB_TOKEN", "--for", "terraform,terragrunt")
	out, _ = s.shell(s.home, "terragrunt plan")
	must(t, strings.Contains(out, "terragrunt=set") && strings.Contains(out, "terraform=set"), "after: %s", out)
}
