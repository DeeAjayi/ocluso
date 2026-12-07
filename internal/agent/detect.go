// Package agent detects AI coding agents and guards against obvious attempts
// to read token values.
//
// Detection is a heuristic based on environment variables agents set. An
// agent with a shell running as the user can unset them; see THREAT_MODEL.md.
package agent

import "os"

// Markers are environment variables that indicate an agent context, mapped
// to the agent's name. TOKENWARD_AGENT is set by `tokenward setup`.
var Markers = []struct{ Env, Agent string }{
	{"TOKENWARD_AGENT", ""}, // value is the agent name
	{"CLAUDECODE", "claude-code"},
	{"CLAUDE_CODE_ENTRYPOINT", "claude-code"},
	{"CODEX_SANDBOX", "codex"},
	{"CODEX_SANDBOX_NETWORK_DISABLED", "codex"},
	{"CODEX_CI", "codex"}, // also set on commands approved to run outside the sandbox
	{"CODEX_THREAD_ID", "codex"},
	{"CODEX_MANAGED_BY_NPM", "codex"},
	{"CURSOR_AGENT", "cursor"},
	{"GEMINI_CLI", "gemini-cli"},
	{"AIDER_MODEL", "aider"},
	{"OPENCODE", "opencode"},
	{"AMP_AGENT", "amp"},
}

// Detect returns (true, agentName) if the current process looks like it was
// started by an AI agent.
func Detect() (bool, string) {
	return DetectEnv(os.Getenv)
}

// DetectEnv is Detect with an injectable getenv.
func DetectEnv(getenv func(string) string) (bool, string) {
	for _, m := range Markers {
		v := getenv(m.Env)
		if v == "" || v == "0" {
			continue
		}
		if m.Agent == "" {
			return true, v
		}
		return true, m.Agent
	}
	return false, ""
}
