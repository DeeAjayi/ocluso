package agent

import (
	"fmt"
	"regexp"
	"strings"
)

// Other tools that print secrets. Only printing is blocked: passing a secret
// to a command is what agents are supposed to do, so $(...) and a pipe into
// --password-stdin are allowed. Like the rest of the guard, this stops
// accidents, not a determined agent.
const kubeOutput = `(?:-o|--output)[=\s]*["']?(?:ya?ml|json|jsonpath|go-template|template|custom-columns)`

var secretStores = []struct{ name, pattern string }{
	{"HashiCorp Vault", `(?:vault|bao)\s+(?:kv\s+get|print\s+token|read\s[^|;&\n]*\b(?:secret|creds|kv)/)`},
	{"AWS", `aws\s(?:[^|;&\n]*\s)?(?:secretsmanager\s+(?:batch-)?get-secret-value|ssm\s+get-parameters?(?:-by-path)?\s[^|;&\n]*--with-decryption|configure\s+export-credentials|configure\s+get\s+\S*(?:aws_secret_access_key|aws_session_token)|ecr(?:-public)?\s+get-login-password)\b`},
	{"Google Cloud", `gcloud\s(?:[^|;&\n]*\s)?(?:secrets\s+versions\s+access|auth\s+(?:application-default\s+)?print-(?:access|identity)-token)\b`},
	{"Azure", `az\s+(?:keyvault\s+secret\s+(?:show|download)|account\s+get-access-token)\b`},
	{"Doppler", `doppler\s+secrets\s+(?:get|download)\b`},
	{"Infisical", `infisical\s+(?:(?:secrets-manager|sm)\s+)?(?:secrets\s+get|export)\b`},
	{"Bitwarden", `(?:bws\s+secret\s+(?:get|list)|bw\s+get\s+(?:password|item|notes|totp))\b`},
	{"pass", `(?:pass\s+show|gopass\s+(?:show|cat))\b`},
	{"SOPS", `sops\s(?:[^|;&\n]*\s)?(?:-d|--decrypt|decrypt)\b`},
	{"GitHub CLI", `gh\s+auth\s+(?:token\b|status\b[^|;&\n]*\s(?:-t|--show-token)\b)`},
	{"GitLab CLI", `glab\s+auth\s+status\b[^|;&\n]*\s(?:-t|--show-token)\b`},
	{"git", `git\s(?:-c\s+\S+\s+)*(?:credential\s+fill|credential-\w+\s+get)\b`},
	{"Kubernetes", `(?:kubectl|oc)\s(?:[^|;&\n]*\s)?(?:config\s+view\s(?:[^|;&\n]*\s)?--raw(?:=true)?(?:$|[\s|;&)"'])|create\s+token\b` +
		`|get\s(?:[^|;&\n]*\s)?(?:[a-z.,]*,)?secrets?(?:[/,\s][^|;&\n]*)?\s` + kubeOutput + `|get\s(?:[^|;&\n]*\s)?` + kubeOutput + `[^|;&\n]*\s(?:[a-z.,]*,)?secrets?(?:$|[/,\s|;&)"']))`},
	{"Amazon EKS", `aws\s(?:[^|;&\n]*\s)?eks\s+get-token\b`},
	{"Heroku", `heroku\s+auth:token\b`},
	{"Fly.io", `(?:fly|flyctl)\s+auth\s+token\b`},
}

// printPos matches where a command's output reaches the agent: runPos without
// $( and backticks, plus `ocluso run -- CMD` and `echo $(CMD)`.
const printPos = `(?:^|[;&|{\n]\s*|(?:^|[^$])\(\s*|\b(?:sudo|exec|xargs|command|nohup|time|then|do|else)\s+|\b(?:ba|z|da)?sh\s+-[a-z]*c\s+["']\s*` +
	`|\bocluso\s[^|;&\n]*\s--\s+|\b(?:echo|printf)\s[^|;&\n]*(?:\$\(|` + "`" + `)\s*)(?:env\s+)?(?:\w+=\S*\s+)*(?:/\S*/)?`

var secretStoreRes = func() []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(secretStores))
	for i, s := range secretStores {
		out[i] = regexp.MustCompile(printPos + s.pattern)
	}
	return out
}()

func evaluateSecretStores(command string) Decision {
	for i, re := range secretStoreRes {
		for _, m := range re.FindAllStringIndex(command, -1) {
			rest, _, _ := strings.Cut(command[m[1]:], "\n")
			if strings.Contains(rest, "--password-stdin") {
				continue
			}
			return deny("secret-store-cli", fmt.Sprintf("This would print a secret from %s into the conversation, which is blocked for agents. "+
				"Pass it straight to the command that needs it instead, as $(...) in an argument or through --password-stdin.", secretStores[i].name))
		}
	}
	return Decision{}
}
