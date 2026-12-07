# Ocluso 0.6.0

## New

- **Keys a project needs but nobody wrote down.** In a project, `ocluso` and `ocluso project check` name the keys that
  its code or `.env.example` reads, and that neither ocluso nor the project's env files have, with the file and line.
  They only read the code's text (JavaScript, TypeScript, Python, Ruby, Go, Java, Kotlin, Rust, PHP, C#, Elixir, Swift, Prisma).
- **`ocluso convert --need STRIPE_KEY`** asks for such a key and links it to the project in one go. In a monorepo it
  goes to the package whose code reads it, if that has an env file of its own.
- **Keys in `terraform.tfvars`, `.npmrc`, `.yarnrc.yml` and compose files** are also found in a repository's subfolders.
  `ocluso report` counts those at the top of the folders it knows.
- **See what you have cleaned up.** Ocluso counts the keys it takes out of plain-text files: "3 keys taken out of
  plain-text files, 14 so far". The total is also in `ocluso report` and on the app's Activity page. A key that lay in
  several files counts once. Counting starts with this version.
- **A better line to share:** `ocluso report --share` says how many keys are gone and how many are left, without names.
- **The number stays on your computer.** Ocluso still sends nothing by itself. `ocluso report --summary` has it as
  `removed_keys`, for companies that collect those numbers themselves.
