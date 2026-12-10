# Ocluso 0.13.2

- **Tracing a key Ocluso handed out once now says what it was.** Temporary keys for an AWS profile, git's credentials,
  a Kubernetes sign-in, a copy sent elsewhere and an MCP server's keys at its start have no end in the log, and the
  trace said "its end isn't in the log". It now explains each one, and names the program that asked: "An AWS tool got a
  temporary key for the profile default … It was asked by aws."
