package clip

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

// Uses a pasteboard of its own, never the real clipboard.
func TestMacClipboardIsMarkedSecret(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	if err := setMac("made-up-é", "dev.ocluso.test"); err != nil {
		t.Skipf("no pasteboard here: %v", err) // e.g. over SSH
	}
	out, err := exec.Command("/usr/bin/osascript", "-l", "JavaScript", "-e",
		`ObjC.import('AppKit'); var p=$.NSPasteboard.pasteboardWithName('dev.ocluso.test'); var r=p.stringForType('public.utf8-plain-text').js+' '+ObjC.deepUnwrap(p.types).join(','); p.clearContents; r`).Output()
	if err != nil || !strings.HasPrefix(string(out), "made-up-é ") || !strings.Contains(string(out), "ConcealedType") || !strings.Contains(string(out), "TransientType") {
		t.Fatalf("%v %s", err, out)
	}
}
