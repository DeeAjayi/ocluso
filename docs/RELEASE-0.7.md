# Ocluso 0.7.0

## New

- **`ocluso send` puts a key into GitHub's secrets**, without showing it: `ocluso send OPENAI_API_KEY github:acme/shop`. For
  Actions, a deployment environment (`--env`), Dependabot or Codespaces (`--app`). It uses GitHub's own tool, `gh`, shows
  you the repository and asks first.
- **Replaced here, replaced there.** `ocluso rotate` also updates the copies on GitHub. If somebody changed or deleted one there
  meanwhile, ocluso leaves it alone and tells you.
- **Copies you made by hand.** `ocluso send OPENAI_API_KEY --by-hand Cursor` notes that Cursor has the key. Ocluso reminds you
  to change it there after you replace the key. `ocluso send` lists all copies; `hacked`, `where`, `rm` and the app show them too.
- **`ocluso move` sets up your keys on a new computer.** `ocluso move --save` writes their names and settings to a file, never a
  key. On the new computer, keys in 1Password or another secret manager work again, and ocluso asks for the rest.

## Fixed

- `ocluso setup` no longer shows thousands of changed lines for a small change in a large file.

Both new commands are for people; AI agents can't run them. `ocluso list` and `ocluso check` now warn (exit code 1) while a
noted copy still has an old key.
