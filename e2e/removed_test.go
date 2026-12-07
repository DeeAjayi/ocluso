package e2e

import (
	"strings"
	"testing"
)

// Ocluso counts the keys it takes out of plain-text files: each once, until it
// is replaced. It is a number on this machine.
func TestCountsRemovedKeys(t *testing.T) {
	s := newSandbox(t)
	gh, stripe, mcp := randomToken("ghp_", 36), randomToken("sk_live_", 30), randomToken("lin_api_", 40)
	rc := func(v string) { s.put(".zshrc", "alias x=y\nexport GITHUB_TOKEN="+v+"\n") }
	rc(gh)
	share := func(want string) {
		t.Helper()
		out, errb, _ := s.tw("", nil, "report", "--share")
		must(t, strings.Contains(out, want) && !strings.Contains(out, "GITHUB"), "share, want %q: %s%s", want, out, errb)
	}
	share("1 API key lying around")

	s.tw(gh, nil, "add", "GITHUB_TOKEN")
	out, errb, code := s.tw("", nil, "cleanup", "--yes")
	must(t, code == 0 && strings.Contains(out, "1 key taken out of plain-text files.") && !strings.Contains(out, "so far"), "cleanup: %s%s", out, errb)
	share("Ocluso took 1 API key out of plain-text files on my computer. None found now.")

	// The same key in another place is the same key.
	rc(gh)
	out, _, _ = s.tw("", nil, "cleanup", "--yes")
	must(t, !strings.Contains(out, "taken out of"), "counted twice: %s", out)

	s.put("shop/.env", "STRIPE_KEY="+stripe+"\nPORT=1\n")
	out, errb, code = s.tw("", nil, "convert", s.home+"/shop/.env", "--yes")
	must(t, code == 0 && strings.Contains(out, "1 key taken out of plain-text files, 2 so far."), "convert: %s%s", out, errb)

	s.put(".cursor/mcp.json", `{"mcpServers": {"linear": {"command": "npx", "args": ["linear"], "env": {"LINEAR_API_KEY": "`+mcp+`"}}}}`)
	out, errb, code = s.tw("", nil, "mcp-keys", "move", "--yes")
	must(t, code == 0 && strings.Contains(out, "3 so far."), "mcp-keys: %s%s", out, errb)

	// A replaced key that lands in a file again is another one.
	next := randomToken("ghp_", 36)
	s.tw(next, nil, "rotate", "GITHUB_TOKEN")
	rc(next)
	share("Ocluso took 3 API keys out of plain-text files on my computer. 1 key to go.")
	out, _, _ = s.tw("", nil, "cleanup", "--yes", "--json")
	must(t, !strings.Contains(out, "taken out of"), "in JSON: %s", out)
	for _, c := range [][]string{{"report", "--json"}, {"report", "--summary", "--json"}, {"list", "--json"}} {
		out, _, _ = s.tw("", nil, c...)
		must(t, strings.Contains(strings.ReplaceAll(out, " ", ""), `"removed_keys":4`), "%v: %s", c, out)
	}
	for _, v := range []string{stripe, mcp, next} {
		s.assertNoLeak(v)
	}
}
