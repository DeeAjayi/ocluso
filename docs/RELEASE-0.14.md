# Ocluso 0.14.0

- **Where a key goes.** `ocluso edit KEY --record-hosts` sends the commands that get the key through a small proxy on
  your Mac, which notes the name of each host they connect to. Nothing is decrypted and no certificate is installed; a
  proxy you set yourself is left alone, and AI agents can't turn it off. It works for `ocluso run`, shims and the MCP tool.
  - `ocluso where KEY` says where it was sent: `Sent to api.stripe.com 41, collect.example.net 1`.
  - A command's trace says "It went to …", and flags an agent sending a key to a host it never went to before.
  - After three days of learning, a new host is an alert: in `ocluso alerts`, as a notification, and on Needs you, with
    That's Fine and Not Me.
  - In the app: hosts under each command in Activity and traces, a Sent to section and a switch on the key's page.
- **How often a key was used.** `ocluso where` gives each key's total (`used 5,259 times in 143 folders`), and so do the
  key cards and the key's page.
- **Worktrees count under their project.** A git worktree outside its repository belongs to the repository's project, and
  temporary folders are one entry in Activity's Project menu.
- **The Mac app, following Apple's macOS guidelines:**
  - The sidebar has three titled groups (Keys, Who and where, Protect), with nothing important at its bottom. It can be
    hidden (⌃⌘S).
  - The menu bar icon opens a menu: what needs you, your keys, Find or Add a Key, Check All, Open, Settings, Quit.
  - An alert opens in its row on Needs you, with That's Fine and Not Me, instead of a dialog that blocks the window.
  - On macOS 26 and later the sidebar floats as glass, and the top bar has the sidebar button, a search capsule and Add key.
  - A Help menu, a Dock menu, and the window's title follows the page. Edit is ⌘I and More Actions ⇧⌘A, so ⌘E and ⌘.
    keep their usual meaning.
- **Every page, reworked:**
  - Needs you opens with four numbers (keys, uses and blocks today, new hosts) and splits what to check from suggestions.
  - Keys can be a table: sort by a column, resize columns, a ··· menu per row.
  - Activity's chart is a thin strip for a day, and only what was blocked is red.
  - Access marks only the exceptions; Projects shows what each folder used; Agents share one time axis.
  - Clean up has one verb and Move All into Ocluso. Break-in is a numbered checklist that ends with signing out.
  - A key's page opens with its numbers, and what replacing it touches folds to one line.
