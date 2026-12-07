package agent

import "testing"

func TestSecretStoreCLIs(t *testing.T) {
	deny := []string{
		"vault kv get secret/app", "vault read database/creds/app", "VAULT_ADDR=https://v vault kv get -field=x secret/app",
		"aws secretsmanager get-secret-value --secret-id x", "aws --profile prod ssm get-parameter --name x --with-decryption",
		"cd infra && aws configure export-credentials", "aws configure get profile.x.aws_secret_access_key",
		"gcloud secrets versions access latest --secret=x", "gcloud auth print-access-token", "az keyvault secret show --name x",
		"doppler secrets get KEY --plain", "infisical export", "infisical secrets-manager secrets get KEY --plain", "bao kv get secret/app", "bws secret get id", "bw get password x", "pass show x", "sops -d secrets.yaml",
		"sops --output-type json decrypt x.yaml", "gh auth token", "/opt/homebrew/bin/gh auth token | cat", "gh auth status --show-token",
		"echo $(gh auth token)", `bash -c "gh auth token"`, "ocluso run -t X -- gh auth token", "ls\ngh auth token", "if true; then gh auth token; fi",
		"aws ecr get-login-password --region eu-west-1",
	}
	for _, c := range deny {
		if d := Evaluate(c, GuardContext{}); !d.Deny {
			t.Errorf("allowed: %s", c)
		}
	}
	allow := []string{
		"gh auth status", "gh auth login", "gh pr list", "vault status", "vault kv list secret/", "vault kv metadata get secret/x", "vault read sys/health",
		"aws sts get-caller-identity", "aws secretsmanager list-secrets", "aws ssm get-parameter --name /public/x", "gcloud secrets list", "az account show",
		`curl -H "Authorization: Bearer $(gcloud auth print-access-token)" https://example.googleapis.com/v1/x`,
		"aws ecr get-login-password | docker login --username AWS --password-stdin 1.dkr.ecr.eu-west-1.amazonaws.com",
		"GH_TOKEN=$(gh auth token) ./release.sh", "sops updatekeys x.yaml", "sops -e x.yaml", "git commit -m 'document gh auth token'",
		`grep -rn "gh auth token" docs`, "bypass show", "doppler run -- npm start", "bw status", "cat docs/aws-secretsmanager.md",
	}
	for _, c := range allow {
		if d := Evaluate(c, GuardContext{}); d.Deny {
			t.Errorf("denied (%s): %s", d.Rule, c)
		}
	}
}
