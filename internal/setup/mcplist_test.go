package setup

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestParseTOML(t *testing.T) {
	src := "\xef\xbb\xbf# top\r\nmodel = \"o\" # note\r\nn = 1_000\nd = 1979-05-27 07:32:00Z\nf = -1.5e3\n" + `
[mcp_servers."my srv"]
command = 'npx'
args = [ "-y", # why
  "a\tb", """x\
     y""", '''raw\n''', ]
env = { A = "1", "B.C" = "two", D.E = true }
[mcp_servers."my srv".http_headers]
X-Key = "v"
[[list]]
a = 1
[list.sub]
b = 2
[[list]]
[list.sub]
b = 3
[a.b]
[a]
c = """"quoted""""
`
	o, comments, err := parseTOML(src)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(strings.Fields(string(MarshalJSON(o, ""))), "")
	want := `{"model":"o","n":"1_000","d":"1979-05-2707:32:00Z","f":"-1.5e3","mcp_servers":{"mysrv":{"command":"npx","args":["-y","a\tb","xy","raw\\n"],` +
		`"env":{"A":"1","B.C":"two","D":{"E":true}},"http_headers":{"X-Key":"v"}}},"list":[{"a":"1","sub":{"b":"2"}},{"sub":{"b":"3"}}],"a":{"b":{},"c":"\"quoted\""}}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if comments != "# top\n# note\n# why\n" {
		t.Errorf("comments %q", comments)
	}
	for _, bad := range []string{"a", "a =", "a = b", "a = 1\na = 2", "[a]\n[a]", "a = {b = 1}\n[a.c]", "a = {b = 1}\na.c = 2", "a = \"x", "a = 1 b = 2", "a = [1", "a = {b = 1",
		"[a", "[[a]", "a = \"\\q\"", "a = \"\\u12\"", "a = \"\\ud800\"", "a = '\n'", "a = 1\n[[a]]", "a = []\n[[a]]", "[[a]]\n[a]", "a = \"\\", "=1", "a = \x00", "a = \xff", "'''a''' = 1", "a.", "a = " + strings.Repeat("[", 1<<20)} {
		if _, _, err := parseTOML(bad); err == nil {
			t.Errorf("must fail: %.40q", bad)
		}
	}
}

func FuzzListMCP(f *testing.F) {
	f.Add(`{"mcpServers":{"a":{"command":"x","args":["-e","A_KEY",1],"env":{"K":"${env:X:-y}"}}}} // c`, "[mcp_servers.a]\ncommand = \"\"\"x\\\n\"\"\"")
	f.Fuzz(func(t *testing.T, j, tl string) {
		defer time.AfterFunc(5*time.Second, func() { panic("hangs") }).Stop()
		listMCP(MCPConfig{Path: "a.json"}, j)
		listMCP(MCPConfig{Path: "a.toml"}, tl)
	})
}

// one lists a file holding a single server called s.
func one(t *testing.T, file, src string) MCPEntry {
	t.Helper()
	es, err := listMCP(MCPConfig{Path: file}, src)
	if err != nil || len(es) != 1 {
		t.Fatalf("%v, %d servers: %s", err, len(es), src)
	}
	return es[0]
}

