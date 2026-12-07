package e2e

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSeen(t *testing.T) {
	s := newSandbox(t)
	vals := map[string]string{}
	for _, n := range []string{"IN_CLAUDE", "IN_CODEX", "IN_CURSOR", "NOWHERE"} {
		vals[n] = randomToken("", 40) + "a1"
		s.tw(vals[n], nil, "add", n)
	}
	s.tw("postgres", nil, "add", "WORD")
	w := func(p, c string) {
		p = filepath.Join(s.home, p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(c), 0o600)
	}
	pad := strings.Repeat("x", 4<<20) // puts the value across two reads
	w(".claude/projects/p/a.jsonl", `{"cwd":"`+s.home+`/infra","message":"hello postgres"}`+"\n"+`{"message":"`+pad+vals["IN_CLAUDE"]+`","cwd":"`+s.home+`/infra","timestamp":"2026-11-05T10:00:00Z"}`+"\n")
	w(".codex/sessions/2026/b.jsonl", `{"timestamp":"2026-10-01T10:00:00Z","payload":"`+base64.StdEncoding.EncodeToString([]byte("k="+vals["IN_CODEX"]))+`"}`+"\n")
	w(".config/Cursor/User/globalStorage/state.vscdb", "\x00\x01"+vals["IN_CURSOR"]+"\x00")
	_, errb, code := s.tw("", []string{"CLAUDECODE=1"}, "seen")
	must(t, code != 0 && strings.Contains(errb, "not available to AI agents"), "agent: %s", errb)
	out, errb, code := s.tw("", nil, "seen")
	must(t, code == 0, "seen: %s", errb)
	for _, want := range []string{"IN_CLAUDE                SEEN by Claude Code in 1 conversation, last on 5 Nov 2026 in ~/infra", "SEEN by Codex in 1 conversation, last on 1 Oct 2026",
		"IN_CURSOR                SEEN by Cursor", "NOWHERE                  not found", "Not searched: WORD"} {
		must(t, strings.Contains(out, want), "missing %q in:\n%s", want, out)
	}
	for _, o := range s.outputs {
		for _, v := range vals {
			must(t, !strings.Contains(o, v), "a value was printed")
		}
	}
	// A value masked in a command's output is recorded.
	s.tw("", nil, "run", "-t", "NOWHERE", "--", "sh", "-c", "echo $NOWHERE")
	out, _, _ = s.tw("", nil, "log", "-n", "2")
	must(t, strings.Contains(out, "value hidden from output"), "log: %s", out)
}
