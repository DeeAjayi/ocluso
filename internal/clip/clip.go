// Package clip copies a value to the clipboard and clears it later.
// The value is passed to the clipboard tool via stdin, never argv.
package clip

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"time"
)

func copyCmd() (*exec.Cmd, error) {
	if runtime.GOOS == "darwin" {
		return exec.Command("/usr/bin/pbcopy"), nil
	}
	for _, c := range [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}} {
		if p, err := exec.LookPath(c[0]); err == nil {
			return exec.Command(p, c[1:]...), nil
		}
	}
	return nil, errors.New("no clipboard tool found (install wl-clipboard, xclip or xsel)")
}

func pasteCmd() (*exec.Cmd, error) {
	if runtime.GOOS == "darwin" {
		return exec.Command("/usr/bin/pbpaste"), nil
	}
	for _, c := range [][]string{{"wl-paste", "-n"}, {"xclip", "-selection", "clipboard", "-o"}, {"xsel", "--clipboard", "--output"}} {
		if p, err := exec.LookPath(c[0]); err == nil {
			return exec.Command(p, c[1:]...), nil
		}
	}
	return nil, errors.New("no clipboard tool found")
}

// pbcopy would also send the key to the user's other Apple devices and into
// clipboard history. This keeps it on this Mac and marks it as a secret.
const macScript = `function run(argv) {
  ObjC.import('AppKit');
  var data = $.NSFileHandle.fileHandleWithStandardInput.readDataToEndOfFile;
  var text = $.NSString.alloc.initWithDataEncoding(data, $.NSUTF8StringEncoding);
  var pb = argv.length ? $.NSPasteboard.pasteboardWithName(argv[0]) : $.NSPasteboard.generalPasteboard;
  var item = $.NSPasteboardItem.alloc.init;
  item.setStringForType(text, 'public.utf8-plain-text');
  item.setStringForType('', 'org.nspasteboard.ConcealedType');
  item.setStringForType('', 'org.nspasteboard.TransientType');
  pb.prepareForNewContentsWithOptions(1);
  if (!pb.writeObjects($([item]))) throw new Error('not written');
}
`

// setMac writes to the named pasteboard, or the real clipboard if none is given.
func setMac(value string, board ...string) error {
	c := exec.Command("/usr/bin/osascript", append([]string{"-l", "JavaScript", "-e", macScript}, board...)...)
	c.Stdin = bytes.NewReader([]byte(value))
	return c.Run()
}

// Set puts value on the clipboard.
func Set(value string) error {
	if runtime.GOOS == "darwin" && value != "" && setMac(value) == nil {
		return nil
	}
	c, err := copyCmd()
	if err != nil {
		return err
	}
	c.Stdin = bytes.NewReader([]byte(value))
	return c.Run()
}

// Digest returns sha256(value); used only to recognise our own clipboard content.
func Digest(value string) [32]byte { return sha256.Sum256([]byte(value)) }

// ClearIfUnchanged empties the clipboard if it still holds the value with digest d.
func ClearIfUnchanged(d [32]byte) (bool, error) {
	p, err := pasteCmd()
	if err != nil {
		return false, err
	}
	out, err := p.Output()
	if err != nil {
		return false, err
	}
	if sha256.Sum256(out) != d && sha256.Sum256(bytes.TrimSuffix(out, []byte("\n"))) != d {
		return false, nil
	}
	return true, Set("")
}

// Marker records (without the value) that a token is on the clipboard until a time.
type Marker struct {
	Name  string    `json:"name"`
	Until time.Time `json:"until"`
}

// WriteMarker stores the marker file.
func WriteMarker(path, name string, until time.Time) error {
	b, _ := json.Marshal(Marker{Name: name, Until: until})
	return os.WriteFile(path, b, 0o600)
}

// Hot reports whether the marker says a token is on the clipboard now.
func Hot(path string, now time.Time) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var m Marker
	if json.Unmarshal(b, &m) != nil {
		return false
	}
	return now.Before(m.Until)
}
