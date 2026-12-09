import os from "node:os";

// ocluso decides whether an AI agent is calling from these variables (internal/agent/detect.go)
// and from the programs that started it. Raycast is a person's app, so it never passes them on:
// Raycast may have been started from a terminal that an agent was using. The Mac app does the same
// (gui/Sources/CLI.swift, childEnv). A test checks that this list still matches detect.go.
export const AGENT_MARKERS = [
  "OCLUSO_AGENT",
  "CLAUDECODE",
  "CLAUDE_CODE_ENTRYPOINT",
  "CODEX_SANDBOX",
  "CODEX_SANDBOX_NETWORK_DISABLED",
  "CODEX_CI",
  "CODEX_THREAD_ID",
  "CODEX_MANAGED_BY_NPM",
  "CURSOR_AGENT",
  "GEMINI_CLI",
  "AIDER_MODEL",
  "OPENCODE",
  "AMP_AGENT",
  "GOOSE_TERMINAL",
];

/** The environment for the ocluso program: ours, without agent markers, with the usual folders on PATH. */
export function childEnv(base: NodeJS.ProcessEnv = process.env, home: string = os.homedir()): Record<string, string> {
  const env: Record<string, string> = {};
  for (const [k, v] of Object.entries(base)) {
    if (v !== undefined) env[k] = v;
  }
  for (const k of [...AGENT_MARKERS, "AGENT", "SHLVL"]) delete env[k]; // this is no shell, so `doctor` leaves out shell checks
  if (!env.SHELL) env.SHELL = "/bin/zsh";
  // An app gets a short PATH, so a key's own check command (aws, gh) would not be found.
  const path = (env.PATH ?? "/usr/bin:/bin:/usr/sbin:/sbin").split(":").filter(Boolean);
  for (const d of ["/usr/local/bin", "/opt/homebrew/sbin", "/opt/homebrew/bin", `${home}/.local/bin`]) {
    if (!path.includes(d)) path.unshift(d);
  }
  env.PATH = path.join(":");
  return env;
}
