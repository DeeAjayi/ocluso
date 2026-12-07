# Ocluso 0.8.0

## New

- **Agents ask for keys in the app.** While the Ocluso app is open, an agent's request for a key appears there, with
  what the agent says it is for and a field to paste the key into. The agent is only told that the key is stored.
  Without the app, the system dialog is used as before. This also works where a company blocks that dialog.
- **A new app.** A rail on the left names its four places (Home, Keys, Activity, Agents), with one field to search
  with, in the colours of the icon, light and dark. Home opens with one sentence on how things stand and today in four
  numbers: commands by agents, by you, attempts stopped, keys hidden in output. Under it: who is waiting, a card with
  a button for each thing that needs you, your keys with who used each last, each agent's last 24 hours, how many keys
  are out of plain text, and what runs out in the next 30 days. A key, a folder or an agent opens on the page you are
  on, and Back returns there.
- **Activity** has who, what and when in one bar above the chart, each choice with its count. Click a bar in the
  chart to see only that hour or day. An agent that asks for the same key again and again is one row.
- **Clean up** shows every place that still holds a key as plain text (shell files, each `.env` file, each MCP
  server), each with its own button.
- **An agent's page** shows its last 24 hours, how it is connected, and which keys it can and cannot use.
- **Real marks** for services and agents (GitHub, Stripe, npm, Claude and about 40 more), from Simple Icons.
- **More things the app tells you:** a copy on GitHub that still has an old key, a command that failed with a key, an
  agent that isn't connected.
- **Sessions by name.** The activity log keeps the agent's own id for its session (Claude Code, Codex), and the app
  shows the session's title next to it. The id stays on your computer; it is not part of what `ocluso log --to` sends.
- **Who may use a key** is a row of agents on the key's page: click one to let it in or keep it out.

## Fixed

- In full screen, the search field and the tabs were hidden behind an empty bar.
- Folders are shown by name with the path after it, and paths under `/private` are shortened to `~` too.
