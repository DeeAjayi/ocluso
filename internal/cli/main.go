package cli

import (
	"errors"
	"fmt"
	"os"
)

const usage = `ocluso - keep API tokens in the OS keychain; let you and your AI agents USE them, never READ them.

New here? Run: ocluso start   (moves the keys in your shell files into the keychain and sets everything up)

Tokens
  add NAME [opts]          store a token (hidden prompt, piped stdin, or --from-env[=VAR])
      --env VAR              env var name(s) to inject as (default: NAME uppercased)
      --provider P           usually detected; list them with: ocluso providers
      --for tofu,gh          inject automatically when these commands run (via shims)
      --expires DATE|30d     record an expiry (providers/JWTs fill this on check)
      --rotate-every 90d     rotation policy;  --warn 14d   warning window
      --no-agents            off-limits to AI agents
      --agents=codex,cursor  only these agents (--agents alone: all of them)
      --check-cmd CMD        custom check, e.g. 'aws sts get-caller-identity' (--with OTHER_TOKEN)
      --check-url URL        custom HTTP check (--check-header 'Authorization: Bearer {{value}}')
      --api-url URL          GitHub Enterprise / self-hosted GitLab base URL
  edit NAME [opts]         change metadata (same options, plus --agents, --clear-check)
  add NAME --aws-profile P   use an AWS profile (SSO, role…): temporary credentials, nothing stored
  login NAME               sign in to that profile (aws sso login);  aws-profiles  lists them
  import [FILE...] [--only NAME,...] [--dry-run] [--yes]
                           copy credentials from .env, .npmrc or ~/.aws/credentials (files unchanged)
  rotate NAME              replace the value; records the rotation date
  rotate NAME --auto       let GitLab replace the token itself (revokes the old one at once)
  rm NAME [--yes]          delete from keychain and metadata
  list [--json] [--exit-code]   names, expiry, rotation, last check, health (offline)

Storage (values live ONLY here)
  backend                  show stores: macOS Keychain / Secret Service / 1Password
  backend set 1password [--vault NAME]   store NEW tokens in 1Password (Touch ID-gated)
  backend set keychain     back to the OS keychain
  migrate --to 1password|keychain [NAME...] [--keep-old]   move existing tokens (verified)
  migrate --from-tokenward [--remove-old]   copy everything stored under the old name
  add NAME --store 1password   per-token choice
  check [NAME...] [--json] [--quiet]   test tokens against providers (exit 0/1/2/3 = ok/warn/crit/unknown)

Use
  run [-t NAME]... [-e VAR=NAME]... -- CMD
                           run CMD with tokens in its environment; output masked
                           (-e injects secret NAME as $VAR for this run only)

Env var mapping (which secret becomes which variable)
  map                      show every SECRET -> $ENV_VAR mapping
  map NAME VAR... [--for CMD]   also inject NAME as $VAR (only for CMD if given)
  unmap NAME VAR [--for CMD]    remove a mapping
  add/edit NAME --env VAR,... --command-env gh=GH_TOKEN,...   set them all at once
  copy NAME                copy to clipboard (humans only; auto-clears after 30s)
  project init NAME...     write .ocluso.toml (names only) | project check | project show
  use GITHUB_TOKEN=other   in this folder, use token "other" as GITHUB_TOKEN (private to this machine)
                           use: show | use --all | use --remove GITHUB_TOKEN
  trust [DIR] [--yes]      approve a repo's .ocluso.toml on this machine; until then nothing
                           it declares is injected, and a changed file must be approved again
  trust --list [--json]    approved files  |  untrust [DIR]   withdraw an approval
  shims [list|sync|add CMD|rm CMD]   commands that get tokens automatically

Agents & shell
  setup [--dry-run] [--diff] [--yes] [--only shell,claude,codex,cursor]
                           list the files it would change, ask, then integrate
                           (--diff, or d at the prompt, shows every changed line)
  teardown [--dry-run] [--diff] [--yes]   undo everything setup did
  setup --status           what is integrated
  scan-rc                  report tokens exported in shell rc files (never edits them)
  mcp-keys [move [SERVER...]] [--file FILE] [--dry-run] [--yes]
                           find keys written in MCP server configs (Cursor, Claude…); move stores
                           them and starts those servers through ocluso
  cleanup [FILE:LINE...] [--dry-run] [--yes] [--json]
                           remove shell-file lines and history entries whose value ocluso
                           already stores; list programs that still hold them (humans only)

Audit
  log [NAME] [--since 24h] [--agents] [--event access|denied|check|…] [-n 50] [--json] [-f]
                           who used which token, when, for which command (never values)
  seen [NAME...] [--json]  search saved AI agent conversations on this machine for your stored keys
  guard -- 'CMD'           test whether the agent guard would block CMD
  mcp                      MCP server (stdio) for agents
  hook <name>              agent hook entry points (used by setup)

  version | help
`

