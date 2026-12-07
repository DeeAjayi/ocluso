package shims

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestShimSurvivesWithoutOcluso(t *testing.T) {
	dir := t.TempDir()
	shim, bin := filepath.Join(dir, "shims"), filepath.Join(dir, "my bin")
	os.MkdirAll(bin, 0o755)
	if _, _, err := Sync(shim, filepath.Join(dir, "gone", "ocluso"), []string{"tool"}); err != nil {
		t.Fatal(err)
	}
	run := func(path string) (string, error) {
		c := exec.Command(filepath.Join(shim, "tool"), "a b", "*", "c")
		c.Env = []string{"PATH=" + path}
		b, err := c.CombinedOutput()
		return string(b), err
	}
	if out, err := run(shim + ":/usr/bin:/bin"); err == nil || !strings.Contains(out, "not found") {
		t.Errorf("no real command: %v %s", err, out)
	}
	os.WriteFile(filepath.Join(bin, "tool"), []byte("#!/bin/sh\nprintf '[%s]' \"$@\"\n"), 0o755)
	if out, err := run(shim + ":" + bin + ":/usr/bin:/bin"); err != nil || out != "[a b][*][c]" {
		t.Errorf("real command: %v %s", err, out)
	}
}
