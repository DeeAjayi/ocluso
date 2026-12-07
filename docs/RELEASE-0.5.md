# Ocluso 0.5.0

## New

- **Send the activity log to a place this machine can't change:** `ocluso log --to https://logs.example.com/ocluso`,
  or `syslog+tls://host:6514`. It is off unless you, or your company's policy, turn it on. Only the time, the
  key's name, who used it and the result are sent, never a key. See exactly what: `ocluso log --to --preview`.
  Entries wait while the receiver is down, and each has a number, so a missing one shows. See [LOGS.md](LOGS.md).
- **For companies:** `log_to`, `log_level`, `log_token` and `log_required` in the policy file. Update every laptop to
  0.5 before you use them: 0.4 refuses a policy with rules it doesn't know. See [COMPANIES.md](COMPANIES.md).

## After upgrading

Quit and reopen your AI apps. The ocluso they started before keeps running until then, and what it does is in
the local log but is not sent.

## Going back to 0.4

Run `ocluso log --to off` first. If you don't, nothing is sent while 0.4 is installed, and sending starts again
with 0.5.
