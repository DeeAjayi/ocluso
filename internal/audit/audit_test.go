package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DeeAjayi/ocluso/internal/redact"
)

func TestLogReadFilterAndMask(t *testing.T) {
	t.Setenv("OCLUSO_NO_SYSLOG", "1")
	dir := t.TempDir()
	SetPath(filepath.Join(dir, "audit.log"))
	secret := "ghp_abcdefghijklmnopqrstuvwxyz0123456789"
	Log(Entry{Event: "access", Actor: "claude-code", Via: "shim", Tokens: []string{"GITHUB_TOKEN"},
		Command: "curl -H 'Authorization: Bearer " + secret + "' https://api.github.com"}, redact.Secret{Name: "GITHUB_TOKEN", Value: secret})
	Log(Entry{Event: "denied", Actor: "claude-code", Via: "hook", Command: "echo $GITHUB_TOKEN", Result: "guard: print-token"})
	Log(Entry{Event: "access", Actor: "human", Via: "run", Tokens: []string{"OPENAI_API_KEY"}, Command: "python eval.py --api-key=sk-proj-0123456789abcdef"})

	b, _ := os.ReadFile(Path())
	if strings.Contains(string(b), secret) || strings.Contains(string(b), "sk-proj-0123456789abcdef") {
		t.Fatal("value written to the audit log")
	}
	if fi, _ := os.Stat(Path()); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	all, _ := Read(Filter{})
	if len(all) != 3 || all[0].PID == 0 || all[0].Parent == "" || all[0].Cwd == "" {
		t.Fatalf("entries: %+v", all)
	}
	if got, _ := Read(Filter{Token: "GITHUB_TOKEN"}); len(got) != 1 {
		t.Fatalf("token filter: %d", len(got))
	}
	if got, _ := Read(Filter{AgentOnly: true}); len(got) != 2 {
		t.Fatalf("agent filter: %d", len(got))
	}
	if got, _ := Read(Filter{Event: "denied"}); len(got) != 1 || got[0].Command != "echo $GITHUB_TOKEN" {
		t.Fatalf("event filter / env refs must be kept: %+v", got)
	}
	if got, _ := Read(Filter{Since: time.Now().Add(time.Hour)}); len(got) != 0 {
		t.Fatal("since filter")
	}
	if got, _ := Read(Filter{Limit: 1}); len(got) != 1 || got[0].Actor != "human" {
		t.Fatal("limit keeps newest")
	}
}

func TestRotation(t *testing.T) {
	t.Setenv("OCLUSO_NO_SYSLOG", "1")
	dir := t.TempDir()
	SetPath(filepath.Join(dir, "audit.log"))
	big := make([]byte, MaxSize+1)
	for i := range big {
		big[i] = '\n'
	}
	os.WriteFile(Path(), big, 0o600)
	Log(Entry{Event: "access", Actor: "human"})
	if _, err := os.Stat(Path() + ".1"); err != nil {
		t.Fatal("not rotated")
	}
	if got, _ := Read(Filter{}); len(got) != 1 {
		t.Fatalf("got %d", len(got))
	}
}

func TestSystemLogNeverDelays(t *testing.T) {
	start := time.Now()
	atMost(50*time.Millisecond, func() { time.Sleep(5 * time.Second) })
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("waited %s", d)
	}
}
