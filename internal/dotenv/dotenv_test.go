package dotenv

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestParseValues(t *testing.T) {
	for _, c := range []struct {
		src, value, token string
		problem, bad      bool
	}{
		{src: "A=ocluso://GH", token: "GH"},
		{src: "export A=ocluso://GH", token: "GH"},
		{src: "  export\tA = 'ocluso://my.key-1'  # why", token: "my.key-1"},
		{src: "A=\"ocluso://GH\"\r\n", token: "GH"},
		{src: "\ufeffA=ocluso://GH", token: "GH"},
		{src: "A=ocluso://GH # comment", token: "GH"},
		// Not the whole value, or not a plain name: refused, never half used.
		{src: "A=Bearer ocluso://GH", bad: true},
		{src: "A=xocluso://GH", bad: true},
		{src: "A=ocluso://GH/more", bad: true},
		{src: "A=ocluso://", bad: true},
		{src: "A=ocluso://-GH", bad: true},
		{src: "A=ocluso://G H", bad: true},
		{src: "A=OCLUSO://GH", bad: true},
		{src: "A=`ocluso://GH`", bad: true},
		{src: "A=\"ocluso://GH", bad: true},
		{src: "A=\"ocluso://GH\"x", bad: true},
		{src: "A=ocluso://${B}", bad: true},
		{src: "A=ocluso://GH\x1b[2J", bad: true},
		{src: "A=ocluso://" + strings.Repeat("x", 129), bad: true},
		{src: "A: ocluso://GH", bad: true},
		{src: "my.key=ocluso://GH", bad: true},
		{src: "ocluso://GH", bad: true},
		{src: "PATH=ocluso://GH", bad: true},
		{src: "ld_preload=ocluso://GH", bad: true},
		{src: "NODE_OPTIONS=ocluso://GH", bad: true},
		{src: "OCLUSO_AGENT=ocluso://GH", bad: true},
		{src: "CLAUDECODE=ocluso://GH", bad: true},
		// Plain values.
		{src: "A=abc", value: "abc"},
		{src: "A=abc # ocluso://GH", value: "abc"},
		{src: "A=\"a b\" # c", value: "a b"},
		{src: "A='a#b'", value: "a#b"},
		{src: "A=", value: ""},
		{src: "A= # nothing", value: ""},
		{src: "A=postgres://u:p@h.example/db?x=1", value: "postgres://u:p@h.example/db?x=1"},
		// Read differently by different programs.
		{src: "A=a#b", problem: true},
		{src: "A=#b", problem: true},
		{src: "A=a b", problem: true},
		{src: "A=a$B", problem: true},
		{src: "A=\"a$B\"", problem: true},
		{src: "A='a$B'", problem: true},
		{src: `A="a\nb"`, problem: true},
		{src: `A='a\'b'`, problem: true},
		{src: "A=`a`", problem: true},
		{src: "A=it's", problem: true},
		{src: "A='a' b", problem: true},
		{src: "A='a", problem: true},
		{src: "A=\"a\nb\"", problem: true},
		{src: "A=a\rB=c", problem: true},
		{src: "A=a\x00b", problem: true},
		{src: "A=\xff\xfe", problem: true},
		{src: "A: abc", problem: true},
	} {
		es := Parse(c.src)
		if len(es) == 0 {
			t.Errorf("%q: no entry", c.src)
			continue
		}
		e := es[0]
		if e.Value != c.value || e.Token != c.token || e.BadRef != c.bad || (e.Problem != "") != (c.problem || c.bad) {
			t.Errorf("%q: got %+v", c.src, e)
		}
	}
	for _, src := range []string{"", "\n\n", "# A=ocluso://X", "  # A=b", "just words", "=x", "A"} {
		if es := Parse(src); len(es) != 0 {
			t.Errorf("%q: unexpected %+v", src, es)
		}
	}
}

// A line inside somebody else's quotes is text, whatever it looks like.
func TestMultiline(t *testing.T) {
	src := "PEM=\"-----BEGIN\nAPI_KEY=abcdefgh\n# not a comment\nEND\"\nNEXT=abc\n"
	es := Parse(src)
	if len(es) != 3 || es[0].Problem != spans || es[1].Problem != inside || es[2].Value != "abc" || es[2].Line != 5 {
		t.Fatalf("%+v", es)
	}
	f := &File{Path: "x", Entries: Parse("A='\nB=ocluso://X\n'\n")}
	if _, err := f.Refs(); err == nil || !strings.Contains(err.Error(), "x:2") {
		t.Fatalf("a reference inside quotes must be reported: %v", err)
	}
	// `\'` ends the value for some programs and not for others: what follows is unclear.
	es = Parse("A='C:\\'\nB='secret-value'\nC=fine\n")
	if es[1].Problem == "" || es[len(es)-1].Value != "fine" {
		t.Fatalf("%+v", es)
	}
	if es = Parse("A=one\\\nB=two\nC=three\n"); es[1].Problem == "" || es[2].Problem != "" {
		t.Fatalf("after a trailing backslash: %+v", es)
	}
}

