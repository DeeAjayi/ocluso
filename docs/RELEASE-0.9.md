# Ocluso 0.9.0

- **SSH keys.** `ocluso keep ~/.ssh/id_ed25519` moves an SSH key into ocluso. `ssh` and `git` work as before, but they
  ask ocluso to sign, and no program gets the key. Each use is in the log, and you decide which AI agents may use it.
  Signed commits keep working.
- **Key files.** `.pem`, `.p8`, `.p12`, service accounts and AWS `.csv` downloads go into ocluso too. A command gets a
  temporary copy, which goes when the command ends. End dates are read from certificates.
- **The app watches Downloads**, if you let it, and offers to store a key the moment it lands there.
- **A sharper app.** A sidebar with counts, each agent's last 24 hours on a line of time, your keys as a table, and one
  field that finds a key or takes a pasted one. Text size is in Settings.
- **Menu bar.** Add a key without opening the window. The icon's middle line is mint while an agent uses a key, and an
  amber dot means something needs you.
- Increase Contrast and Reduce Transparency are followed.

SSH keys on a security key (`sk-`) stay where they are.
