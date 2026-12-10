---
title: Heroku, DigitalOcean and Render CLIs with ocluso
description: Replace the login files of the heroku, doctl and render CLIs with a token from your keychain, give each CLI only its own token, and keep AI agents from deploying or deleting apps.
---

# Heroku, DigitalOcean and Render CLIs with ocluso

Each of these CLIs signs in once and keeps a token on disk that can do anything your account can: deploy, scale, read config vars, delete apps. Ocluso keeps the token in your keychain and hands it to that one CLI.

![You type heroku. Ocluso's shim reads HEROKU_API_KEY from the keychain and starts the real heroku CLI with it, so no token sits in ~/.netrc. doctl and render work the same way with their own variables.](../../site/diagram-heroku-digitalocean-render.svg)

## At a glance

| | |
|---|---|
| Works with | `heroku`, `doctl`, `render`, the Terraform providers for all three |
| What ocluso keeps | `HEROKU_API_KEY`, `DIGITALOCEAN_ACCESS_TOKEN`, `RENDER_API_KEY` |
| What a command gets | its own token, in its environment only; ocluso checks each with its provider |
| Set up in | 1 minute per CLI |

## If you keep the default

- **`heroku login` writes your API token to `~/.netrc`**, a plain file that other tools read too, often next to passwords for other hosts. The token is your whole account.
- **`doctl auth init` saves the token in doctl's config file**, in plain text. A DigitalOcean token with write scope can create and destroy droplets, databases and DNS.
- **`render login` keeps a token in Render's CLI config**, with access to every service in the workspace.
- **Config vars are readable through the CLI.** `heroku config` and similar commands print every secret your apps use, so the CLI token is also a key to all of them.
- **These tokens rarely expire.** They work until someone revokes them.

## Set it up

```bash
heroku logout                                                   # removes the token from ~/.netrc
ocluso add HEROKU_API_KEY --for heroku,tofu,terraform           # make one with: heroku authorizations:create

doctl auth remove --context default                             # or delete doctl's config
ocluso add DIGITALOCEAN_ACCESS_TOKEN --for doctl,tofu,terraform

ocluso add RENDER_API_KEY --for render                          # an API key from Render's account settings
```

Each CLI reads its variable instead of its login file:

```bash
heroku apps
doctl compute droplet list
render services
```

**What ocluso does.** The shim for each CLI reads that CLI's token from the keychain and starts the real program with it in its environment, hiding it in the output. `doctl` gets only the DigitalOcean token, never Heroku's. Ocluso checks each token with its provider, so `ocluso list` shows whether it still works and when it runs out.

Prefer tokens with an end date and the fewest rights: `heroku authorizations:create --expires-in`, and DigitalOcean's scoped, expiring tokens.

## Config vars

To set a config var without the value in your history:

```bash
ocluso run -t STRIPE_LIVE_KEY -- sh -c 'heroku config:set STRIPE_SECRET_KEY="$STRIPE_LIVE_KEY" -a shop'
```

The value is briefly in that command's arguments, which other programs can see while it runs. `ocluso send` doesn't support these three platforms, so ocluso can't replace such a copy for you when you rotate; note it with `ocluso send STRIPE_LIVE_KEY --by-hand heroku:shop` to be reminded.

## Ocluso's defaults, and when to tighten them

| By default | What that leaves open | Tighten it |
|---|---|---|
| Each CLI gets its token for every command | an AI agent that may run `heroku logs` may also run `heroku apps:destroy` or `heroku config` | `--no-agents` on account tokens |
| AI agents may use these tokens | an agent can deploy, scale or read every config var | a separate, limited token for agents, or none |
| Ocluso sets no end date | the token lasts as long as the provider lets it | expiring tokens, and `--rotate-every 90d` |
| `send` doesn't reach these platforms | a key you set as a config var isn't replaced on rotation | `--by-hand` notes, so ocluso reminds you |

## Check it works

```bash
ocluso check HEROKU_API_KEY DIGITALOCEAN_ACCESS_TOKEN RENDER_API_KEY
ocluso log --since 1d
grep -c heroku ~/.netrc     # 0 once the old login is gone
```

## What ocluso doesn't do

- It doesn't take over these CLIs' login files for you, as it does for gh or npm. Log out of each CLI yourself.
- Config vars on the platform are out of ocluso's hands: anyone with access to the app can read them.
