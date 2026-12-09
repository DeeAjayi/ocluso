# Approvals: a person says yes before an AI agent gets a key

From ocluso 0.10. A company rule for a few important keys. It only adds a check: `no_agents` and the user's own rules
still apply. People at the keyboard are not asked.

```json
{
  "version": 1,
  "contact": "it@example.com",
  "approve": ["*_PROD"],
  "approve_at": "https://approve.example.com",
  "approve_token": "…"
}
```

This goes into the [policy file](COMPANIES.md#rules-for-every-laptop). Ocluso 0.9 and older refuse a policy with
these rules and then give out no keys, so update first. Everybody on the laptop can read `approve_token`, so it may only
create requests and read one by its id. It must never be able to approve one.

## What the laptop sends

Tell the people whose laptops these are. `ocluso policy` shows them the rule and the address. For each use of such a key by an agent:

| Field | Example | |
|---|---|---|
| `id` | 32 hex digits | Random, new for each request |
| `device` | `5f2c…` | The id the [activity log](LOGS.md) uses, also if no log is sent |
| `user` | `ada` | The user name on that computer |
| `key` | `DB_PROD` | The key's name |
| `agent` | `claude-code` | Or `another agent` |
| `program` | `psql` | Its name only. `sh` for a command over MCP, `ocluso` for a broker session, or `another program` |
| `at` | `2026-12-09T10:00:00Z` | By the laptop's clock |

Never the key, the command's arguments or a folder. The answer's `by`, the name of who decided, goes into the laptop's own log.

## The protocol

`POST {approve_at}/v1/requests` with `Authorization: Bearer TOKEN` and the fields above as JSON. Then, every 2 seconds,
`GET {approve_at}/v1/requests/{id}` with the same header. Both answer 200 with:

```json
{"id":"…","state":"waiting","by":"","until":""}
```

- `state` is `waiting`, `approved`, `declined` or `expired`. `by` is a name to show.
- `until` is when an approval ends (RFC 3339). It is required with `approved`, and ignored otherwise.
- The same `id` with the same body gets the same answer. With another body: 409.
- 429 is for a laptop that asks too often, so that nobody is worn down until they say yes. The agent is told to wait ten minutes.
- A request waits at most 5 minutes, then it is `expired`.
- An approval is for one use, or for a time of up to an hour. The server remembers a timed one: a new request with the same
  device, user, key, agent and program is then `approved` at once. The laptop stores nothing.

Everything else is a no: no connection, an unknown certificate, a redirect, another status, an answer over 16 KB, another `id`,
an `until` in the past. While a person is deciding, up to four failed polls in a row (no connection, 429 or 5xx) are forgiven.
Only https works, with the system's certificates and the policy's `ca_file`. The proxy comes from `HTTPS_PROXY`.

## How it behaves

| Where | What happens |
|---|---|
| `ocluso run`, commands that get keys by themselves, `.env` and config files, stand-ins, key files, git, kubectl | The command waits up to 5 minutes and says so, with the key's name and `contact`. Ctrl-C stops it |
| A command over MCP | Waits 45 seconds, because many apps give up after a minute. Then the agent is told to make the same call again, which goes on with the same request |
| AWS tools with a login kept in ocluso | Wait 50 seconds: AWS's libraries give up after a minute |
| SSH keys | ssh waits up to 90 seconds. One approval is for one connection |
| The [broker](BROKER.md) | One approval is for one session, which lasts until the agent closes it. The agent waits 25 seconds. A broker that runs as another user, or with a keychain of its own, can't ask, so it refuses |
| MCP servers that get their key from ocluso | Refused, whoever starts them: a server would keep the key for days. Give it a key of its own |
| `ocluso check` by an agent, and anything in the background | The key is not read, and nobody is asked |

- One request per key and command. A command inside an approved one uses what that one has. The two halves of an AWS key count as one.
- A key made from another one (a GitHub App's token, say) also needs approval for the key it is made from, if the rule names that one.
- Programs that ask for a login several times, as Terraform may, send several requests. Approve those for a while, not for one use.
  But commands over MCP, and all that start with a shell, have the program `sh`: an hour for that is an hour for any command.
  An approval for a while also helps after 45, 50 or 90 seconds ran out, or if the agent's own time limit ended the command.

The log has `approval` entries (`asked`, `approved: by …`) and `denied` ones (`approval declined`, `expired`, `unanswered`,
`unreachable`). If you collect the log, it gets the same words without the names of who decided.

## What it can't do

It binds ocluso, not the laptop. It relies on recognising AI agents, as `no_agents` does, and an agent that runs as the user and
tries hard can get round that or read the keychain itself. If a person starts an agent with a key in its environment, that
person gave it the key. A yes is for the command, and
ocluso can't see what the command does with the key. For keys where that is not enough, keep them off the laptop.
