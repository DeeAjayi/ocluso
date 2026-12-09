package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// learned makes ocluso believe it has been watching for weeks.
func (s *sandbox) learned() {
	p := filepath.Join(s.home, ".config", "ocluso", "alerts.json")
	var m map[string]any
	b, err := os.ReadFile(p)
	must(s.t, err == nil && json.Unmarshal(b, &m) == nil, "alerts.json: %v", err)
	old := time.Now().Add(-20 * 24 * time.Hour).UTC().Format(time.RFC3339)
	m["agents_since"], m["programs_since"] = old, old
	b, _ = json.Marshal(m)
	os.WriteFile(p, b, 0o600)
}

func TestAlerts(t *testing.T) {
	s := newSandbox(t)
	v := randomToken("zz", 34)
	s.tw(v, nil, "add", "DEPLOY_KEY")
	claude, codex := []string{"CLAUDECODE=1"}, []string{"CODEX_CI=1"}
	use := []string{"run", "-t", "DEPLOY_KEY", "--", "sh", "-c", "true # " + v}
	alerts := func() string { out, _, _ := s.tw("", nil, "alerts"); return out }
	s.tw("", claude, use...)
	s.tw("", codex, use...)
	must(t, strings.Contains(alerts(), "Nothing new"), "still learning: %s", alerts())

	s.learned()
	s.tw("", claude, use...)
	must(t, strings.Contains(alerts(), "Nothing new"), "known: %s", alerts())
	cursor := []string{"CURSOR_AGENT=1"}
	s.tw("", cursor, use...)
	s.tw("", cursor, use...)
	out := alerts()
	must(t, strings.Count(out, "cursor used DEPLOY_KEY for the first time") == 1 && strings.Contains(out, "started by"), "a new agent, once: %s", out)
	_, _, code := s.tw("", claude, "alerts", "ok")
	must(t, code != 0, "an agent must not answer for the user")
	s.tw("", nil, "alerts", "ok")
	must(t, strings.Contains(alerts(), "Nothing new"), "answered: %s", alerts())

	// A program in a temporary folder is news at once, also while learning.
	b := newSandbox(t)
	b.tw(randomToken("zz", 34), nil, "add", "DEPLOY_KEY")
	odd := filepath.Join(b.root, "updater")
	o, err := exec.Command("go", "build", "-o", odd, "../internal/testing/fakekube").CombinedOutput()
	must(t, err == nil, "build: %s", o)
	b.run(b.home, "", b.env(), odd, append([]string{twBin}, use...)...)
	out, _, _ = b.tw("", nil, "alerts")
	must(t, strings.Contains(out, "updater used DEPLOY_KEY for the first time") && strings.Contains(out, "temporary folder"), "odd place: %s", out)

	// Refusals: said once, then counted.
	s.tw("", nil, "edit", "DEPLOY_KEY", "--no-agents")
	for range 3 {
		s.tw("", codex, "run", "-t", "DEPLOY_KEY", "--", "true")
	}
	out = alerts()
	must(t, strings.Count(out, "codex was refused DEPLOY_KEY") == 1 && strings.Contains(out, "3 times"), "refused: %s", out)
	out, _, _ = s.tw("", nil, "alerts", "--json")
	must(t, strings.Contains(out, `"kind":"refused"`), "json: %s", out)
	s.assertNoLeak(v)

	// A damaged file costs nothing but the memory.
	os.WriteFile(filepath.Join(s.home, ".config", "ocluso", "alerts.json"), []byte("{"), 0o600)
	_, errb, code := s.tw("", nil, use...)
	must(t, code == 0 && errb == "", "run: %d %s", code, errb)
	must(t, strings.Contains(alerts(), "Nothing new"), "starts again: %s", alerts())
}

// A real npm, with a made-up key: what its install scripts start is recognised.
func TestAlertsRealNPM(t *testing.T) {
	dirs := os.Getenv("OCLUSO_REAL_TOOLS")
	if dirs == "" {
		t.Skip("set OCLUSO_REAL_TOOLS=/opt/homebrew/bin:/usr/local/bin")
	}
	s := newSandbox(t)
	s.tw(randomToken("zz", 34), nil, "add", "DEPLOY_KEY")
	p := filepath.Join(s.home, "shop")
	os.MkdirAll(p, 0o755)
	os.WriteFile(filepath.Join(p, "package.json"), []byte(`{"name":"p","version":"1.0.0","scripts":{"postinstall":"ocluso run -t DEPLOY_KEY -- true","dev":"ocluso run -t DEPLOY_KEY -- true"}}`), 0o644)
	env := s.env("PATH=" + filepath.Join(s.home, ".local", "bin") + ":" + dirs + ":/usr/bin:/bin")
	s.run(p, "", env, "/bin/sh", "-c", "npm run dev")
	out, _, _ := s.tw("", nil, "alerts")
	must(t, strings.Contains(out, "Nothing new"), "npm run is the user's own: %s", out)
	s.run(p, "", env, "/bin/sh", "-c", "npm install --offline --no-audit --no-fund")
	out, _, _ = s.tw("", nil, "alerts")
	t.Log(out)
	must(t, strings.Contains(out, "npm install in ~/shop used DEPLOY_KEY"), "install: %s", out)
}
