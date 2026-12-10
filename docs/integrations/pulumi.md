---
title: Pulumi with ocluso
description: Keep the Pulumi access token and the config passphrase out of ~/.pulumi and your shell, give cloud providers short-lived credentials, and keep agents away from pulumi up in production.
---

# Pulumi with ocluso

Pulumi needs up to three kinds of key: its own access token, a passphrase that unlocks your stack's secrets, and the cloud credentials your program uses. Ocluso gives all three to `pulumi` when it starts, and to nothing else.

![You type pulumi up. Ocluso's shim reads PULUMI_ACCESS_TOKEN, the config passphrase and short-lived cloud credentials, and starts the real pulumi with them in its environment for this run. The output reaches your terminal with the values hidden.](../../site/diagram-pulumi.svg)

## At a glance

| | |
|---|---|
| Works with | the `pulumi` CLI, Pulumi Cloud or a self-managed backend, the passphrase secrets provider, AWS, Google, Azure and other providers |
| What ocluso keeps | `PULUMI_ACCESS_TOKEN`, `PULUMI_CONFIG_PASSPHRASE`, cloud keys or profile references |
| What a command gets | those values in `pulumi`'s environment only, hidden in its output |
| Set up in | 2 minutes |

## If you keep the default

- **`pulumi login` writes the token to `~/.pulumi/credentials.json`**, in plain text, where any program can read it. The token can read every stack you can, including their secrets.
- **The passphrase ends up exported.** With the passphrase secrets provider, people put `export PULUMI_CONFIG_PASSPHRASE=…` in their shell file, so every program gets it, and with it every encrypted secret in every stack config committed to the repository.
- **`pulumi stack output --show-secrets` and `pulumi config get` print secrets** in plain text, into scrollback, logs and AI agents' conversations.
- **Cloud credentials are the same story as Terraform's**: long-lived keys in `~/.aws/credentials` or a service account file.

## Set it up

```bash
pulumi logout                                       # removes the token from ~/.pulumi/credentials.json
ocluso add PULUMI_ACCESS_TOKEN --for pulumi         # paste the token; ocluso checks it with Pulumi
ocluso add PULUMI_CONFIG_PASSPHRASE --for pulumi    # only if you use the passphrase provider
ocluso add aws-dev --aws-profile dev --for pulumi   # cloud credentials, short-lived
```

Open a new terminal. Then, as usual:

```bash
pulumi preview
pulumi up
```

**What ocluso does.** `pulumi` now resolves to ocluso's shim, which reads the linked values, starts the real `pulumi` with them in its environment, and hides them in the output. Pulumi reads `PULUMI_ACCESS_TOKEN` instead of its credentials file, so you stay signed in without the file. For AWS, the profile gives temporary credentials each run; see [AWS](aws.md). For Google, use `--from gcloud://active` as in [Google Cloud](google-cloud.md).

## Per stack, per folder

A client's or production stack can use another token:

```bash
ocluso add pulumi-client --env PULUMI_ACCESS_TOKEN
cd ~/work/client-infra && ocluso use PULUMI_ACCESS_TOKEN=pulumi-client
```

## Output that is data

`pulumi stack output --json` and `pulumi stack export` can contain secret values. On screen, keys ocluso knows are hidden; in a file they would break it. Prefer `--show-secrets` only when you need it, and never in an agent's session.

## Ocluso's defaults, and when to tighten them

| By default | What that leaves open | Tighten it |
|---|---|---|
| A linked `pulumi` gets the keys for every command: `preview`, `up` and `destroy` alike | an AI agent that may preview may also run `pulumi up` or `destroy` | `--no-agents` on production credentials, or `--touch-id` so every run asks you |
| AI agents may use the Pulumi token | an agent can read every stack's outputs and secrets with `--show-secrets` | `--no-agents` on the token; a team token with fewer rights |
| The passphrase unlocks every stack that uses it | one stolen passphrase opens all of them | a passphrase per stack, or a cloud KMS secrets provider |
| ocluso hides values it stores | a stack's own secrets that ocluso doesn't store are printed as they are | avoid `--show-secrets`; keep secrets in a secret manager |

## Check it works

```bash
ocluso check PULUMI_ACCESS_TOKEN
pulumi whoami
ocluso log --since 1h
```

## What ocluso doesn't do

- It doesn't manage Pulumi's own secrets: values in `Pulumi.<stack>.yaml` stay encrypted by Pulumi, and anyone with the passphrase or the cloud key can read them.
- In CI, use Pulumi's OIDC integration rather than a stored access token.
