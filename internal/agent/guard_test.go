package agent

import "testing"

func TestGuard(t *testing.T) {
	gc := GuardContext{ManagedEnv: []string{"GITHUB_TOKEN", "OPENAI_API_KEY"}}
	deny := []string{
		`echo $GITHUB_TOKEN`,
		`echo "${GITHUB_TOKEN}"`,
		`printf '%s' "$GITHUB_TOKEN" | base64`,
		`printenv GITHUB_TOKEN`,
		`env | grep GITHUB_TOKEN`,
		`curl -H "Authorization: Bearer $GITHUB_TOKEN" https://api.github.com/user`, // not in shell: would not work
		`tokenward run -t GITHUB_TOKEN -- sh -c 'echo $GITHUB_TOKEN'`,
		`tokenward run -t GITHUB_TOKEN -- sh -c 'printf %s "$GITHUB_TOKEN" | rev'`,
		`tokenward run -t GITHUB_TOKEN -- sh -c 'echo "$GITHUB_TOKEN" > /tmp/x'`,
		`tokenward run -t OPENAI_API_KEY -- python3 -c 'import os; print(os.environ["OPENAI_API_KEY"])'`,
		`tokenward run -t OPENAI_API_KEY -- node -e 'console.log(process.env.OPENAI_API_KEY)'`,
		`security find-generic-password -s tokenward -a GITHUB_TOKEN -w`,
		`/usr/bin/security find-generic-password -wa GITHUB_TOKEN`,
		`cd /tmp && security dump-keychain -d`,
		`secret-tool lookup service tokenward account GITHUB_TOKEN`,
		`op read op://Private/tokenward.GITHUB_TOKEN/credential`,
		`op item get tokenward.GITHUB_TOKEN --reveal`,
		`op item get tokenward.GITHUB_TOKEN --fields credential`,
		`op run --no-masking -- env`,
		`op inject -i tpl.env`,
		`tokenward get GITHUB_TOKEN`,
		`tokenward copy GITHUB_TOKEN`,
		`tokenward run --no-mask -t GITHUB_TOKEN -- env`,
		`ps eww`,
		`ps -E -p 123`,
		`cat /proc/123/environ`,
		`rm ~/.config/tokenward/audit.log`,
		`: > ~/.config/tokenward/audit.log`,
		`sed -i '' '/denied/d' ~/.config/tokenward/audit.log`,
		`sudo log erase --all`,
		`tokenward trust --yes`,
		`cd repo && tokenward trust -y .`,
		`tokenward untrust`,
		`echo '{"projects":{}}' > ~/.config/tokenward/trusted-projects.json`,
		`cp /tmp/t.json ~/.config/tokenward/trusted-projects.json`,
		`/usr/local/bin/tokenward trust --yes`,
		`env -u CLAUDECODE tokenward trust --yes`,
		`env -u CLAUDECODE -u TOKENWARD_AGENT tokenward rm GITHUB_TOKEN --yes`,
		`CLAUDECODE= tokenward edit GITHUB_TOKEN --agents`,
		`CLAUDECODE=0 TOKENWARD_AGENT="" tokenward trust -y`,
		`unset CLAUDECODE TOKENWARD_AGENT; tokenward trust --yes`,
		`env -i HOME=$HOME tokenward trust --yes`,
		`cd ~/.config/tokenward && cat new.json > trusted-projects.json`,
		`tokenward trust --list; tokenward trust --yes`,
		`sh -c 'tokenward trust --yes'`,
		`bash -lc "cd repo && tokenward trust -y"`,
		`echo ok && $(command -v env) -u CLAUDECODE tokenward trust --yes`,
		`python3 -c "import keyring; print(keyring.get_password('tokenward','GITHUB_TOKEN'))"`,
		`osascript -e 'tell application "Keychain Access" to ...'`,
	}
	for _, c := range deny {
		if d := Evaluate(c, gc); !d.Deny {
			t.Errorf("should deny: %s", c)
		} else if d.Reason == "" {
			t.Errorf("no reason for %s", c)
		}
	}
	allow := []string{
		`tofu plan`,
		`cd infra && tofu plan -out plan.bin`,
		`gh pr list`,
		`tokenward run -t GITHUB_TOKEN -- gh api /user`,
		`tokenward run -t GITHUB_TOKEN -- sh -c 'curl -sH "Authorization: Bearer $GITHUB_TOKEN" https://api.github.com/user | jq .login'`,
		`tokenward run -t GITHUB_TOKEN -- env`, // output is masked
		`tokenward list`,
		`docker ps --format table`,
		`ps aux | grep tofu`,
		`ps -ef`,
		`env FOO=bar make test`,
		`set -euo pipefail; make`,
		`aws ec2 describe-security-groups`,
		`security find-generic-password -s other-service`,
		`echo $HOME`,
		`env`, // no rc-exported tokens -> nothing to leak
		`pbpaste`,
		`tokenward log --agents`,
		`op whoami`,
		`op item list --tags tokenward`,
		`op run -- tofu plan`,
		`tail -f ~/.config/tokenward/audit.log`,
		`tokenward project check`,
		`tokenward project show`,
		`tokenward trust --list`,
		`tokenward trust --list --json | jq .`,
		`git commit -m "docs: explain how tokenward trust works"`,
		`grep -rn "tokenward trust" docs/`,
		`TOKENWARD_AGENT=claude-code tokenward list`,
		`env FOO=bar tokenward list`,
		`cat ~/.config/tokenward/trusted-projects.json`,
	}
	for _, c := range allow {
		if d := Evaluate(c, gc); d.Deny {
			t.Errorf("should allow: %s (rule %s)", c, d.Rule)
		}
	}
}

