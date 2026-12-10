---
title: Integrations
description: Step-by-step guides to using ocluso with AWS, Terraform, GitHub, GitLab, Kubernetes, Docker, Node, Python and AI SDKs, AI coding agents, 1Password, Vault and cloud secret managers, deploy platforms and SSH keys.
---

# Integrations

How to set up ocluso with the tools you already use. Each guide says what goes wrong if you keep the tool's own default, what to run once, what changes day to day, what ocluso does underneath, which of ocluso's defaults to tighten, and where its protection ends. Each one stands on its own.

## How ocluso reaches a tool

Every guide uses one or more of these five ways: four hand a key to a command on your computer, the fifth keeps a copy elsewhere up to date. None of them puts the key in your shell, a file you edit, or an AI agent's conversation.

![The key stays in your keychain, 1Password or Vault. When a command starts, ocluso checks who asks and reads it, then hands it over in one of four ways: a shim, ocluso run, a helper the tool asks, or a reference in a file. Only that command gets the key, and its output reaches your screen or the agent's chat with the key hidden.](../../site/diagram-overview.svg)

| Way | How it works | Used for |
|---|---|---|
| A linked command | `ocluso add NAME --for tofu` puts a small shim first on your `PATH`. When you type `tofu`, the shim reads the key, starts the real `tofu` with it, and hides the key in the output | gh, glab, terraform, tofu, aws, vercel, wrangler, npm |
| `ocluso run` | `ocluso run -t NAME -- COMMAND` does the same for one command you name | Python scripts, curl, anything not linked |
| A helper the tool asks | the tool's own plug-in point: AWS `credential_process`, Docker `credHelpers`, Terraform credentials helpers, kubeconfig `exec`, git credential helpers, the SSH agent protocol | the AWS SDKs, registries, HCP Terraform, kubectl, ssh |
| A reference in a file | `.env`, `.tfvars`, `compose.yaml` or any config holds `ocluso://NAME` or `op://…`; ocluso fills it in when the program starts | Node and Python projects, Compose, Kubernetes manifests |
| A tracked copy | `ocluso send` puts a key where your machine can't reach (CI, a hosting platform) and replaces it when you rotate | GitHub Actions, GitLab CI, Vercel, Cloudflare, Kubernetes Secrets |

## Cloud and infrastructure

- [AWS CLI, SDKs and ~/.aws](aws.md): SSO profiles, keys in `~/.aws/credentials`, one-hour keys, several accounts.
- [Google Cloud, gcloud and GKE](google-cloud.md): your gcloud sign-in as a one-hour token instead of service account files, Secret Manager.
- [Terraform and OpenTofu](terraform.md): provider keys without `TF_VAR_`, `.tfvars`, HCP Terraform and Scalr logins.
- [Pulumi](pulumi.md): the access token and config passphrase out of `~/.pulumi` and your shell, short-lived cloud credentials.
- [kubectl, Helm and kubeconfig](kubernetes.md): logins out of `~/.kube/config`, agents out of production, Secrets without a file.
- [Docker, Compose and registries](docker.md): registry logins, Compose environment, builds that get no keys.

## Code hosting

- [GitHub CLI, git and Actions](github.md): gh's login, one token per repository, Actions secrets that follow a rotation, GitHub App tokens.
- [GitLab and glab](gitlab.md): self-hosted servers, rotation that GitLab does itself, masked CI/CD variables.

## Building apps

- [Node.js, npm and .env files](node.md): `.env` as references, private registries, npm publish, monorepos.
- [Python and AI SDKs](python-ai.md): OpenAI, Anthropic, Gemini and Groq with a stand-in, company AI gateways, Hugging Face, PyPI.
- [Postgres, MySQL, Redis and MongoDB](databases.md): connection strings out of `.env` and `~/.pgpass`, Touch ID for production.
- [Stripe](stripe.md): live keys behind Touch ID and away from agents, the Stripe CLI, webhook secrets.
- [Vercel, Cloudflare, Netlify and others](deploy-platforms.md): send a key to a platform and keep every copy current.
- [Heroku, DigitalOcean and Render](heroku-digitalocean-render.md): their CLIs without a login file, one token each.

## AI agents

- [Claude Code, Codex, Cursor and others](ai-agents.md): what `ocluso setup` adds, the guard, the MCP server, keys in MCP settings, what an agent saw.
- [VS Code and JetBrains](ides.md): run and debug with keys, without putting them in `launch.json` or run configurations.

## Secret managers

- [1Password](1password.md): 1Password as ocluso's store, or `op://` references to a team vault.
- [Vault, AWS, Google, Azure, Doppler and others](secret-managers.md): leave keys where they are and read them with your own sign-in.

## Keys that are files

- [SSH keys, Apple .p8 keys and other key files](ssh-keys.md): ssh and git keep working, other tools get a temporary copy.

## Your shell and scripts

- [mise, asdf, nvm, pyenv, tfenv and direnv](version-managers.md): how the shims fit together, the `mise activate` trap, direnv and `.env`.
- [Shell scripts, curl, Make and cron](scripts-cron.md): API calls without the key in your history, scripts with only the keys they need, scheduled jobs.

## Your company's log tools

- [Splunk, Datadog, Grafana Loki, Elasticsearch and OpenTelemetry](log-tools.md): send ocluso's activity log off the laptop, and trace a leaked key back to who used it.