// Main runs the CLI and returns the process exit code.
func Main(argv []string) int {
	return NewApp().Run(argv)
}

// Run dispatches a command.
func (a *App) Run(argv []string) int {
	if len(argv) == 0 {
		fmt.Fprint(a.Stdout, usage)
		return exitOK
	}
	cmd, rest := argv[0], argv[1:]
	var err error
	code := -1
	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(a.Stdout, usage)
		return exitOK
	case "version", "--version":
		fmt.Fprintf(a.Stdout, "ocluso %s\n", Version)
		return exitOK
	case "add":
		err = a.cmdAdd(rest)
	case "edit":
		err = a.cmdEdit(rest)
	case "rotate":
		err = a.cmdRotate(rest)
	case "rm", "remove", "delete":
		err = a.cmdRemove(rest)
	case "list", "ls", "status":
		err = a.cmdList(rest)
	case "check":
		err = a.cmdCheck(rest)
	case "run", "exec":
		code, err = a.cmdRun(rest)
	case "shim-exec":
		code, err = a.cmdShimExec(rest)
	case "copy":
		err = a.cmdCopy(rest)
	case "map":
		err = a.cmdMap(rest, false)
	case "unmap":
		err = a.cmdMap(rest, true)
	case "backend", "store":
		err = a.cmdBackend(rest)
	case "migrate":
		err = a.cmdMigrate(rest)
	case "log", "logs", "audit":
		err = a.cmdLog(rest)
	case "_audit-copy":
		err = a.cmdAuditCopy(rest)
	case "_clipclear":
		err = a.cmdClipClear(rest)
	case "login":
		err = a.cmdLogin(rest)
	case "aws-profiles":
		err = a.cmdAWSProfiles(rest)
	case "providers":
		err = a.cmdProviders(rest)
	case "import":
		err = a.cmdImport(rest)
	case "project":
		err = a.cmdProject(rest)
	case "seen":
		err = a.cmdSeen(rest)
	case "start":
		err = a.cmdStart(rest)
	case "use":
		err = a.cmdUse(rest)
	case "mcp-run":
		code, err = a.cmdMCPRun(rest)
	case "mcp-keys":
		err = a.cmdMCPKeys(rest)
	case "cleanup":
		err = a.cmdCleanup(rest)
	case "trust":
		err = a.cmdTrust(rest)
	case "untrust":
		err = a.cmdUntrust(rest)
	case "shims":
		err = a.cmdShims(rest)
	case "setup":
		err = a.cmdSetup(rest, true)
	case "teardown", "unsetup":
		err = a.cmdSetup(rest, false)
	case "scan-rc":
		err = a.cmdScanRC(rest)
	case "guard":
		err = a.cmdGuard(rest)
	case "hook":
		err = a.cmdHook(rest)
	case "mcp":
		err = a.cmdMCP()
	case "get", "show", "reveal", "print", "export", "cat", "value", "env", "read":
		err = a.refuseReveal(cmd)
	default:
		fmt.Fprintf(a.Stderr, "ocluso: unknown command %q\n\n%s", cmd, usage)
		return exitUsage
	}
	if err != nil {
		var ee exitError
		var ue usageError
		switch {
		case errors.As(err, &ee):
			if ee.msg != "" {
				fmt.Fprintln(a.Stderr, ee.msg)
			}
			return ee.code
		case errors.As(err, &ue):
			fmt.Fprintln(a.Stderr, "ocluso: "+ue.msg)
			return exitUsage
		}
		fmt.Fprintln(a.Stderr, "ocluso: "+err.Error())
		if code > 0 {
			return code
		}
		return exitErr
	}
	if code >= 0 {
		return code
	}
	return exitOK
}

// Exit is a helper for main.
func Exit() { os.Exit(Main(os.Args[1:])) }