func TestListMCPJudges(t *testing.T) {
	gh := "ghp" + "_abcdefghij1234567890"
	for src, want := range map[string]string{ // what the verdict must mention; "" = nothing found
		// No key.
		`{"command":"npx","args":["-y","@modelcontextprotocol/server-filesystem@2.4.1","/Users/me/Work2024abcdefgh1234/x"]}`:                          "",
		`{"command":"npx","args":["-y","chrome-devtools-mcp@latest","--port","9222"],"env":{"LOG_LEVEL":"debug","MAX_TOKENS":"160000"}}`:              "",
		`{"type":"http","url":"https://mcp.linear.app/mcp"}`:                                                                                          "",
		`{"command":"x","env":{"DATABASE_URL":"postgresql://postgres:postgres@localhost/db","USE_AUTH":"false","PROJECT_ID":"a1b2c3d4e5f6a7b8c9d0"}}`: "",
		`{"command":"x","alwaysAllow":["create_access_token"],"tools":{"get_secret":{"approval_mode":"approve"}},"timeout":60}`:                       "",
		`{"command":"${workspaceFolder}/run","args":["--dir","${userHome}/x"],"cwd":"~/x"}`:                                                           "",
		`{"command":"docker","args":["run","-u","1000:1000","-p","8080:80","postgres:16-alpine","--shm-size=1g"]}`:                                    "",
		`{"command":"x","env":{"HEADERS":"{\"Authorization\":\"Bearer {{ocluso:T}}\",\"Notion-Version\":\"2022-06-28\"}","maxTokens":"8k"}}`:          "",
		`{"url":"https://x.dev/mcp?mode=fast&read_only=true"}`:                                                                                        "",
		// Keys, also where mcp-keys doesn't look.
		`{"command":"x","env":{"T":"` + gh + `"}}`:                                                          "key T",
		`{"url":"https://x.dev/mcp","headers":{"Authorization":"Bearer abcdef1234567890"}}`:                 "key Authorization",
		`{"serverUrl":"https://x.dev/mcp?api_key=abcdef123456"}`:                                            "key api_key",
		`{"httpUrl":"https://x.dev","oauth":{"clientId":"id","clientSecret":"abcdef123456"}}`:               "key clientSecret",
		`{"command":"npx srv --api-key=abcdef123456"}`:                                                      "key api-key",
		`{"command":"docker","args":["run","-e","A_TOKEN=abcdef123456","img"]}`:                             "key A_TOKEN",
		`{"command":"/usr/bin/ocluso","args":["run","-t","X","--","srv"],"env":{"B_TOKEN":"abcdef123456"}}`: "key B_TOKEN",
		// Unclear: never "no key".
		`{"command":"/usr/bin/ocluso","args":["run","-t","X","--","srv","-u","admin:Sup3rS3cr3t"]}`:               "name and password",
		`{"command":"x","args":["-u","me@x.dev:123456"]}`:                                                         "name and password",
		`{"command":"x","args":["--user","admin:$e/cret"]}`:                                                       "name and password",
		`{"command":"x","env":{"MY_SECRET":"{\"a\":\"b\"}"}}`:                                                     "MY_SECRET may be",
		`{"command":"x","args":["-uadmin:hunter"]}`:                                                               "name and password",
		`{"command":"x","args":["--user=admin:hunter"]}`:                                                          "name and password",
		`{"command":"x","env":{"API_TOKENS":"alpha-one-two,beta-three"}}`:                                         "API_TOKENS may be",
		`{"command":"x","env":{"ACCESS_KEYS":"alpha,beta"}}`:                                                      "ACCESS_KEYS may be",
		`{"command":"x","env":{"HEADERS":"{\"Authorization\":\"Bearer SupersecretPassphrase\"}"}}`:                "Authorization may be",
		`{"command":"x","env":{"HEADER_TEXT":"X-A: b, Bearer SupersecretPassphrase"}}`:                            "may be a key",
		`{"url":"https://x.dev/mcp?key=abc123def456"}`:                                                            "its address contains",
		`{"command":"npx","args":["mcp-remote","https://x.dev/mcp?a=1&sig=abc"]}`:                                 "its address contains",
		`{"command":"x","env":{"API_KEY":"${env:API_KEY}"}}`:                                                      "takes API_KEY from the app's environment",
		`{"url":"https://x.dev","headers":{"Authorization":"Bearer ${TOK}"}}`:                                     "takes TOK from the app's environment",
		`{"url":"https://x.dev","headers":{"X-Api-Key":"${K:-abc}"}}`:                                             "X-Api-Key may be a key",
		`{"command":"x","env":{"API_KEY":"$API_KEY"}}`:                                                            "takes API_KEY",
		`{"command":"docker","args":["run","-e","GITHUB_TOKEN","img"]}`:                                           "takes GITHUB_TOKEN",
		`{"command":"docker","args":["run","--env-file",".env","img"]}`:                                           "file of variables",
		`{"command":"docker","args":["run","--env-file=/x/.env","img"]}`:                                          "file of variables",
		`{"command":"x","envFile":"${workspaceFolder}/.env"}`:                                                     "file of variables",
		`{"command":"x","env":{"DB_PASSWORD":"hunter"}}`:                                                          "DB_PASSWORD may be a key or password",
		`{"command":"x","env":{"DB_PASSWORD":"Pa$$word99"}}`:                                                      "DB_PASSWORD may be",
		`{"command":"x","env":{"API_KEY":"YOUR_API_KEY"}}`:                                                        "looks like an example",
		`{"command":"x","env":{"PIN_SECRET":12345678}}`:                                                           "key PIN_SECRET|PIN_SECRET may be",
		`{"command":"x","env":{"GOOGLE_APPLICATION_CREDENTIALS":"/x/creds.json"}}`:                                "points to a file",
		`{"url":"https://hooks.example.com/api/mcp/s/Zm9vYmFyYmF6cXV4MTIzNDU2/mcp"}`:                              "may be a key",
		`{"url":"https://x.dev/123e4567-e89b-12d3-a456-426614174000/sse"}`:                                        "may be a key",
		`{"command":"x","env":{"SLACK_WEBHOOK_URL":"https://hooks.slack.com/services/T00/B00/abcdEFGH1234ijkl"}}`: "may be a key",
		`{"command":"x","env":{"DB":"mysql://me:s3cret@localhost/a"}}`:                                            "contains a password",
		`{"url":"https://x.dev","headersHelper":"get-token"}`:                                                     "command of its own",
		`{"command":"x","command":"y"}`:                                                                           "same setting twice",
		`{"command":["npx","x"]}`:                                                                                 "not written in a way",
		`{"command":"x","args":"--a b"}`:                                                                          "not written in a way",
		`{"command":"x","args":[["a"]]}`:                                                                          "not written in a way",
		`{"command":"x","env":["A=b"]}`:                                                                           "not written in a way",
		`{}`:                                                                                                      "neither a command nor an address",
		`"x"`:                                                                                                     "not written in a way",
		`{"command":"/usr/bin/ocluso","args":["run","-t","X","--","srv"],"env":{"OCLUSO_HOME":"/x"}}`:             "where ocluso looks",
	} {
		e := one(t, "a.json", `{"mcpServers":{"s":`+src+`}}`)
		got := strings.Join(e.Doubts, "; ")
		for _, k := range e.Keys {
			got = "key " + k.Name + "; " + got
		}
		ok := got == ""
		for _, w := range strings.Split(want, "|") {
			ok = ok || w != "" && strings.Contains(got, w)
		}
		if !ok {
			t.Errorf("%s\n  got  %q\n  want %q", src, got, want)
		}
		if strings.Contains(got, "abcdef123456") || strings.Contains(got, gh) {
			t.Errorf("a value was repeated: %s", got)
		}
	}
}

