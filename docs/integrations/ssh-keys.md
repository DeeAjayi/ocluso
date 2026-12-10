---
title: SSH keys, Apple .p8 keys and other key files with ocluso
description: Take SSH private keys, App Store Connect .p8 keys, .pem certificates and service account files off the disk. ssh and git keep working, and other tools get a temporary copy only while they run.
---

# SSH keys, Apple .p8 keys and other key files with ocluso

Some keys are files: `~/.ssh/id_ed25519`, an `AuthKey_ABC123.p8` from App Store Connect, a `.pem` for a GitHub App, a Google service account JSON in `~/Downloads`. Any program you run can copy them. Ocluso stores them encrypted and hands them out only when needed.

![git push and ssh find a few lines in ~/.ssh/config that make ocluso their signing agent. Ocluso asks for Touch ID if set, signs with the private key from the keychain, and only the signature goes to the server.](../../site/diagram-ssh-keys.svg)

## At a glance

| | |
|---|---|
| Works with | `ssh`, `git`, `scp`, `rsync`; `xcrun notarytool`, fastlane; any tool that takes a key file path |
| What ocluso keeps | the file, encrypted in `~/.config/ocluso/keyfiles` with a key that is in your keychain (or 1Password, or behind Touch ID) |
| What a tool gets | SSH: a signature, never the key. Other files: the path of a temporary copy that only you can read, deleted when the command ends |
| Set up in | 2 minutes |

## If you keep the default

`ssh-keygen` writes your private key to `~/.ssh`, and Apple, Google and GitHub hand you key files to download.

- **An empty passphrase is the common choice.** Then the file is the key: any program that copies it can sign in as you, from anywhere.
- **One key for everything, for years.** The same SSH key usually opens GitHub, every server and every client's machines, and SSH keys never expire.
- **The agent signs for anyone.** After `ssh-add`, any program running as you can ask the agent for signatures without a prompt. With agent forwarding (`ssh -A`), so can root on the server you connected to.
- **Key files sit in Downloads.** An App Store Connect `.p8` with the Admin role, or a Google service account file, doesn't expire, and iCloud or Time Machine keep copies.

## Find key files lying around

```bash
ocluso keep --find                 # key files in ~/.ssh and ~/Downloads
ocluso keep --find ~/Projects      # or in other folders
```

## SSH keys

```bash
ocluso keep ~/.ssh/id_ed25519      # shows the plan, then asks
ssh me@server                      # works as before
git push                           # works as before
```

**What ocluso does.** It stores the key, reads it back, and only then deletes the file and identical copies in the same folder. It adds a few lines to `~/.ssh/config` so that `ssh` and `git` ask ocluso to sign, the way they would ask an SSH agent. The private key is never handed out, and every use is in `ocluso log`.

- The public half stays where the key was, so `ssh -i` and `IdentityFile` keep working, and a host is only offered the keys it's set up for.
- The SSH agent you had (the system's, 1Password's) is still asked as well.
- If ocluso is ever missing, `ssh` skips those lines.
- A spare copy with a passphrase of its own is offered, in case your keychain is lost.
- If a shell file, `~/.gitconfig` or `~/.aws/config` still points at the file, it stays where it is.

**Approve every signature:**

```bash
ocluso edit ssh-ed25519 --touch-id
```

Like with every SSH agent, a program running as you can ask for a signature. With Touch ID, each one asks you, and the prompt says which program.

**Keep agents off a key:** `ocluso edit ssh-ed25519 --no-agents`.

## A new SSH key that never was a file

```bash
ocluso ssh new github              # the private half is made inside ocluso
ocluso ssh add github me@server    # put the public half on a server
ocluso ssh test github me@server   # sign in with this key and nothing else
ocluso ssh use github github.com   # name it for that host in ~/.ssh/config
ocluso ssh sign github             # git signs your commits with it
```

To replace an old key: `ocluso ssh use github myserver --instead-of ~/.ssh/id_rsa`, then take the old one off the server with `ocluso ssh unadd github myserver --key ~/.ssh/id_rsa`.

## Apple App Store Connect keys (.p8)

```bash
ocluso keep ~/Downloads/AuthKey_ABC123DEF4.p8
ocluso run -t APPLE_KEY_ABC123DEF4 -- xcrun notarytool submit App.zip \
  --key {} --key-id ABC123DEF4 --issuer 69a6de7f-…
```

**What ocluso does.** `{}` becomes the path of a temporary copy that only you can read. The same path is in the key's variable (`$APPLE_KEY_ABC123DEF4`) for tools that read it from there, such as a fastlane lane. The copy is deleted when the command ends. In the output, the key and its base64 form are hidden.

## GitHub App private keys

```bash
ocluso keep ~/Downloads/my-app.2026-12-01.private-key.pem --name MY_APP
ocluso add GITHUB_TOKEN --from github-app://123456/MY_APP/acme/shop --for gh
```

Commands get an installation token for one hour, never the private key. See [GitHub](github.md).

## Google service account keys

```bash
ocluso keep ~/Downloads/acme-shop-3f2a1b.json --name GCP_DEPLOY
ocluso run -t GCP_DEPLOY -- tofu plan
```

Ocluso recognises a service account file and passes it as `GOOGLE_APPLICATION_CREDENTIALS`, the variable Google's libraries read, pointing at the temporary copy. Better still, if you can, don't download a key at all and use your own sign-in: `ocluso add GOOGLE_OAUTH_ACCESS_TOKEN --from gcloud://active`.

## Certificates and .p12 files

```bash
ocluso keep ~/certs/client.p12 --for curl
```

An end date is read from a certificate, so `ocluso list` warns before it runs out. For files without one: `--remind 365d`.

## AI agents and key files

Key files are off-limits to AI agents unless you say `--agents`. SSH keys are allowed unless you say `--no-agents`, because agents push code with git.

## Put a file back

```bash
ocluso keep --back ssh-ed25519             # writes the file again
ocluso keep --back APPLE_KEY_ABC123DEF4
```

## Ocluso's defaults, and when to tighten them

| By default | What that leaves open | Tighten it |
|---|---|---|
| AI agents may use SSH keys | an agent can `git push` and `ssh` as you | `ocluso edit NAME --no-agents`, or a deploy key per repository for agents |
| No Touch ID for SSH keys | any program running as you can ask ocluso to sign, as with every SSH agent | `ocluso edit NAME --touch-id`: each signature asks you |
| Key files (`.p8`, `.pem`, service accounts) are off-limits to agents | the safe default; `--agents` opens it | |
| A key file is handed out as a temporary copy while the command runs | other programs of yours can read it meanwhile | short commands; tokens made from the key (GitHub App) where you can |
| `keep` deletes the file, but not copies in backups | an old Time Machine or iCloud copy still holds the key | replace keys that were ever backed up: `ocluso ssh new` |

## What ocluso doesn't do

- While a command runs, other programs of yours could read its temporary copy.
- Tools that read the SSH key file themselves (Ansible, Terraform's `file()`) and Git apps that don't use `ssh` need the file back.
- Time Machine, iCloud and your browser's download history may still hold a copy. `ocluso move` to a new computer doesn't take key files along.
