# ocluso

Keep API tokens in the OS keychain. You and your AI coding agents can **use** them;
nobody **reads** them.

- Values live only in the macOS Keychain (Linux: Secret Service) or, if you choose,
  **1Password** (Touch ID-gated). Metadata (names, dates, policy) is in
  `~/.config/ocluso/tokens.json` and never contains a value.
- `tofu plan`, `gh pr list` etc. receive the tokens they need, in any terminal and in any
  agent session. Tokens are never exported into your shell.
- Output is masked: a value that shows up in debug logs, env dumps or errors becomes
  `[REDACTED:NAME]`, even when it is split across output chunks. Prompts like `tofu apply`'s
  `Enter a value:` still appear immediately.
- Shows expiry (read from GitHub, GitLab and JWTs), rotation policy, and validity checks,
  with cron-friendly exit codes.
- Claude Code, Codex and Cursor pick it up automatically. Obvious attempts to read a value
  fail with a pointer to the right command.
- Includes a macOS menu-bar app.

## Install

```bash
brew install deeajayi/tap/ocluso     # macOS and Linux
ocluso start
```

On Linux, also install `secret-tool` (`apt install libsecret-tools`). Binaries are attached to
each [GitHub release](https://github.com/DeeAjayi/ocluso/releases).

The macOS app isn't signed yet, so build it from source. This needs Go 1.21 or later and the
Xcode Command Line Tools:

```bash
git clone https://github.com/DeeAjayi/ocluso && cd ocluso
./install.sh            # CLI → ~/.local/bin/ocluso, app → ~/Applications/Ocluso.app
```

Use `./install.sh --no-gui` for the CLI only. Uninstall: `ocluso teardown`, then `brew uninstall ocluso`, or delete
`~/.local/bin/ocluso`, `~/Applications/Ocluso.app` and `~/.config/ocluso`.

### Coming from tokenward

ocluso was called tokenward until December 2026. To switch on a machine that has it:

```bash
tokenward teardown                           # remove the old shell and agent integration
ocluso migrate --from-tokenward              # copy tokens, settings and the audit log
ocluso setup                                 # integrate again under the new name
ocluso migrate --from-tokenward --remove-old # once all is well: delete the old stored values
```

Rename any `.tokenward.toml` to `.ocluso.toml` and run `ocluso trust` in that repository.

## Quick start

```bash
ocluso start
```

It finds the API keys exported in your shell files, stores them in the keychain, links each one
to the programs that use it, connects your shell and coding agents, checks the keys with their
providers and takes the lines out. It shows the plan first. Anything unclear (a key set twice,
inside a function, or with no known program) is left where it is. `--dry-run` only previews.

Or step by step:

```bash
ocluso add GITHUB_TOKEN --for tofu,terraform,gh   # paste at the hidden prompt
ocluso add OPENAI_API_KEY --from-env              # take it from your current shell, then `unset` it
pbpaste | ocluso add GITLAB_TOKEN --rotate-every 90d
ocluso setup                                      # lists the files it would change, asks first (d = full diff)
```

Open a new terminal, then:

```bash
tofu plan                                    # shim injects GITHUB_TOKEN, masks output
ocluso run -t OPENAI_API_KEY -- python eval.py
ocluso list                               # offline: expiry, rotation, last check, health
ocluso check                              # online: tests each token, records real expiry
```

### Commands

| | |
|---|---|
| `add NAME` | Store a value: hidden prompt, piped stdin, `--from-env[=VAR]`, or `--from-rc FILE:LINE` (a line `scan-rc` reported). Options: `--env VAR`, `--provider`, `--for cmd,…`, `--expires DATE\|30d`, `--rotate-every 90d`, `--warn 14d`, `--no-agents`, `--check-cmd`, `--check-url`/`--check-header`, `--with OTHER`, `--api-url` |
| `edit NAME` | Change metadata (same options, plus `--agents`, `--clear-check`) |
| `add NAME --aws-profile P` / `login NAME` | Stand for an AWS profile (SSO, assumed role…): each use gets temporary credentials through the `aws` CLI, and nothing is stored. `login` signs in again |
| `import [FILE…] [--only NAME,…]` | Copy credentials from `.env`, `.npmrc` or `~/.aws/credentials` into the store. The files are not changed. Humans only |
| `providers` | List the services ocluso can check tokens against |
| `rotate NAME --auto` | GitLab only: GitLab replaces the token itself and revokes the old value at once |
| `rotate NAME [--check]` | Replace the value and record the rotation date. With `--check`, a rejected value is not stored |
| `rm NAME` | Delete from the keychain and metadata |
| `list [--json] [--exit-code]` | Status table. No network calls |
| `check [NAME…] [--quiet] [--json]` | Live validity check |
| `run [-t NAME]… -- CMD` | Run with tokens in the child's environment; output masked |
| `copy NAME` | Clipboard, auto-cleared after 30s. Humans only |
| `project init NAME…` / `project check` | `.ocluso.toml`: per-repo token names, safe to commit. `--agents-md` also adds a section to the repo's AGENTS.md |
| `trust [DIR] [--yes]` / `untrust [DIR]` / `trust --list` | Approve a repo's `.ocluso.toml` on this machine. Nothing it declares is injected before that. Humans only |
| `shims [list\|sync\|add CMD\|rm CMD]` | Commands that get tokens automatically |
| `setup` / `teardown` | Integrate shell + agents / undo everything. Both list the files they would change and ask first; `--diff` (or `d` at the prompt) shows every changed line, `--dry-run` only previews |
| `scan-rc` | Report tokens exported in shell rc files (never edits them) |
| `cleanup [FILE:LINE…] [--dry-run] [--yes] [--json]` | Remove shell-file lines and history entries whose value ocluso already stores. Asks first. Humans only |
| `guard -- 'CMD'` | Would the agent guard block this? |
| `log [NAME] [--since 24h] [--agents] [--event E] [-f] [--json]` | Audit trail: who used which token, when, for what |
| `mcp` | MCP server for agents |

### Cleaning up after an import

Once a token is stored, the old plain-text copies can go:

```bash
ocluso cleanup --dry-run          # what would be removed, and which programs still hold it
ocluso cleanup                    # asks separately about shell files and history
ocluso cleanup ~/.zshrc:19        # just this line
```

- **Shell files:** a line is removed only if it does nothing but set that variable to exactly
  the value ocluso stores, and nothing else in your startup files uses or sets it. The line
  becomes `: # NAME is now in ocluso`. Anything else is listed and left to you, and so are
  `.env` files unless you name the line. No copy of the file is kept, because it would hold
  your other secrets.
- **Shell history** (zsh, bash, fish): entries containing a stored value are deleted for good.
  Only long, distinctive values are searched for, so a password like `postgres` is skipped.
  An open terminal can write its own history back when it closes, so run it again afterwards.
- **Setup's backups** of files it edited are blanked too.
- **Open terminals** (zsh, bash) unset the variable at their next prompt, if they were opened
  after an `ocluso setup` that includes this feature. Close older ones.
- **Running programs** keep their copy until restarted. The list shows names only, and macOS
  hides system programs from it.
- Terminal scrollback can't be reached: clear it yourself (Cmd-K).

Programs that relied on the export stop getting it. Bind them first with
`ocluso edit NAME --for COMMAND`. Then rotate the value, because it was in plain text.

### A different token in one repo

```bash
ocluso add github-client
cd ~/client-repo && ocluso use GITHUB_TOKEN=github-client
```

In that repo (and its worktrees), everything that would get `GITHUB_TOKEN` or `GH_TOKEN` gets
the client's token. The choice stays on this machine. If that token can't be used, the command
doesn't run, so your usual account never steps in. It goes by the folder you are in, so
`tofu -chdir=client-repo` from elsewhere uses your usual token. For AWS, store each account as a
profile and choose between those. `ocluso use` shows what applies; `--remove NAME` undoes it.

### Keys in MCP server settings

Many MCP servers are set up with a key written in a file such as `~/.cursor/mcp.json`.

```bash
ocluso mcp-keys                 # list them (Cursor, Claude Code, Claude Desktop, Windsurf, Gemini)
ocluso mcp-keys move [SERVER…]  # store the keys; quit the app first
```

The file then holds a placeholder, `{{ocluso:API_KEY}}`, and the server starts through
`ocluso mcp-run`, which fills it in and becomes the server. Remote servers are only listed,
because the app sends that key itself. `mcp-run` starts only servers recorded by `move`; if you
edit one by hand, run `ocluso mcp-keys approve`. Codex's `config.toml` isn't covered.

### Has an AI agent already seen a key?

```bash
ocluso seen
```

Claude Code, Codex, Cursor and Gemini CLI save their conversations on your machine. This
searches them for your stored keys, without showing any, and says which agent saw which key and
when. A key found there was most likely sent to the AI provider too, so replace it. "Not found"
is no proof: deleted conversations, other machines and scrambled values can't be checked. The
audit log also notes when a key was hidden from a command's output.

### Old keys

When you rotate a key, ocluso keeps a fingerprint of the old one, never the value. If the old
key turns up again, in a shell file, an import, an MCP setting or your own paste, it is
recognised: "that is an old value of GITHUB_TOKEN, replaced on 3 Nov". Add `--force` to store it anyway. `rotate --check` also
tells you if the old key still works and needs revoking.

### Env var mapping: which secret becomes which variable

A secret's name and the variable it's injected as are independent:

```bash
ocluso add github-work --env GITHUB_TOKEN --for tofu,gh   # secret "github-work" -> $GITHUB_TOKEN
ocluso map github-work GH_TOKEN --for gh                  # ...and $GH_TOKEN, only when gh runs
ocluso map                                                # SECRET  ENV VAR  WHEN
ocluso run -e MY_API_TOKEN=github-work -- ./script.sh     # one-off mapping for this run
ocluso unmap github-work GH_TOKEN --for gh
```

You can also set everything at once with `add`/`edit --env A,B --command-env gh=GH_TOKEN,glab=GITLAB_TOKEN`,
or per repo with the `[env]` table in `.ocluso.toml`. Two secrets can't claim the same
variable for the same command (`ocluso` refuses), every mapped name is masked and guarded
like the primary one, and agents can't change mappings.

### Storing values in 1Password

With the [1Password CLI](https://developer.1password.com/docs/cli/) (`brew install
1password-cli`, version 2.23 or later), ocluso can keep values in 1Password instead of the
Keychain. First, in the 1Password app, enable **Settings → Developer → Integrate with
1Password CLI**. Then:

```bash
ocluso backend set 1password --vault Private   # new tokens go to 1Password
ocluso migrate --to 1password                  # move existing tokens (copies, verifies, then removes the Keychain copy)
ocluso backend                                 # where each token lives
```

- Each token becomes an **API Credential** item titled `ocluso.<NAME>`, tagged
  `ocluso`, with the value in its concealed `credential` field. Values go to `op` on
  stdin and never appear in argv.
- Reads go through the 1Password app, so they are gated by Touch ID or your password,
  *including reads an agent triggers by running `tofu plan`*. Approvals are cached per
  1Password's session settings.
- `rm` archives the item, so it's recoverable from 1Password's Archive. `rotate` edits the
  same item, keeping 1Password's item history.
- Your organisation's 1Password policies, sharing and activity reporting apply. In CI, set
  `OP_SERVICE_ACCOUNT_TOKEN` and a vault.
- You can mix stores per token (`ocluso add NAME --store 1password`) and move back with
  `ocluso migrate --to keychain`. The guard also blocks agents from reading values via
  `op read`, `op item get --reveal`, `op inject` and `op run --no-masking`.

### Audit log: what accessed what

Every time a value leaves the Keychain, ocluso appends one JSON line to
`~/.config/ocluso/audit.log`. Values are never written. Each line records:

- when it happened, and which tokens
- who: `human`, or the detected agent (`claude-code`, `codex`, `cursor`, `mcp-client`…)
- how: `run`, `shim`, `mcp` or `check`
- the command (masked) and working directory
- the parent process (e.g. `zsh[812]`, `node[4410]`), and the exit code and duration in a
  matching `end` line

Blocked attempts (guard hooks, off-limits tokens, refused `copy`/`--no-mask`), checks,
copies (CLI and app), add/rotate/edit/remove and setup/teardown are logged too.

```bash
ocluso log                         # last 50 events
ocluso log GITHUB_TOKEN --since 7d # one token
ocluso log --agents --event denied # what agents tried that was blocked
ocluso log -f                      # follow live
```

The file is mode 0600 and rotates at 10 MB to `audit.log.1`. Each event is also mirrored to
the system log (macOS unified log / syslog), where it is harder to quietly rewrite:
`log show --last 1d --predicate 'eventMessage CONTAINS "ocluso audit"'`. Set
`OCLUSO_NO_SYSLOG=1` to disable the mirror. Agents are blocked from editing or deleting
the log file. The desktop app shows the same trail under **Activity**, and per token under
**Recent activity**.

### Providers and checks

| Provider | Check | Expiry |
|---|---|---|
| `github` (incl. GHE via `--api-url`) | `GET /user` | `GitHub-Authentication-Token-Expiration` header |
| `gitlab` (self-hosted via `--api-url`) | `GET /api/v4/personal_access_tokens/self` | `expires_at`; revoked/inactive → invalid |
| `openai`, `anthropic`, `gemini` | `GET …/models` | none |
| `jwt` | decodes `exp`/`nbf` locally (no network) | `exp` |
| custom command | `--check-cmd 'aws sts get-caller-identity' --with AWS_ACCESS_KEY_ID` (exit 0 = valid, output masked) | manual `--expires` |
| custom HTTP | `--check-url https://… --check-header 'X-Token: {{value}}'` | manual |

The provider is auto-detected from the token format (`ghp_`, `glpat-`, `sk-ant-`, JWT…).
A `vault token lookup` check is `--check-cmd 'vault token lookup'` with `--env VAULT_TOKEN`.

### Cron

`list --exit-code` and `check` exit with Nagios-style codes: **0** ok, **1** warning (expiring
soon or rotation due), **2** critical (expired, invalid or rotation overdue), **3** unknown
(provider unreachable).

```cron
0 8 * * 1-5  ~/.local/bin/ocluso check --quiet || osascript -e 'display notification "tokens need attention" with title "ocluso"'
```

### Per-repo declaration

```toml
# .ocluso.toml — names only, commit it
tokens   = ["GITHUB_TOKEN", "OPENAI_API_KEY"]
commands = ["tofu", "terraform"]     # optional: auto-inject only for these
[env]
GH_TOKEN = "GITHUB_TOKEN"            # optional alias
```

In that repo, `tofu …` gets both tokens, and `ocluso run -- anything` injects everything
declared. `ocluso project check` tells a new teammate what is missing (exit 2).

**The file is a request, so you approve it once per machine.** Whoever wrote the repository
wrote this file, and the commands it names run that repository's code. Until you approve it,
ocluso injects nothing it declares and says so:

```console
$ cd some-cloned-repo && tofu plan
ocluso: …/.ocluso.toml is not trusted on this machine, so the tokens it requests
(GITHUB_TOKEN, OPENAI_API_KEY) were NOT injected. Review and allow it: ocluso trust
$ ocluso trust          # shows the tokens, aliases and commands requested, then asks
```

- The approval is stored in `~/.config/ocluso/trusted-projects.json`, never in the repo.
- It covers what the file asks for (tokens, commands, aliases). If a later commit asks for
  something different, the file is ignored again until you approve the change. Comments and
  reordering don't count.
- `ocluso project init` trusts the file it writes when you run it. A file written by an
  agent stays a request, and agents can't run `trust`.
- The file must be a regular file holding plain names. A symlink, or anything that isn't a
  name, makes ocluso ignore the file and say which line or entry is wrong.
- If the repository's directory is deleted and another appears at the same path, the old
  approval doesn't carry over. `ocluso trust --list` shows approvals as trusted, changed,
  replaced or missing, and `ocluso untrust PATH` removes one.
- Tokens you bound yourself with `--for` and tokens you name with `-t` are your own choices
  and aren't affected. `project check` exits 1 while the file is untrusted.

### Desktop app (macOS 14+)

`~/Applications/Ocluso.app` adds a menu-bar key icon with a count of tokens that need
attention, and a window with these features:

- Sidebar of tokens with health, an overview dashboard, and a detail page per token
- Add, edit, rotate, check and delete
- **Activity**: the audit trail (who used what, what was blocked), filterable by agents or you
- A getting-started guide, including import of tokens exported in shell files
- Copy to the clipboard after Touch ID or your password (Settings), auto-cleared after 30 seconds and marked concealed so clipboard
  managers skip it
- Notifications when a token is expiring, expired, failing or due for rotation
- Background checks every N hours (Settings; on by default, 12h)
- **Set up agents**: shows the exact diff, then applies or removes it

The app never displays a stored value. It drives the CLI, and new values pass to it on stdin.

## Agents

`ocluso setup` lists every file it would touch (what it keeps there and how many lines
change), applies only after you confirm, and backs up originals. Press `d` at the prompt, or
pass `--diff`, to read a unified diff of every changed line first; `--dry-run` previews
without asking. `ocluso teardown` undoes it. A file you haven't touched
since is restored byte-for-byte; otherwise only ocluso's block or keys are removed and
your later edits are kept. Running setup again is a no-op.

| Where | What setup adds |
|---|---|
| `~/.zshrc` / `~/.bashrc` | One marked line sourcing `~/.config/ocluso/shell/init.sh`. It puts the shim dir first on PATH, and only in agent shells defines `security`/`secret-tool` wrappers that refuse to print passwords |
| Claude Code `~/.claude/settings.json` | `PreToolUse` guard hook on Bash, Read and Grep. `SessionStart` hook that puts shims on PATH via `CLAUDE_ENV_FILE` and tells the agent which token *names* exist. `env.OCLUSO_AGENT` |
| Claude Code `~/.claude/CLAUDE.md`, `~/.claude/skills/ocluso/` | Short global instructions and a skill |
| Claude Code `~/.claude.json` | `mcpServers.ocluso` (only if the file exists) |
| Codex `~/.codex/AGENTS.md`, `~/.codex/config.toml`, `~/.codex/hooks.json` | Instructions, `[mcp_servers.ocluso]`, and guard and session-start hooks. Codex skips new hooks until you approve them with `/hooks` |
| Cursor `~/.cursor/mcp.json`, `~/.cursor/hooks.json` | MCP server and a `beforeShellExecution` guard |

What agents can do:
- Run `tofu plan` and other commands as usual.
- Run `ocluso run -t NAME -- cmd`.
- Use the MCP tools (below).

What fails, with a message pointing at the right command:
- `echo $TOKEN`, `printenv TOKEN`, `env | grep …`
- `security find-generic-password -w`, `secret-tool lookup`, `ps eww`, `/proc/*/environ`
- `ocluso copy`, `--no-mask`
- Piping a token into `base64`/`rev`/`xxd`, or reading rc files that export secrets

The tool itself also refuses `copy`, `--no-mask`, `rotate`, `edit`, `rm` and `setup` when
it detects an agent, and never injects `--no-agents` tokens into agent processes.
`--agents=claude-code,codex` limits a token to those agents. An MCP client that setup didn't
configure is called `mcp:` plus the name it gives itself. Names are self-reported, so this keeps
well-behaved agents apart; it is not a security boundary. See
[docs/THREAT_MODEL.md](docs/THREAT_MODEL.md) for how far this goes.

### MCP server: what agents can and can't do

`ocluso mcp` (registered for Claude Code, Codex and Cursor by `ocluso setup`) exposes:

| Tool | What it does | Agent-safe because… |
|---|---|---|
| `list_tokens` | Names, env vars, store, expiry, health (read-only) | No values exist in metadata |
| `check_tokens` | Live validity checks | Results only; values stay in ocluso |
| `run_command` | Runs a command with tokens injected; masked output; cancellable, with progress | Guarded like the shell hooks; off-limits tokens never injected |
| `request_token` | Asks **you** to add a token: a native macOS dialog (hidden input) shows the agent's name and reason; you paste the value | The value goes dialog → ocluso → Keychain/1Password, never through the agent |
| `request_rotation` | Same, to replace a value after a 401 or expiry warning; re-checks it | As above; the rotation is recorded |
| `set_reminder` | Add an expiry date / rotation policy / warning window | Only **stricter** changes: an agent can't silence a warning |
| `project_init` | Create or extend `.ocluso.toml` | Names only; anything that looks like a value is rejected |

There is deliberately no tool that returns, copies, deletes or migrates a value, or
re-allows an off-limits token. A declined dialog isn't re-shown for 2 minutes (no
nagging). Every request and outcome is in the audit log (`request/mcp`, `add/dialog`,
`rotate/dialog`).

Protocol: MCP 2025-06-18 (falls back to 2025-03-26 and 2024-11-05). Up to 8 tool calls run
concurrently. `notifications/cancelled` kills the running command's whole process group.
Clients that send a `progressToken` get progress updates. Results include
`structuredContent` with an `outputSchema`, and tools carry `readOnlyHint` and
`destructiveHint` annotations so clients can decide what to ask you about. On Linux the
dialog uses `zenity` or `kdialog`. Without a display, the request fails cleanly and tells
the agent to ask you to run `ocluso add`.

## The worked scenario

1. **Store once.** `ocluso add GITHUB_TOKEN --for tofu,terraform`, with the value pasted at
   a hidden prompt. It goes to the Keychain. Nothing reaches shell history, because the value
   is never on a command line.
2. **New terminal.** `tofu plan` resolves to `~/.config/ocluso/shims/tofu`. That shim runs
   `ocluso shim-exec tofu`, which reads the value from the Keychain and starts the real
   `tofu` with `GITHUB_TOKEN` in its environment only. It masks the output through a PTY, so
   colours and the `apply` prompt behave normally. `echo $GITHUB_TOKEN` in that terminal
   prints nothing.
3. **Claude Code in another repo, no instructions.** The Bash tool's shell sources your rc
   file and the SessionStart env file, so `tofu` is the shim there too. The SessionStart hook
   has already told the agent that `GITHUB_TOKEN` exists and is auto-injected into `tofu`.
   The plan works and the debug output shows `[REDACTED:GITHUB_TOKEN]`. Claude's transcript
   only ever contains masked output.
4. **The agent tries to read it.** `echo $GITHUB_TOKEN` is denied by the PreToolUse hook
   before it runs. The reason explains that the variable isn't set in the shell and gives
   the right command. `security find-generic-password … -w` is denied by the hook, and the
   agent-shell function blocks it again if the hooks are bypassed.

This exact flow, with stand-ins for `tofu` and Claude Code, is `TestWorkedScenario` in
[e2e/e2e_test.go](e2e/e2e_test.go).

### Why not `TF_VAR_github_token`?

Passing the token as a Terraform/OpenTofu input variable is worse:

- **It is persisted.** Variable values are written into saved plan files (`tofu plan -out`),
  in plaintext inside the zip. Anything that wires the variable into a resource, output or
  module input also lands in **state**. Plan files get uploaded as CI artifacts; state goes
  to S3 or Terraform Cloud. With `GITHUB_TOKEN`, the provider reads the environment inside
  its own process, so the value never enters Terraform's graph, plan or state.
- **It is displayed.** Unless every declaration has `sensitive = true`, the value appears in
  plan diffs, `tofu console` and some error messages ("Invalid value for variable …").
  `TF_LOG=DEBUG` logs variable values too.
- **It spreads.** Every repo has to declare `variable "github_token"` and pass it through
  modules, so the secret becomes part of each codebase's interface and of every module that
  forwards it.
- **Masking can't reach it.** ocluso masks the process's output stream. It cannot clean a
  zipped plan file or a remote state object. Keeping the value out of those artifacts is
  the only protection.

## Development

```bash
make test            # all unit + end-to-end tests (no real keychain touched)
make test-keychain   # round-trips a throwaway item through the real Keychain/Secret Service
make app             # build/Ocluso.app
gui/check-contract.sh  # the GUI's Swift model decodes the CLI's JSON
```

The end-to-end tests build the binary with `-tags testkeyring`, which adds a file-based
keyring for the test sandbox. Release builds can't store values on disk.

Docs: [threat model](docs/THREAT_MODEL.md) · [design decisions](docs/DESIGN.md) ·
[security policy](SECURITY.md)

## License

[Apache License 2.0](LICENSE). Report vulnerabilities privately as described in
[SECURITY.md](SECURITY.md).

## Landing page

A static marketing page lives in [`site/`](site/): plain HTML/CSS with a little JS, no build
step. Preview it with `python3 -m http.server -d site 8080`. Deploy to S3 with
`BUCKET=… [DISTRIBUTION_ID=…] site/deploy.sh`. [site/README.md](site/README.md) covers S3 website
hosting, a private S3 + CloudFront (OAC) setup, and the optional OpenTofu config in
`site/infra/`.
