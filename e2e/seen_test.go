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

// What a conversation says is never repeated, even if it looks like a folder.
func TestSeenPrintsNoKey(t *testing.T) {
	s := newSandbox(t)
	v, other := randomToken("phc_", 40)+"a1", randomToken("", 40)+"a1"
	s.tw(v, nil, "add", "POSTHOG")
	s.tw(other, nil, "add", "OTHER")
	write := func(p, c string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(c), 0o600)
	}
	write(filepath.Join(s.home, ".claude/projects/a/a.jsonl"), `{"message":{"input":{"project":"`+v+`","cwd":"/`+v+`"}},"cwd":"/work/api","timestamp":"2026-11-05T10:00:00Z"}`+"\n")
	write(filepath.Join(s.home, ".claude/projects/b/b.jsonl"), `{"cwd":"/x/`+v+`","project":"`+v+`"}`+"\n")
	write(filepath.Join(s.home, ".claude/projects/c/"+other+"-"+base64.RawURLEncoding.EncodeToString([]byte("x"+v+"yz"))+".jsonl"), `{"project":"`+v+`"}`+"\n")
	for _, args := range [][]string{{"seen"}, {"seen", "--json"}, {"seen", "POSTHOG", "--json"}} {
		out, errb, code := s.tw("", nil, args...)
		must(t, code == 0 && strings.Contains(out, "/work/api") == (len(args) > 1), "%v: %s%s", args, out, errb)
		for _, x := range []string{v, other, v[4:20], base64.RawURLEncoding.EncodeToString([]byte("x" + v + "yz"))[8:40]} {
			must(t, !strings.Contains(out+errb, x), "%v printed a key", args)
		}
	}
}

// "not found" must not hide places that were never looked at.
func TestSeenLooksEverywhere(t *testing.T) {
	s := newSandbox(t)
	v := randomToken("", 40) + "a1"
	s.tw(v, nil, "add", "MINE")
	put := func(dir string) {
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "x.jsonl"), []byte(`{"cwd":"/w","m":"`+v+`"}`+"\n"), 0o600)
	}
	claude := filepath.Join(s.home, ".claude", "projects")
	must(t, os.MkdirAll(filepath.Dir(claude), 0o755) == nil, "mkdir")
	synced := filepath.Join(s.root, "synced")
	put(filepath.Join(synced, "p"))
	os.Symlink(synced, filepath.Join(synced, "p", "loop"))
	os.Symlink(synced, claude)
	out, _, _ := s.tw("", nil, "seen")
	must(t, strings.Contains(out, "SEEN by Claude Code in 1 conversation"), "linked folder: %s", out)
	os.Remove(claude)
	for name, env := range map[string]string{"projects": "CLAUDE_CONFIG_DIR", "sessions": "CODEX_HOME"} {
		dir := filepath.Join(s.root, env)
		put(filepath.Join(dir, name, "p"))
		out, _, _ = s.tw("", []string{env + "=" + dir}, "seen")
		must(t, strings.Contains(out, "SEEN by"), "%s: %s", env, out)
	}
	os.Symlink("/", claude)
	out, _, _ = s.tw("", nil, "seen")
	must(t, strings.Contains(out, "Not searched: ~/.claude/projects"), "the whole disk: %s", out)
	os.Remove(claude)
	if os.Getuid() != 0 {
		shut := filepath.Join(claude, "shut")
		put(shut)
		os.Chmod(shut, 0)
		out, _, _ = s.tw("", nil, "seen")
		js, _, _ := s.tw("", nil, "seen", "--json")
		os.Chmod(shut, 0o755)
		must(t, strings.Contains(out, "Not searched: ") && strings.Contains(out, "shut could not be read") && strings.Contains(js, "shut could not be read"), "unreadable: %s%s", out, js)
	}
}
