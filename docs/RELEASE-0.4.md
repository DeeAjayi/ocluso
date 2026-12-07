# Ocluso 0.4.0

## After upgrading

1. Quit and reopen your AI apps (Claude, Codex, Cursor and others). They keep the old ocluso running
   until then. It can't read or lose what 0.4 adds (gateway keys, Kubernetes logins, Touch ID keys,
   protected contexts), but it doesn't know the new rules, such as a company policy.
2. Run `ocluso setup` once. It updates the parts in your shell and AI tools. In Codex, approve the
   changed hooks with `/hooks`.

## New

- **Touch ID for dangerous keys** (Mac): `ocluso add NAME --touch-id` asks at every use.
- **Kubernetes:** `ocluso kube move` takes the logins out of your kubeconfig; `ocluso kube protect CONTEXT`
  keeps AI agents out of a cluster.
- **Keys in other config files:** `ocluso convert terraform.tfvars`, `.npmrc`, `.yarnrc.yml` or `compose.yaml`,
  and `ocluso run --file config.yml -- app --config {}` for any other.
- **For companies:** stand-ins work behind your own AI gateway (`--base-url`), requests are searched for
  keys before they are sent, and a policy file can set the rules (`ocluso policy`). See [COMPANIES.md](COMPANIES.md).
- **More AI tools** connected by `ocluso setup`: Claude Desktop, Gemini CLI, Windsurf and VS Code. Any other:
  `ocluso mcp add`.
- **A key pasted into a chat** is stopped before it is sent, in Claude Code, Codex, Cursor and Gemini CLI.
- **A friendlier command line:** short help, `COMMAND --help`, "did you mean", Tab completion, a man page.

## Changed

- `ocluso list` shows other columns: does the key work, when does it run out, who uses it. The old table is
  `ocluso list --all`. Scripts should use `--json`, which has the same fields as before and some new ones.
- Commands that take no arguments refuse extra words (exit code 64) instead of ignoring them.

## Going back to 0.3

First, with 0.4 still installed:

1. `ocluso teardown`, because 0.3 doesn't know the new hooks.
2. `ocluso kube restore NAME` for each Kubernetes login.
3. `ocluso edit NAME --no-touch-id` for each key that asks for Touch ID.

Version 0.3 can't read Kubernetes logins, gateway keys or Touch ID keys. Their values stay in your
keychain, and 0.4 finds them again. Keep `~/.config/ocluso/tokens-extra.json`: it holds their details.
