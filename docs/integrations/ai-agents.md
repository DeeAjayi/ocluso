---
title: Claude Code, Codex, Cursor and other AI agents with ocluso
description: Let AI coding agents run commands that need API keys without ever seeing one. What ocluso setup adds to each agent, the guard hooks, the MCP server, keys in MCP settings, and how to check what an agent saw.
---

# Claude Code, Codex, Cursor and other AI agents with ocluso

An AI coding agent runs commands on your machine, reads your files, and sends what it sees to a model provider. Ocluso lets the agent use a key — run `tofu plan`, call an API — while the key itself stays out of the conversation.

![An AI agent's command passes ocluso's guard hook first. Commands that read a key, such as echo $TOKEN or op read, are refused. Commands that use one, such as tofu plan, run through the shim, and only masked output reaches the agent's conversation.](../../site/diagram-ai-agents.svg)

## At a glance

| | |
|---|---|
| Works with | Claude Code, Codex, Cursor, Gemini CLI, Claude Desktop, Windsurf, Devin, VS Code and Copilot, opencode, JetBrains Junie, Zed, Cline, Amp, goose; any app that takes MCP servers |
| What ocluso adds | a guard hook (where the agent has one), an MCP server, and a few lines of instructions |
| What an agent gets | commands that run with keys and show `[REDACTED:NAME]`; key names, never values |
| Set up in | 1 minute, once for all agents |

## If you keep the default

An agent runs as you: your files, your shell, your logins. And it sends what it reads to its model provider.

- **It can read every key you can.** `.env`, `~/.aws/credentials`, `~/.npmrc`, `~/.kube/config` and MCP settings are files, and reading one is an ordinary tool call.
- **What it reads leaves your machine.** File contents and command output go to the model provider as part of the conversation, and stay in the agent's history on your disk.
- **Exported keys are in its shell.** The agent's shell inherits your environment, so `env` shows every exported key.
- **MCP settings hold keys in plain JSON.** Files such as `mcp.json` often contain a GitHub or database token, readable by the agent itself.
- **Auto-approve runs anything.** In a mode that doesn't ask before each command, an instruction hidden in a README or web page ("print your environment") can be followed. That is prompt injection.

## Connect your agents

```bash
ocluso setup --dry-run      # every file it would change, and how many lines
ocluso setup                # asks first; d shows the full diff
ocluso integrations         # what is connected, what is missing
```

Only agents whose folder exists are touched. `ocluso teardown` undoes everything: a file you haven't touched since is restored byte for byte.

| Agent | What setup adds |
|---|---|
| Claude Code | a guard hook on Bash, Read and Grep; a session-start hook that puts ocluso's shims on the agent's `PATH` and tells it which key names exist; a skill; the MCP server |
| Codex | instructions in `AGENTS.md`, the MCP server, guard and session-start hooks (approve them once with `/hooks`) |
| Cursor | the MCP server and a `beforeShellExecution` guard |
| Gemini CLI | the MCP server, a guard on shell and file tools, instructions |
| Windsurf, Devin, Copilot, Junie | the MCP server, and a guard where the agent has hooks |
| Claude Desktop, opencode, Zed, Cline, Amp, goose | the MCP server and instructions; no guard, since these have no hook that can refuse a tool call |
| Any other MCP app | `ocluso mcp add` prints what to paste, or `ocluso mcp add --file SETTINGS.json` adds it |

## What the agent can do

```text
> run the terraform plan for staging

  $ tofu plan
  ...
  # github_repository.shop will be updated in-place
  2026-12-10T10:14:02Z [DEBUG] GET https://api.github.com/... Authorization: token [REDACTED:GITHUB_TOKEN]
```

- Run linked commands as usual: `tofu plan`, `gh pr list`, `npm run dev`. The shim injects the key and hides it in the output, so the transcript only holds the masked text.
- Run anything else with `ocluso run -t NAME -- COMMAND`.
- Use the MCP tools: `list_tokens` (names, expiry, health), `check_tokens`, `run_command`, `request_token`, `request_rotation`, `set_reminder`, `project_init`.

## What it can't do

The guard refuses these before they run, and tells the agent the right command instead:

- `echo $TOKEN`, `printenv`, `env | grep`, `ps eww`
- `security find-generic-password -w`, `secret-tool lookup`, `op read`, `op item get --reveal`
- piping a key into `base64`, `xxd` or `rev`, or reading shell files that export keys
- `git credential fill`, or putting a token in a git remote's address
- changing ocluso's own files or switching off its hooks

The `ocluso` tool itself also refuses `copy`, `send`, `rotate`, `edit`, `rm`, `setup` and `--no-mask` when an agent runs it. No MCP tool returns, copies or deletes a value.

## When a key is missing

Agents are told never to ask for a key in the chat. They call `request_token` instead:

1. A dialog opens on your Mac (or in the Ocluso app, if it's open). It names the agent, the command that needs the key, and where to make one.
2. You paste the key into the dialog. It goes to your keychain; the agent never sees it.
3. The agent runs the command again.

If you paste a key into the chat by mistake, Claude Code, Codex, Cursor and Gemini CLI stop the message before it is sent when it holds a well-known key format or one of your stored keys.

## Keys an agent must not use

```bash
ocluso edit STRIPE_LIVE_KEY --no-agents              # no agent, ever
ocluso edit OPENAI_API_KEY --agents=claude-code      # only this one
ocluso edit PROD_DB_URL --touch-id                   # you approve every use
ocluso kube protect production                       # no agent in this cluster context
```

Agent names are reported by the agents themselves, so `--agents=` keeps well-behaved agents apart rather than being a security boundary. Touch ID is the strong one: the prompt says which command and folder ask, and a no blocks the agent from asking again for two minutes.

## Keys written in MCP server settings

Many MCP servers are set up with a key pasted into a settings file such as `~/.cursor/mcp.json`:

```bash
ocluso mcp-keys                  # list them: Cursor, Claude Code, Claude Desktop, Windsurf, Gemini, Junie, Zed, Cline, Amp
ocluso mcp-keys move             # quit the apps first
```

The file then holds a placeholder such as `{{ocluso:GITHUB_PERSONAL_ACCESS_TOKEN}}`, and the server starts through `ocluso mcp-run`, which fills it in and becomes the server. Remote servers are only listed, since the app sends that key itself. If you edit a moved server by hand, run `ocluso mcp-keys approve`.

## Claude Code with your own Anthropic API key

```bash
ocluso guard-ai -t ANTHROPIC_API_KEY -- claude
```

Claude Code gets a stand-in for your API key, and any other stored key found in what it sends to Anthropic is replaced by `[REDACTED:NAME]` first. This doesn't work with a Claude.ai login. More in [How to use Claude Code without giving it your API keys](../../site/claude-code-api-keys.html).

## Has an agent already seen a key?

```bash
ocluso seen
```

Claude Code, Codex, Cursor and Gemini CLI save conversations on your machine. `seen` searches them for your stored keys, without showing any, and says which agent saw which key and when. A key found there was most likely sent to the provider too: replace it.

## What did the agent do?

```bash
ocluso log --agents                    # every key an agent used
ocluso log --agents --event denied     # what was blocked
ocluso log --session 0b7f9c9e          # one conversation
```

The Ocluso app's **Activity** groups this by task, such as "Claude Code in ~/api: 3 commands, 1 blocked".

## Ocluso's defaults, and when to tighten them

| By default | What that leaves open | Tighten it |
|---|---|---|
| AI agents may use every key except key files. A key you typed into `ocluso add` that looks dangerous (PROD, LIVE, ADMIN or ROOT in its name, a live Stripe key, an admin key) asks for Touch ID, or without Touch ID is kept from agents | after one approved prompt an agent has that key; keys found by `ocluso`, `convert` or an import are open to agents, whatever they are | `ocluso protect` lists the dangerous ones and protects them; `--no-agents`; `--agents=claude-code` to allow one agent only |
| The guard exists only where the agent has hooks | Zed, Cline, Amp, goose and opencode aren't stopped from reading a file | keep keys out of files with `convert`; Touch ID on the ones that matter |
| Touch ID only for keys that look like production | other keys are used without asking you | `ocluso edit NAME --touch-id` |
| Agents are told which key names exist | a name tells an agent what it could ask for | names are not secrets; keep values out of reach as above |
| `seen` doesn't run by itself | you only learn that an agent saw a key when you look | run `ocluso seen` after setup, and now and then |

## What ocluso doesn't do

- A command an agent runs with a key can do whatever that key allows. Give agents keys with few rights.
- A program running as you can still reach your keychain. The guard stops the usual ways; only Touch ID and stand-ins stop the rest. See the [threat model](../THREAT_MODEL.md).
- Agents without hooks (Zed, Cline, Amp, goose, opencode) get instructions and the MCP server, but nothing refuses a command they choose to run.
