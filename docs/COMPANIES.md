# For companies: are there API keys in plain text on our laptops?

`ocluso report --summary --json` answers with numbers only, so your device management (Jamf, Kandji,
Intune…) can collect it. There is no Ocluso server, and Ocluso sends nothing itself.

```json
{"schema":1,"ocluso":"0.3.0","at":"2026-12-07T09:00Z","plain_text_keys":3,
 "places":{"env_files":1,"history":1,"mcp":0,"programs":0,"shell_files":1},
 "stored_keys":7,"overdue_keys":1,"keys_off_limits_to_agents":2,
 "ai_agents":2,"ai_agents_guarded":2,"folders_looked_in":12,"folders_skipped":1}
```

| Number | Meaning |
|---|---|
| `plain_text_keys` | Different keys that any program on the laptop could read |
| `places` | Where: shell files, shell history, `.env` files, MCP settings, other programs' sign-in files. One key can count in several |
| `overdue_keys` | Keys in Ocluso that have expired, were rejected or are past their replacement date |
| `ai_agents`, `ai_agents_guarded` | Claude Code, Codex and Cursor: installed, and fully connected to Ocluso |
| `folders_skipped` | Projects in Documents, Desktop, Downloads, Library or on other disks, where macOS would ask the user |

## What is never in it

No key, key name, file, folder, project, command, user name or computer name. Your device management adds
which laptop it ran on. The person whose laptop it is can run the same command, and sees each collection in
`ocluso log --event report`. Tell them before you switch it on, and tell them the fix: type `ocluso`.

## What it doesn't prove

"0" means none were found in the places above. It doesn't mean the laptop is compliant: keys in other
files, other projects or password-like text aren't found, and someone can avoid it on purpose. Use it to help a team get to
zero and to notice when that changes, next to your other controls.

## Collect it on macOS

This runs as root, as device management does, and asks the signed-in user's Ocluso. The output is a Jamf
extension attribute; for other tools, drop the `<result>` tags. Try it on one laptop first. It was tested with stand-ins, not
with each product.

```sh
#!/bin/sh
# Ocluso summary: numbers only, read-only.
user=$(stat -f %Su /dev/console)
if [ -z "$user" ] || [ "$user" = root ] || [ "$user" = loginwindow ]; then
  echo "<result>nobody signed in</result>"; exit 0
fi
home=$(dscl . -read "/Users/$user" NFSHomeDirectory | sed 's/^NFSHomeDirectory: //')
IFS=:
for d in ${OCLUSO_DIRS:-/opt/homebrew/bin:/usr/local/bin:$home/.local/bin}; do
  [ -x "$d/ocluso" ] || continue
  # As the user, never as root: the program lies in a folder the user can change.
  out=$(cd / && launchctl asuser "$(id -u "$user")" sudo -u "$user" -H env HOME="$home" "$d/ocluso" report --summary --json 2>/dev/null </dev/null)
  echo "<result>${out:-failed}</result>"; exit 0
done
echo "<result>not installed</result>"
```