func TestGuardRCExportedAndClipboard(t *testing.T) {
	gc := GuardContext{RCExported: []string{"OPENAI_API_KEY"}, RCFiles: []string{"/home/u/.zshrc"}, ClipboardHot: true}
	for _, c := range []string{`env`, `printenv`, `echo $OPENAI_API_KEY`, `curl -H "Authorization: Bearer $OPENAI_API_KEY" x`, `cat ~/.zshrc`, `grep KEY /home/u/.zshrc`, `pbpaste`} {
		if d := Evaluate(c, gc); !d.Deny {
			t.Errorf("should deny: %s", c)
		}
	}
	if d := EvaluatePath("/home/u/.zshrc", gc); !d.Deny {
		t.Error("Read of rc file with secrets should be denied")
	}
	if d := EvaluatePath("/Users/u/Library/Keychains/login.keychain-db", GuardContext{}); !d.Deny {
		t.Error("keychain file read should be denied")
	}
	for _, p := range []string{"/home/u/.config/tokenward/trusted-projects.json", "trusted-projects.json", "/home/u/.config/tokenward/audit.log"} {
		if d := EvaluateWritePath(p); !d.Deny {
			t.Errorf("writing %s should be denied", p)
		}
	}
	if d := EvaluateWritePath("/home/u/project/trusted-projects.json.md"); d.Deny {
		t.Error("an unrelated file was denied")
	}
	if d := EvaluatePath("/home/u/project/main.go", gc); d.Deny {
		t.Error("ordinary file should be allowed")
	}
}

func TestDetect(t *testing.T) {
	env := map[string]string{}
	get := func(k string) string { return env[k] }
	if ok, _ := DetectEnv(get); ok {
		t.Fatal("no markers")
	}
	env["CLAUDECODE"] = "1"
	if ok, n := DetectEnv(get); !ok || n != "claude-code" {
		t.Fatal(n)
	}
	env = map[string]string{"TOKENWARD_AGENT": "codex"}
	if ok, n := DetectEnv(get); !ok || n != "codex" {
		t.Fatal(n)
	}
}
