package cli

import (
	"errors"
	"fmt"
	"os"
)

const usage = `ocluso - keeps your API keys out of files, chats and logs; commands and AI agents can still use them.

New here? Type: ocluso   (shows a plan, asks once, then moves the keys in your shell files, this folder's .env and
                          MCP settings into your keychain and connects your shell and AI tools; same as: ocluso start)
Been hacked?  ocluso hacked   (every key, the most dangerous first, and where to cancel it)
Just curious? ocluso report   (which of your keys could any program read right now? changes nothing)
              report --share: one line to post   report --summary [--json]: numbers only, for a company to collect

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
  add NAME --from REF      a key kept in another secret manager, read there each time (edit has --from too)
  sources [--json]         those managers (1Password, Vault, AWS…) and what a REF looks like
  import [FILE...] [--only NAME,...] [--dry-run] [--yes]
                           copy credentials from .env, .npmrc or ~/.aws/credentials (files unchanged)
  convert [FILE...] [--only VAR,...] [--dry-run] [--yes] [--no-shim]
                           move the keys in .env into ocluso: the file keeps VAR=ocluso://NAME
  convert --example        write .env.example for teammates: names and references, no values
  convert --vault NAME     find the keys in a 1Password vault and write their addresses instead
                           (with --example: into .env.example, for the team)
  dotenv [FILE...] [--json]   which keys the .env files here refer to, and which are still plain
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
                           also fills NAME=ocluso://TOKEN lines of .env and .env.local once you
                           trust them (--env-file FILE: those files instead; --no-project: none)
                           (-e injects secret NAME as $VAR for this run only)
      --stand-in[=NAME]      CMD never gets the real key, only a stand-in that works through ocluso
                             while CMD runs (OpenAI, Anthropic, Gemini, Groq)
                             add/edit NAME --stand-in: always, shims included; --no-stand-in: undo
      --clean-env            CMD gets PATH, HOME and other basics plus those keys, and nothing else
                             from this shell

Env var mapping (which secret becomes which variable)
  map                      show every SECRET -> $ENV_VAR mapping
  map NAME VAR... [--for CMD]   also inject NAME as $VAR (only for CMD if given)
  unmap NAME VAR [--for CMD]    remove a mapping
  add/edit NAME --env VAR,... --command-env gh=GH_TOKEN,...   set them all at once
  copy NAME                copy to clipboard (humans only; auto-clears after 30s)
  project init NAME...     write .ocluso.toml (names only) | project check | project show
  use GITHUB_TOKEN=other   in this folder, use token "other" as GITHUB_TOKEN (private to this machine)
                           use: show | use --all | use --remove GITHUB_TOKEN
  trust [DIR|FILE] [--yes]   approve a repo's .ocluso.toml and .env references on this machine;
                           until then nothing they ask for is injected, and a file that asks
                           for something else must be approved again
  trust --list [--json]    approved files  |  untrust [DIR]   withdraw an approval
  shims [list|sync|add CMD|rm CMD]   commands that get tokens automatically

Agents & shell
  setup [--dry-run] [--diff] [--yes] [--only shell,claude,codex,cursor]
                           list the files it would change, ask, then integrate
                           (--diff, or d at the prompt, shows every changed line)
  teardown [--dry-run] [--diff] [--yes]   undo everything setup did
  setup --status           what is integrated
  integrations [--json]    tools and MCP servers: what is added, what is still missing, how to fix it
  scan-rc                  report tokens exported in shell rc files (never edits them)
  mcp-keys [move [SERVER...]] [--file FILE] [--dry-run] [--yes]
                           find keys written in MCP server configs (Cursor, Claude…); move stores
                           them and starts those servers through ocluso
  cleanup [FILE:LINE...] [--dry-run] [--yes] [--json]
                           remove shell-file lines and history entries whose value ocluso
                           already stores; list programs that still hold them (humans only)

Safety
  doctor [--json]          is everything working, and if not, what to type (offline; exit 0/1/2 = ok/warn/fail)
  commit-check [--json]    look for keys in what is staged in git (exit 1 = found)
  commit-check --install | --remove   check every commit in this repository
  completion zsh|bash|fish   complete commands, options and token names with Tab

Audit
  log [NAME] [--since 24h] [--agents] [--event access|denied|check|…] [-n 50] [--json] [-f]
                           who used which token, when, for which command (never values)
  where [NAME...] [--json] which folders, commands and MCP servers use each token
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
	if len(argv) == 0 && !a.atTerminal() {
		fmt.Fprint(a.Stdout, usage)
		return exitOK
	}
	if len(argv) == 0 {
		argv = []string{"_home"}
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
	case "_detect":
		err = a.cmdDetect(rest)
	case "_audit-copy":
		err = a.cmdAuditCopy(rest)
	case "_clipclear":
		err = a.cmdClipClear(rest)
	case "login":
		err = a.cmdLogin(rest)
	case "aws-profiles":
		err = a.cmdAWSProfiles(rest)
	case "sources":
		err = a.cmdSources(rest)
	case "providers":
		err = a.cmdProviders(rest)
	case "import":
		err = a.cmdImport(rest)
	case "convert":
		err = a.cmdConvert(rest)
	case "dotenv":
		err = a.cmdDotenv(rest)
	case "project":
		err = a.cmdProject(rest)
	case "seen":
		err = a.cmdSeen(rest)
	case "where":
		err = a.cmdWhere(rest)
	case "integrations":
		err = a.cmdIntegrations(rest)
	case "doctor":
		err = a.cmdDoctor(rest)
	case "commit-check":
		err = a.cmdCommitCheck(rest)
	case "completion":
		err = a.cmdCompletion(rest)
	case "_complete":
		a.cmdComplete(rest)
	case "_home":
		err = a.cmdHome()
	case "hacked":
		err = a.cmdHacked(rest)
	case "report":
		err = a.cmdReport(rest)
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
		if run := testCommands[cmd]; run != nil {
			err = run(a)
			break
		}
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

// testCommands is empty except in the end-to-end tests' build.
var testCommands map[string]func(*App) error

// Exit is a helper for main.
func Exit() { os.Exit(Main(os.Args[1:])) }
