package e2e

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// put writes a file under the sandbox's home.
func (s *sandbox) put(name, text string) string {
	p := filepath.Join(s.home, name)
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte(text), 0o600)
	return p
}

func text(p string) string { b, _ := os.ReadFile(p); return string(b) }

func startYes(t *testing.T, s *sandbox, dir string, env ...string) string {
	t.Helper()
	out, errb, code := s.run(dir, "", s.env(env...), twBin, "start", "--yes", "--no-check")
	must(t, code == 0, "start: %s %s", out, errb)
	return out + errb
}

// Found by review: each of these lost a key or broke a working setup.
func TestStartKeepsWhatWorks(t *testing.T) {
	gh, other := randomToken("ghp_", 35)+"1", randomToken("ghp_", 35)+"2"
	fresh := func(cmds ...string) *sandbox {
		s := newSandbox(t)
		for _, c := range append(cmds, "gh") {
			os.WriteFile(filepath.Join(s.fakebin, c), []byte("#!/bin/sh\necho \""+c+" ${GITHUB_TOKEN:+set}\"\n"), 0o755)
		}
		return s
	}

	// The keychain's only copy of a value ocluso has no record of.
	s := fresh()
	s.tw(other, nil, "add", "GITHUB_TOKEN")
	cfg := filepath.Join(s.home, ".config", "ocluso", "tokens.json")
	must(t, os.Remove(cfg) == nil, "no tokens.json")
	rc := s.put(".bashrc", "export GITHUB_TOKEN="+gh+"\n")
	out := startYes(t, s, s.home)
	must(t, strings.Contains(out, "already holds another value") && strings.Contains(text(rc), gh), "orphan: %s", out)

	// A .env the shell reads at startup, and one that git tracks.
	s = fresh()
	env := s.put("p/.env", "GITHUB_TOKEN="+gh+"\n")
	s.put(".bashrc", "set -a\n. ~/p/.env\nset +a\n")
	out = startYes(t, s, filepath.Dir(env))
	must(t, strings.Contains(text(env), gh) && strings.Contains(out, "reads it at startup"), "sourced .env: %s", out)
	s = fresh()
	env = s.put("clone/.env", "OPENAI_API_KEY="+randomToken("sk-proj"+"-", 40)+"1\n")
	was := text(env)
	for _, a := range [][]string{{"init", "-q"}, {"add", "-f", ".env"}} {
		c := exec.Command("git", a...)
		c.Dir, c.Env = filepath.Dir(env), append(s.env(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TEMPLATE_DIR=")
		b, err := c.CombinedOutput()
		must(t, err == nil, "git: %s", b)
	}
	out = startYes(t, s, filepath.Dir(env))
	must(t, text(env) == was && strings.Contains(out, "git tracks it"), "tracked .env: %s", out)

	// Other programs' settings that take the variable from the environment.
	s = fresh("npm", "npx")
	s.put(".npmrc", "//npm.pkg.github.com/:_authToken=${GITHUB_TOKEN}\n")
	s.put(".bashrc", "export GITHUB_TOKEN="+gh+"\n")
	startYes(t, s, s.home)
	out, _ = s.shell(s.home, "npm; npx")
	must(t, strings.Contains(out, "npm set") && strings.Contains(out, "npx set"), "npmrc: %s", out)
	s = fresh()
	s.put(".claude.json", `{"mcpServers":{"g":{"command":"x","env":{"PAT":"${GITHUB_TOKEN}"}}}}`)
	rc = s.put(".bashrc", "export GITHUB_TOKEN="+gh+"\n")
	out = startYes(t, s, s.home)
	must(t, strings.Contains(text(rc), gh) && strings.Contains(out, "takes it from your environment"), "mcp env: %s", out)

	// bash login shells read .profile, not .bashrc.
	s = fresh()
	prof := s.put(".profile", "export GITHUB_TOKEN="+gh+"\n")
	startYes(t, s, s.home)
	c := exec.Command("bash", "--login", "-c", "gh")
	c.Env = s.env()
	b, _ := c.CombinedOutput()
	must(t, !strings.Contains(text(prof), gh) && strings.Contains(text(prof), ">>> ocluso >>>"), ".profile: %s", text(prof))
	if runtime.GOOS != "darwin" { // macOS's /etc/profile puts the real programs first again
		must(t, strings.Contains(string(b), "gh set"), "login shell: %s", b)
	}

	// A settings file ocluso can't edit must not block the rest.
	s = fresh()
	s.put(".cursor/mcp.json", "{\n // mine\n \"mcpServers\": {}\n}\n")
	rc = s.put(".bashrc", "export GITHUB_TOKEN="+gh+"\n")
	out = startYes(t, s, s.home)
	must(t, !strings.Contains(text(rc), gh) && strings.Contains(out, "cursor was not connected"), "comment: %s", out)

	// Startup files that read a pipe or the terminal.
	s = fresh()
	must(t, exec.Command("mkfifo", filepath.Join(s.home, "pipe")).Run() == nil, "mkfifo")
	s.put(".bashrc", "source /dev/stdin <<<\"$(echo)\"\n. ~/pipe\n")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c = exec.CommandContext(ctx, twBin, "start", "--dry-run")
	c.Env, c.Dir = s.env(), s.home
	r, w, _ := os.Pipe() // stays open, like a terminal
	defer w.Close()
	c.Stdin = r
	b, err := c.CombinedOutput()
	must(t, err == nil, "hangs or fails: %v %s", err, b)
}

func TestStartMCPOnlyWhatWasShown(t *testing.T) {
	s := newSandbox(t)
	old, now, denied, movable := randomToken("zz", 34)+"1", randomToken("zz", 34)+"2", randomToken("zz", 34)+"3", randomToken("zz", 34)+"4"
	s.tw(old, nil, "add", "ACME_API_KEY")
	s.tw(now, nil, "rotate", "ACME_API_KEY")
	s.tw(denied, nil, "add", "LINEAR_API_KEY", "--no-agents")
	srv := func(name, key, v string) string {
		return `"` + name + `":{"command":"sh","args":["-c","exit 0","postgresql://me:hunter2secretpw@localhost/db","--pw","S3cretPassPhrase"],"env":{"` + key + `":"` + v + `"}}`
	}
	p := s.put(".claude.json", `{"mcpServers":{`+srv("linear", "LINEAR_API_KEY", denied)+`},"projects":{"/a":{"mcpServers":{`+srv("acme", "ACME_API_KEY", movable)+`}},"/b":{"mcpServers":{`+srv("acme", "ACME_API_KEY", old)+`}}}}`)
	out := startYes(t, s, s.home)
	b := text(p)
	must(t, strings.Contains(b, old) && strings.Contains(b, denied) && !strings.Contains(b, movable), "moved the wrong ones: %s", out)
	must(t, strings.Contains(out, "off-limits to AI agents") && strings.Contains(out, "an old value of ACME_API_KEY"), "reasons: %s", out)

	// Passwords ocluso doesn't manage stay out of its own files.
	name := ""
	for _, f := range strings.Fields(strings.NewReplacer(`{{ocluso:`, " ", "}}", " ").Replace(b)) {
		if strings.HasPrefix(f, "ACME") && strings.Contains(f, "ACME_ACME") {
			name = f
		}
	}
	must(t, name != "", "no placeholder: %s", b)
	args := []string{"mcp-run", "--", "sh", "-c", "exit 0", "postgresql://me:hunter2secretpw@localhost/db", "--pw", "S3cretPassPhrase"}
	_, errb, code := s.tw("", []string{"ACME_API_KEY={{ocluso:" + name + "}}"}, args...)
	must(t, code == 0, "approved server: %s", errb)
	_, _, code = s.tw("", []string{"ACME_API_KEY={{ocluso:" + name + "}}"}, append(args, "more")...)
	must(t, code != 0, "a changed server started")
	for _, f := range []string{"tokens.json", "audit.log"} {
		c := text(filepath.Join(s.home, ".config", "ocluso", f))
		must(t, c != "" && !strings.Contains(c, "hunter2secretpw") && !strings.Contains(c, "S3cretPassPhrase"), "%s holds a password", f)
	}
}
