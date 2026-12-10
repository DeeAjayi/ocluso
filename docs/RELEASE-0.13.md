# Ocluso 0.13.0

- **Why was it blocked, and was it let through later?** `ocluso log --trace REF` answers that for any line of the log:
  why Ocluso stopped it or let it through, and what came of it. For a block, whether the agent got the key later and
  what changed in between (you let it use the key, approved the folder, answered its request). For a use, how it ended,
  whether the key was hidden in the output, and any earlier block. Every line of `ocluso log --json` now has its `ref`.
- **Worth a look.** The trace points out what in an agent's session stands out against what was normal before it: a
  key sent with `curl`, `wget`, `nc` and the like to a host no command sent it to before, tries to see or copy keys, a
  key used in a new folder, many keys in one session, a key printed in output. Facts to judge, not a verdict.
- **What replacing a key touches:** `ocluso impact NAME` lists the folders that use it, its copies and which only you
  can update, commands that get it but never used it, and the steps for that kind of key.
- **`ocluso where`** says how each use is known (declared or seen), marks folders quiet for 90 days, names the
  repository, and keeps uses that have left the newest log files.
- **Keys have an id and a version.** The id stays when a key is replaced; the version goes up by one.
- **`ocluso providers`** prints what Ocluso can do for each provider: check, identity, scopes, expiry, rotate, cancel.
- **The app:**
  - Every line in Activity has **Trace** (**Why?** on a block): the answer, the flags, and the session on a line of
    time, with a dashed line from a block to the use that got the key later.
  - Activity has its chart back: slim bars split by who, session, key or project, with details on hover.
  - A key's page marks each folder declared, seen or quiet, shows the key's version, and has **If you replace it**:
    what to restart, the copies to update, the steps, and what Ocluso can do with that provider.
- **OpenTelemetry:** at the `trace` level, records carry a trace id per AI session and a span id per use of a key, so
  Grafana or Datadog can show a session as one trace.
- The website has 22 integration guides, and shows its logo in link previews.
