package keyring

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

func TestMemory(t *testing.T) {
	m := NewMemory()
	if _, err := m.Get("x"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	m.Set("x", "v")
	if v, _ := m.Get("x"); v != "v" {
		t.Fatal(v)
	}
}

func TestValidateName(t *testing.T) {
	for _, bad := range []string{"", "-w", "a b", "a;b", `a"b`, strings.Repeat("a", 200)} {
		if ValidateName(bad) == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, good := range []string{"GITHUB_TOKEN", "openai.prod", "gl-ci_2"} {
		if err := ValidateName(good); err != nil {
			t.Errorf("rejected %q", good)
		}
	}
}

// TestRealKeychain round-trips a random value through the real OS keychain
// under a throwaway service name. Opt-in: TOKENWARD_KEYCHAIN_IT=1 (make test-keychain).
func TestRealKeychain(t *testing.T) {
	if os.Getenv("TOKENWARD_KEYCHAIN_IT") == "" {
		t.Skip("set TOKENWARD_KEYCHAIN_IT=1 to test the real keychain")
	}
	b := make([]byte, 16)
	rand.Read(b)
	service := "tokenward-it-" + hex.EncodeToString(b[:4])
	value := `tw_it_` + hex.EncodeToString(b) + ` "quote' $x`
	var kr Backend
	if runtime.GOOS == "darwin" {
		kr = newMacOS(service)
	} else {
		kr = newSecretService(service)
	}
	defer kr.Delete("IT_TOKEN")
	if err := kr.Set("IT_TOKEN", value); err != nil {
		t.Fatal(err)
	}
	got, err := kr.Get("IT_TOKEN")
	if err != nil || got != value {
		t.Fatalf("round trip failed (err=%v, match=%v)", err, got == value)
	}
	if err := kr.Set("IT_TOKEN", value+"2"); err != nil { // update in place
		t.Fatal(err)
	}
	if got, _ := kr.Get("IT_TOKEN"); got != value+"2" {
		t.Fatal("update failed")
	}
	if runtime.GOOS == "darwin" {
		// The value must never be on the command line of the helper process:
		// we pass it via stdin; check our argv construction never includes it.
		out, _ := exec.Command("ps", "-axww", "-o", "command").Output()
		if strings.Contains(string(out), value) {
			t.Fatal("value visible in process list")
		}
	}
	if err := kr.Delete("IT_TOKEN"); err != nil {
		t.Fatal(err)
	}
	if _, err := kr.Get("IT_TOKEN"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}

// buildFakeOp compiles the 1Password CLI stand-in.
func buildFakeOp(t *testing.T) (bin, dir string) {
	t.Helper()
	tmp := t.TempDir()
	bin = tmp + "/op"
	if out, err := exec.Command("go", "build", "-o", bin, "../testing/fakeop").CombinedOutput(); err != nil {
		t.Fatalf("build fakeop: %v\n%s", err, out)
	}
	dir = tmp + "/opstate"
	t.Setenv("FAKE_OP_DIR", dir)
	t.Setenv("TOKENWARD_OP", bin)
	return bin, dir
}

func TestOnePasswordRoundTrip(t *testing.T) {
	_, dir := buildFakeOp(t)
	kr := NewOnePassword("Engineering")
	if _, err := kr.Get("GH"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing item: %v", err)
	}
	v1 := `ghp_first "quoted" value $HOME`
	if err := kr.Set("GH", v1); err != nil {
		t.Fatal(err)
	}
	if got, _ := kr.Get("GH"); got != v1 {
		t.Fatal("round trip failed")
	}
	v2 := "ghp_second_value_after_rotation"
	if err := kr.Set("GH", v2); err != nil { // update via `op item edit` + stdin
		t.Fatal(err)
	}
	if got, _ := kr.Get("GH"); got != v2 {
		t.Fatal("update failed")
	}
	argv, _ := os.ReadFile(dir + "/argv.log")
	if strings.Contains(string(argv), "ghp_first") || strings.Contains(string(argv), "ghp_second") {
		t.Fatal("a value appeared in op's argv")
	}
	if !strings.Contains(string(argv), "item create - --vault Engineering") || !strings.Contains(string(argv), "item edit") {
		t.Fatalf("unexpected op usage:\n%s", argv)
	}
	if err := kr.Delete("GH"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir + "/archive"); err != nil {
		t.Fatal("delete should archive, not destroy")
	}
	if _, err := kr.Get("GH"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
	if !strings.Contains(kr.Description(), "Engineering") {
		t.Fatal(kr.Description())
	}
}

func TestRouterSendsTokensToTheirStore(t *testing.T) {
	mem, mem2 := NewMemory(), NewMemory()
	r := NewRouter("b", "a", map[string]string{"OLD": "", "NEW": "b"}, func(n string) (Backend, error) {
		if n == "a" {
			return mem, nil
		}
		return mem2, nil
	})
	r.Set("OLD", "1")
	r.Set("NEW", "2")
	r.Set("BRAND_NEW", "3") // unknown tokens go to NewName
	if _, err := mem.Get("OLD"); err != nil {
		t.Fatal("legacy token should be in the platform store")
	}
	if _, err := mem2.Get("NEW"); err != nil {
		t.Fatal("NEW should be in b")
	}
	if _, err := mem2.Get("BRAND_NEW"); err != nil {
		t.Fatal("new tokens go to NewName")
	}
}
