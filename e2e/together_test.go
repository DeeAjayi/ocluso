package e2e

import (
	"encoding/base64"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/creack/pty"
)

// The company's rules cover every way a key reaches a program.
func TestPolicyCoversFiles(t *testing.T) {
	b := newFileBox(t)
	b.tw(randomToken("tok_", 30), nil, "add", "API_KEY")
	b.write(filepath.Join(b.repo, "config.yml"), "key: ocluso://API_KEY\n")
	b.write(filepath.Join(b.repo, ".env"), "API_KEY=ocluso://API_KEY\n")
	b.ok(b.repo, "trust", "config.yml", "--yes")
	b.ok(b.repo, "trust", "--yes")
	etc := filepath.Join(b.root, "etc")
	os.MkdirAll(etc, 0o755)
	file := filepath.Join(etc, "policy.json")
	mark := filepath.Join(b.root, "ran")
	for name, c := range map[string]struct {
		policy, agent, want string
	}{
		"broken":    {`{`, "", "policy file can't be read"},
		"stand-in":  {`{"version":1,"require_stand_in":["API_*"]}`, "", "stand-in"},
		"no agents": {`{"version":1,"no_agents":["API_*"]}`, "1", "off-limits to agents"},
	} {
		os.WriteFile(file, []byte(c.policy), 0o644)
		env := []string{"OCLUSO_TEST_POLICY=" + file, "CLAUDECODE=" + c.agent}
		for _, args := range [][]string{{"run", "--no-project", "--file", "config.yml", "--", "touch", mark, "{}"}, {"run", "--", "touch", mark}} {
			_, errb, code := b.in(b.repo, env, args...)
			_, err := os.Stat(mark)
			must(t, code != 0 && err != nil && strings.Contains(errb, c.want), "%s %v: exit %d %s", name, args, code, errb)
		}
	}
}

// Kubernetes logins in the report, the list, Tab and the company's rules.
func TestKubeEverywhere(t *testing.T) {
	s := newSandbox(t)
	realKubectl(t, s)
	one, two := fakeCluster(t), fakeCluster(t)
	tok := randomToken("tok-", 60)
	crt, key := clientCert(t)
	dir := filepath.Join(s.home, ".kube")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "config"), []byte(kubeConfig(one, two, tok, crt, key)), 0o600)
	ca, _ := base64.StdEncoding.DecodeString(two.ca)
	os.WriteFile(filepath.Join(dir, "two.crt"), ca, 0o600)
	out, errb, code := s.tw("", nil, "report")
	must(t, code == 0 && strings.Contains(out, "Kubernetes logins: 3") && strings.Contains(out, "admin@one") && strings.Contains(out, "Fix: ocluso kube move") && strings.Count(out, ".kube/config") == 1, "report: %s%s", out, errb)
	_, errb, code = s.tw("", nil, "kube", "move", "--yes")
	must(t, code == 0, "move: %s", errb)
	out, _, _ = s.tw("", nil, "report")
	must(t, strings.Contains(out, "Kubernetes logins: 1"), "after: %s", out)
	out, _, _ = s.tw("", nil, "list")
	must(t, strings.Contains(out, "kubectl: dev") && strings.Contains(out, "kubectl: prod") && !strings.Contains(out, "only ocluso run"), "list: %s", out)
	out, _, _ = s.tw("", nil, "_complete", "kube", "restore", "")
	must(t, out == "kube-admin-one\tadmin@one\nkube-cert-user\tcert user\n", "Tab: %q", out)
	out, _, _ = s.tw("", nil, "_complete", "kube", "protect", "p")
	must(t, out == "prod\n", "Tab: %q", out)
	file := filepath.Join(s.root, "policy.json")
	for _, p := range []string{`{`, `{"version":1,"require_stand_in":["kube-*"]}`} {
		os.WriteFile(file, []byte(p), 0o644)
		one.seen()
		_, errb, code = s.run(s.home, "", s.env("OCLUSO_TEST_POLICY="+file), filepath.Join(s.fakebin, "kubectl"), "get", "--raw", "/version")
		must(t, code != 0 && !strings.Contains(one.seen(), tok) && strings.Contains(errb, "not given"), "policy %s: %s", p, errb)
	}
	s.assertNoLeakIn(tok)
}

func (s *sandbox) assertNoLeakIn(v string) {
	s.t.Helper()
	for _, o := range s.outputs {
		must(s.t, !strings.Contains(o, v), "a value was printed")
	}
}

func TestTouchInList(t *testing.T) {
	b := newTouchBox(t)
	out, code := b.do(randomToken("", 36), "add", "PROD", "--touch-id", "--yes")
	if code != 0 {
		t.Skipf("not here: %s", out)
	}
	out, _ = b.do("", "list")
	must(t, strings.Contains(out, "asks for Touch ID"), "list: %s", out)
	out, _ = b.do("", "_complete", "run", "-t", "")
	must(t, strings.HasPrefix(out, "PROD\tTouch ID"), "Tab: %s", out)
}

// Plain `ocluso` mentions a config file only if its key can be moved for sure.
func TestHomeMentionsConfigFiles(t *testing.T) {
	b := newFileBox(t)
	os.WriteFile(filepath.Join(b.home, ".bashrc"), nil, 0o644)
	b.tw(randomToken("", 30), nil, "add", "X")
	b.tw("", nil, "setup", "--yes", "--only", "shell")
	b.write(filepath.Join(b.repo, "compose.yaml"), "services:\n  web:\n    image: postgres:16\n    environment:\n      MODE: fast\n")
	b.write(filepath.Join(b.repo, "app.yml"), "api_key: "+randomToken("tok_", 30)+"\n")
	home := func() string {
		out, _ := b.ttyIn(b.repo, nil, "")
		return out
	}
	out := home()
	must(t, strings.Contains(out, "All keys: ocluso list") && !strings.Contains(out, "compose.yaml") && !strings.Contains(out, "app.yml"), "nothing to say: %s", out)
	b.write(filepath.Join(b.repo, "terraform.tfvars"), "db_password = \""+randomToken("pw", 30)+"\"\n")
	b.write(filepath.Join(b.repo, "main.tf"), "variable \"db_password\" { type = string }\n")
	out = home()
	must(t, strings.Contains(out, "1 key in plain text in terraform.tfvars. Move: ocluso convert terraform.tfvars"), "tfvars: %s", out)
}

// ttyIn is ttyEnv in another folder.
func (s *sandbox) ttyIn(dir string, env []string, answer string, args ...string) (string, int) {
	s.t.Helper()
	cmd := exec.Command(twBin, args...)
	cmd.Dir, cmd.Env = dir, append(s.env(env...), "TERM=xterm", "NO_COLOR=1", "COLUMNS=100")
	f, err := pty.Start(cmd)
	must(s.t, err == nil, "pty: %v", err)
	defer f.Close()
	io.WriteString(f, answer)
	out, _ := io.ReadAll(f)
	cmd.Wait()
	return s.record(strings.ReplaceAll(string(out), "\r\n", "\n")), cmd.ProcessState.ExitCode()
}