func TestListMCPFiles(t *testing.T) {
	// VS Code: comments, inputs.
	src := `{ // mine
  "inputs": [{"id": "k", "type": "promptString", "password": true}, {"id": "open", "type": "promptString", "default": "abcdef123456"}],
  "servers": {"s": {"command": "x", "env": {"A_KEY": "${input:k}"},},}, /* x */ }`
	if e := one(t, "mcp.json", src); len(e.Keys)+len(e.Doubts) != 0 || !strings.Contains(e.Note, "keeps it") {
		t.Errorf("%+v", e)
	}
	if e := one(t, "mcp.json", strings.Replace(src, "input:k", "input:open", 1)); len(e.Keys) != 1 || e.Move || e.Why == "" {
		t.Errorf("%+v", e)
	}
	if es, _ := listMCP(MCPConfig{Path: "a.json"}, "{\n// \"OLD_API_KEY\": \"abcdef123456\"\n}"); len(es) != 1 || len(es[0].Doubts) == 0 {
		t.Errorf("a commented-out key: %+v", es)
	}
	// A setting given twice: look at both, promise nothing.
	es, err := listMCP(MCPConfig{Path: "a.json"}, `{"mcpServers":{"a":{"command":"x"}},"mcpServers":{"b":{"command":"x","env":{"A_KEY":"abcdef123456"}}}}`)
	if err != nil || len(es) != 2 || len(es[0].Doubts) == 0 || len(es[1].Keys) != 1 || es[1].Move {
		t.Errorf("%v %+v", err, es)
	}
	// Codex.
	for src, want := range map[string]string{
		"command = \"npx\"\nenv = { FIGMA_TOKEN = \"abcdef123456\" }":            "key",
		"url = \"https://x.dev\"\nhttp_headers = { X-Api-Key = \"abcdef1234\" }": "key",
		"url = \"https://x.dev\"\noauth = { client_secret = \"abcdef1234\" }":    "key",
		"url = \"https://x.dev\"\nbearer_token_env_var = \"MINE\"":               "takes MINE",
		"url = \"https://x.dev\"\nenv_http_headers = { X-Key = \"MINE\" }":       "takes MINE",
		"command = \"x\"\nenv_vars = [\"A_TOKEN\", \"LANG\"]":                    "takes A_TOKEN",
		"url = \"https://x.dev\"\nhttp_headers_helper = \"x\"":                   "command of its own",
		"command = \"x\"\nstartup_timeout_sec = 20\nenabled = true":              "",
	} {
		e := one(t, "config.toml", "model = \"x\"\n[mcp_servers.s]\n"+src+"\n")
		got := strings.Join(e.Doubts, "; ")
		if len(e.Keys) > 0 {
			got = "key"
		}
		if e.Move || want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%q: got %q want %q", src, got, want)
		}
	}
	for _, bad := range []string{"{", "[]", `{"a":1}}`, "{/*", `{"mcpServers":{"a":` + strings.Repeat("[", 1<<20), "null"} {
		if _, err := listMCP(MCPConfig{Path: "a.json"}, bad); err == nil {
			t.Errorf("must fail: %.30s", bad)
		}
	}
	for _, empty := range []string{"", " \n", "{}", `{"mcpServers":null}`, `{"mcpServers":{}}`, `{"projects":[1],"servers":null}`} {
		if es, err := listMCP(MCPConfig{Path: "a.json"}, empty); err != nil || len(es) > 0 {
			t.Errorf("%q: %v %v", empty, err, es)
		}
	}
}

// A project can put anything where a settings file should be.
func TestProjectFilesAreNotTrusted(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".mcp.json")
	c := MCPConfig{Path: p, Folder: dir}
	if es, err := ListMCP(c); err != nil || es != nil {
		t.Errorf("missing: %v %v", es, err)
	}
	try := func(what string) {
		t.Helper()
		done := make(chan error, 1)
		go func() { _, err := ListMCP(c); done <- err }()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%s was read", what)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: hangs", what)
		}
		os.RemoveAll(p)
	}
	os.Symlink("/dev/zero", p)
	try("a link")
	syscall.Mkfifo(p, 0o600)
	try("a pipe")
	os.Mkdir(p, 0o755)
	try("a folder")
	os.WriteFile(p, make([]byte, 1<<20), 0o600)
	try("a huge file")
}
