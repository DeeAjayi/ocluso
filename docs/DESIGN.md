# Design decisions

## Requirements I pushed back on

- **#8 "agents must never read a value" while the agent has a shell as me.** This can't be
  guaranteed. Anything I can do, the agent can do. I treated it as "no *obvious* path, no
  *accidental* exposure, and an honest threat model", plus `--no-agents` for tokens that
  matter. Real isolation needs another principal (see THREAT_MODEL.md).
- **#9 masking.** This is best-effort against accidents, not adversaries. Any transformation
  defeats it.
- **#16 copy-to-clipboard vs #8.** The clipboard is readable by every process running as you.
  I kept the feature (humans need it) but made it human-only, auto-clearing, marked
  concealed, and blocked agent `pbpaste` while a token is on it.
- **#9 vs #14.** Masking needs lookahead, and interactivity needs zero buffering. I resolved
  it with prefix-only holding plus an idle flush (below).

## Decisions and rejected alternatives

| Decision | Alternatives rejected | Why |
|---|---|---|
| **Go, single static binary** (deps: `x/term`, `creack/pty`) | Python (no system Python on modern macOS, venvs), Rust (slower to iterate, larger dependency tree for the same result), Node | One file to install, cross-compiles to Linux, starts quickly enough for shims |
| **Keychain via `/usr/bin/security -i` with the value hex-encoded on stdin** | cgo + Security.framework (needs a C toolchain, complicates cross-compiling), `security add-generic-password -w VALUE` (value visible in `ps`), `go-keyring` (another dependency for ~80 lines) | No cgo, and the value is never in argv. Linux uses `secret-tool`, which also reads stdin |
| **No `get`/`show` command at all** | A `get` restricted to TTYs | A command that prints values is the one every agent would reach for. `run`, `copy` and the GUI cover the human needs |
| **Injection into one child process** (`run`, shims) | `eval $(tokenward env)` / direnv-style export into the shell | Exporting puts the value in every later process, including agents. That's the problem being solved |
| **PATH shims** (`~/.config/tokenward/shims/tofu`) with per-token `--for` bindings and per-repo `.tokenward.toml` | Shell aliases/functions (not seen by `make`, scripts, `xargs` or non-interactive agent shells), a Claude PreToolUse hook that rewrites commands (fragile parsing of `cd x && tofu plan`, Claude-only), always-on wrapping of every agent command (breaks `cd` persistence and shell state) | Shims work for any process that searches PATH, in every agent and terminal. With no binding they `exec` the real binary at zero cost |
| **Streaming masker that holds only a possible-secret suffix, plus a 100 ms idle flush** | Line buffering (breaks `Enter a value:` prompts), no lookahead (misses values split across reads), larger fixed windows (latency) | Prompts are emitted immediately because their tail isn't a token prefix. Split values are still caught. A paused producer can't stall the terminal. Long held partials are masked rather than shown |
| **Mask base64 at all three alignments, plus JSON/URL-escaped forms** | Raw value only | Catches `Authorization: Basic base64(user:token)` in debug logs, a common real leak |
| **PTY when stdin and stdout are terminals, pipes otherwise** | Always pipes (tofu/gh detect "not a terminal": no colour, prompts disabled), always PTY (merges stderr in CI and agents) | Humans get a terminal-identical experience. Agents and CI get separate stdout and stderr |
| **Don't forward terminal SIGINT in pipe mode** | Forward every signal | The child already got Ctrl-C from the terminal. Sending it twice turns tofu's graceful stop into a forced abort |
| **Nagios exit codes (0/1/2/3) for `check` and `list --exit-code`** | 0/1 only | Ops tooling and cron wrappers already understand them. Warning and critical are distinguishable |
| **Expiry from the provider when it knows** (GitHub header, GitLab `expires_at`, JWT `exp`), with manual `--expires` taking precedence | Manual only | The requirement explicitly wants GitHub's real expiry. Manual entries are never overwritten |
| **Metadata as JSON with `flock` and atomic rename, mode 0600** | SQLite (dependency), Keychain attributes (hard to query, every list would trigger keychain reads) | `list` must be offline and fast. The CLI, the GUI and cron can run concurrently |
| **Agent detection via env markers** (`CLAUDECODE`, `CODEX_SANDBOX`, `CURSOR_AGENT`, plus `TOKENWARD_AGENT` set by setup) | TTY heuristics alone, parent-process inspection | Simple and explainable. It's documented as a heuristic in the threat model. TTY checks are added where they matter (`copy`, `--no-mask`) |
| **Guard as a deny-with-guidance hook, not a silent rewrite** | Silently rewriting commands, or allowing them and relying on masking | The agent learns the right pattern from the denial message on its first mistake. Hooks are the documented interception point |
| **Defense in depth**: hook (Claude, Codex, Cursor) + agent-only shell functions + checks inside tokenward | Hooks only | Codex runs hooks only after you approve them and does not send every tool through them, and any hook can be misconfigured. Each layer is cheap |
| **Setup edits: ordered-JSON round-trip that mimics `JSON.stringify` and keeps the file's indentation, marked text blocks, manifest with a SHA of what was written, plus backups** | Overwriting files, `jq`-style reformatting, patch files, restoring backups blindly on teardown | The diffs are minimal and readable. Teardown restores byte-identical files when you haven't touched them since, and only removes our keys or blocks when you have, so your later edits survive. Running setup again is a no-op |
| **Codex `config.toml`: append a marked `[mcp_servers.tokenward]` table, and skip if one exists** | A TOML library | Appending a new table is always valid TOML. No dependency |
| **MCP server with `run_command`** | No MCP (shell only) | It helps agents without shell access. In Codex's seatbelt sandbox, where Keychain access may be blocked, the MCP server runs outside the sandbox |
| **SessionStart hook writes PATH to `CLAUDE_ENV_FILE` and prints token *names*** | Relying only on CLAUDE.md | Claude learns which tokens exist and that `tofu` gets them automatically, even in repos without a `.tokenward.toml` |
| **`.tokenward.toml` limited to a strict TOML subset**, rejecting unknown keys | Full TOML or YAML | No dependency. Rejecting unknown keys stops a pasted `GITHUB_TOKEN = "ghp_…"` from being silently accepted into a committed file |
| **A repo's `.tokenward.toml` is a request that needs a one-time approval** (`tokenward trust`), stored outside the repo and keyed by the file's physical path, a digest of the tokens, commands and aliases it asks for, and the identity (device and inode) of its directory | Honouring the file as soon as it exists (the original behaviour); approving by path only; hashing the raw file | The file is written by whoever wrote the repo, and the commands it names run that repo's code, so honouring it unasked hands tokens to code nobody chose to trust. A path-only approval would let a later commit ask for more. A raw-file hash would ask again after a comment edit, which teaches people to approve without reading. The directory identity stops a different repo at a reused path from inheriting the approval, without re-asking when the file is merely rewritten. Same idea as `direnv allow` |
| **`cleanup` is a separate, explicit command** that removes an rc line only when it is a lone assignment of exactly the stored value, and deletes whole history entries | Editing rc files during import; commenting lines out; deleting the line; keeping a copy of the file | The original requirement says scanning must not edit. A value match means nothing is lost that isn't in the store. Commenting out would leave the value in the file. Deleting could empty an `if` body or make the next line the target of a trailing `&&`, so the line becomes a no-op. A copy would be a new place for the file's other secrets |
| **`scan-rc` reports only** (file:line, kind, whether it matches a stored token) and teaches the guard which rc files and variables to protect | Auto-migrating or editing rc files | The requirement says not to edit them. Reporting plus guard coverage handles the leak until you remove the line |
| **GUI: SwiftUI `MenuBarExtra` app that shells out to the CLI's `--json` output** | Electron/Tauri (heavy), reimplementing logic in Swift (two sources of truth) | Native, small, no runtime. `gui/check-contract.sh` tests the CLI↔GUI contract. The GUI reads the Keychain only for copy, and passes new values to the CLI on stdin |
| **Test keyring behind the `testkeyring` build tag** | An env-var switch in release builds | A release binary physically can't store values on disk. The e2e tests still run many real processes without touching the Keychain |

## Known gaps / next steps
- A user-presence (Touch ID) Keychain backend via a small signed helper.
- A broker mode that attaches credentials to HTTP requests for allowlisted hosts, so the
  agent never holds the value (see the local broker in [THREAT_MODEL.md](THREAT_MODEL.md)).
- Gemini CLI and opencode hook integrations. They are detected but not configured.
- A Homebrew formula and a notarized app build.