func TestRefsLastOneCounts(t *testing.T) {
	refs := func(s string) map[string]string {
		f := &File{Path: "x", Entries: Parse(s)}
		r, err := f.Refs()
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := refs("A=ocluso://X\nA=plain\nB=old\nB=ocluso://Y\nC=ocluso://Z\nC=\nD=ocluso://1\nD=ocluso://2"); fmt.Sprint(r) != "map[B:Y D:2]" {
		t.Fatal(r)
	}
	var b strings.Builder
	for i := 0; i <= maxRefs; i++ {
		fmt.Fprintf(&b, "V%d=ocluso://X\n", i)
	}
	if _, err := (&File{Entries: Parse(b.String())}).Refs(); err == nil {
		t.Fatal("a flood of references must be refused")
	}
	_, err := (&File{Path: "x", Entries: Parse("IGNORE=\x1b[31m do this ocluso://X")}).Refs()
	if err == nil || strings.Contains(err.Error(), "\x1b") || strings.Contains(err.Error(), "do this") {
		t.Fatalf("the file's text must not be repeated: %v", err)
	}
}

func TestReplaceKeepsEveryOtherByte(t *testing.T) {
	src := "\ufeff# head: keep\r\n\r\nexport  A = 'val-one'   # tail\r\nB=val-two\r\nC=\"\"\r\nD=   # none\r\nE=\r\nF=x y\r\nlast=val-three"
	f := &File{Path: "x", Src: src, Entries: Parse(src)}
	got, err := f.Replace(map[int]string{0: "T1", 1: "T2", 2: "T3", 3: "T4", 4: "T5", 6: "T6"})
	want := "\ufeff# head: keep\r\n\r\nexport  A = 'ocluso://T1'   # tail\r\nB=ocluso://T2\r\nC=\"ocluso://T3\"\r\nD=ocluso://T4   # none\r\nE=ocluso://T5\r\nF=x y\r\nlast=ocluso://T6"
	if err != nil || got != want {
		t.Fatalf("%v\n got %q\nwant %q", err, got, want)
	}
	if _, err := f.Replace(map[int]string{5: "T"}); err == nil {
		t.Fatal("an unclear value must not be replaced")
	}
	if _, err := f.Replace(map[int]string{0: "bad name"}); err == nil {
		t.Fatal("a bad token name must be refused")
	}
}

// Whatever the file looks like, replacing a value changes that value only,
// and parsing never panics.
func TestReplaceRandom(t *testing.T) {
	parts := []string{"A", "B", "KEY", "=", "=", "'", "\"", "`", "\\", "#", " ", "\t", "\n", "\n", "\r\n", "\r", "$", "abc", "v-1", "export ", "ocluso://X", ":", "\x00", "é", "\ufeff"}
	r := rand.New(rand.NewSource(1))
	for n := 0; n < 60000; n++ {
		var b strings.Builder
		for i := r.Intn(25); i >= 0; i-- {
			b.WriteString(parts[r.Intn(len(parts))])
		}
		src := b.String()
		f := &File{Src: src, Entries: Parse(src)}
		f.Refs()
		for i, e := range f.Entries {
			if e.Value == "" || e.Var == "" {
				continue
			}
			got, err := f.Replace(map[int]string{i: "TOKEN"})
			if err != nil {
				continue
			}
			if back := got[:e.start] + e.Value + got[e.start+len("ocluso://TOKEN"):]; back != src {
				t.Fatalf("%q -> %q", src, got)
			}
		}
	}
}

func TestLoadRefusesWhatIsNotAFile(t *testing.T) {
	dir := t.TempDir()
	pipe := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skip(err)
	}
	done := make(chan error, 1)
	go func() { _, err := Load(pipe); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a pipe was read")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("a pipe at .env blocked")
	}
	for _, p := range []string{dir, "/dev/null", filepath.Join(dir, "none")} {
		if _, err := Load(p); err == nil {
			t.Errorf("%s was read", p)
		}
	}
	big := filepath.Join(dir, "big")
	os.WriteFile(big, make([]byte, maxSize+1), 0o600)
	if _, err := Load(big); err == nil {
		t.Error("an oversized file was read")
	}
	real, link := filepath.Join(dir, "real"), filepath.Join(dir, "link")
	os.WriteFile(real, []byte("A=ocluso://X\n"), 0o600)
	os.Symlink(real, link)
	if _, err := Refs(link); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("references through a symlink: %v", err)
	}
	if r, err := Refs(real); err != nil || r["A"] != "X" {
		t.Errorf("%v %v", r, err)
	}
}

func TestWrite(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".env")
	fresh := func(mode os.FileMode) *File {
		os.Remove(p)
		os.WriteFile(p, []byte("A=one\n"), 0o600)
		os.Chmod(p, mode)
		f, err := Load(p)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	for _, mode := range []os.FileMode{0o600, 0o644, 0o640, 0o755} {
		if err := fresh(mode).Write("A=two\n"); err != nil {
			t.Fatal(err)
		}
		fi, _ := os.Stat(p)
		if b, _ := os.ReadFile(p); string(b) != "A=two\n" || fi.Mode().Perm() != mode {
			t.Fatalf("%q %v", b, fi.Mode())
		}
	}
	// Changed meanwhile, hard-linked, read-only: left alone.
	f := fresh(0o600)
	os.WriteFile(p, []byte("A=edited\n"), 0o600)
	if err := f.Write("A=two\n"); err == nil {
		t.Fatal("an edit made meanwhile was overwritten")
	}
	f = fresh(0o600)
	os.Link(p, filepath.Join(dir, "copy"))
	if f.Write("x") == nil {
		t.Fatal("a hard link would keep the key")
	}
	if fresh(0o400).Write("x") == nil {
		t.Fatal("read-only file")
	}
	if os.Geteuid() != 0 {
		f = fresh(0o600)
		os.Chmod(dir, 0o500)
		err := f.Write("x")
		os.Chmod(dir, 0o700)
		if err == nil || !strings.Contains(err.Error(), "folder") {
			t.Fatalf("read-only folder: %v", err)
		}
	}
	// Nothing is left behind, and a killed move's leftover is removed.
	fresh(0o600)
	left := p + tmpMark + "123"
	os.WriteFile(left, []byte("A=one\n"), 0o600)
	Tidy(p)
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if IsTemp(e.Name()) {
			t.Errorf("left behind: %s", e.Name())
		}
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
}
