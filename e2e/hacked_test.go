package e2e

import (
	"strings"
	"testing"
)

func TestHacked(t *testing.T) {
	s := newSandbox(t)
	out, _, code := s.tw("", nil, "hacked")
	must(t, code == 0 && strings.Contains(out, "ocluso report"), "empty: %s", out)
	ai, gh := randomToken("zz", 34)+"1", randomToken("ghp_", 35)+"2"
	s.tw(ai, nil, "add", "OPENAI_API_KEY", "--provider", "openai")
	s.tw(gh, nil, "add", "GITHUB_TOKEN")
	out, errb, code := s.tw("", nil, "hacked")
	t.Log(out)
	must(t, code == 0 && strings.Index(out, " 1. GITHUB_TOKEN") > 0 && strings.Index(out, " 2. OPENAI_API_KEY") > 0 && strings.Contains(out, "github.com"), "order: %s %s", out, errb)
	s.tw(randomToken("ghp_", 35)+"3", nil, "rotate", "GITHUB_TOKEN")
	out, _, _ = s.tw("", nil, "hacked")
	must(t, strings.Contains(out, " 1. OPENAI_API_KEY") && strings.Contains(out, "replace it again):\n  GITHUB_TOKEN"), "progress: %s", out)
	_, _, code = s.tw("", []string{"CLAUDECODE=1"}, "hacked")
	must(t, code != 0, "agents may not ask")
}
