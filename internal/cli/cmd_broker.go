package cli

import (
	"context"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/DeeAjayi/ocluso/internal/broker"
	"github.com/DeeAjayi/ocluso/internal/config"
	"github.com/DeeAjayi/ocluso/internal/keyring"
)

// cmdBroker is the credential broker (see docs/BROKER.md): a daemon that holds
// values and performs HTTP requests on a caller's behalf, pinned to a
// per-token host allowlist, so the value never enters the caller's process.
//
//   - serve runs the daemon. Phase 1 uses the login keychain (same user);
//     Phase 2 passes --keychain and --owner so it runs as a separate user.
//   - install/uninstall/migrate print reviewable scripts for the Phase-2
//     setup. ocluso never performs the privileged steps itself: creating a
//     user, a keychain and a LaunchDaemon are changes the person makes.
//
// Human-only on the command line; agents talk to the socket directly.
func (a *App) cmdBroker(in []string) error {
	if err := a.refuseAgent("broker"); err != nil {
		return err
	}
	if len(in) == 0 {
		return usagef("broker serve | http TOKEN HOST | install | uninstall | migrate")
	}
	sub, rest := in[0], in[1:]
	switch sub {
	case "serve":
		return a.brokerServe(rest)
	case "http":
		return a.brokerHTTP(rest)
	case "git":
		return a.brokerGit(rest)
	case "install", "uninstall", "migrate":
		return a.brokerInstall(sub, rest)
	default:
		return usagef("broker: unknown subcommand %q (serve, http, git, install, uninstall, migrate)", sub)
	}
}

func brokerSocket() string     { return filepath.Join(config.Dir(), "broker.sock") }
func brokerPolicyFile() string { return filepath.Join(config.Dir(), "broker.json") }

func (a *App) brokerServe(in []string) error {
	path := brokerSocket()
	owner := os.Getuid()
	var keychain, pwFile string
	for i := 0; i < len(in); i++ {
		switch in[i] {
		case "--socket":
			if i++; i >= len(in) {
				return usagef("--socket needs a path")
			}
			path = in[i]
		case "--owner":
			if i++; i >= len(in) {
				return usagef("--owner needs a uid")
			}
			n, err := strconv.Atoi(in[i])
			if err != nil {
				return usagef("--owner: %q is not a uid", in[i])
			}
			owner = n
		case "--keychain":
			if i++; i >= len(in) {
				return usagef("--keychain needs a path")
			}
			keychain = in[i]
		case "--keychain-password-file":
			if i++; i >= len(in) {
				return usagef("--keychain-password-file needs a path")
			}
			pwFile = in[i]
		default:
			return usagef("broker serve [--socket PATH] [--owner UID] [--keychain PATH --keychain-password-file PATH]")
		}
	}

	kr, err := a.brokerKeyring(keychain, pwFile)
	if err != nil {
		return err
	}
	pol, err := broker.Load(brokerPolicyFile())
	if err != nil {
		return err
	}
	d := broker.New(kr, pol, owner)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() { <-ctx.Done(); d.Close() }()
	a.eprintf("broker listening at %s (owner uid %d, %d token(s) in policy)\n", path, owner, len(pol.Tokens))
	return d.Serve(path)
}

// brokerKeyring is the dedicated daemon keychain when --keychain is given
// (Phase 2), else the user's normal store (Phase 1, same user).
func (a *App) brokerKeyring(keychain, pwFile string) (keyring.Backend, error) {
	if keychain == "" {
		return a.keyring()
	}
	pw, err := os.ReadFile(pwFile)
	if err != nil {
		return nil, err
	}
	return keyring.OpenDaemonKeychain(config.KeychainService(), keychain, strings.TrimSpace(string(pw)))
}

func (a *App) brokerHTTP(in []string) error {
	if len(in) != 2 {
		return usagef("broker http TOKEN HOST")
	}
	rep, sess, err := broker.Open(brokerSocket(), broker.Request{Op: "http", Token: in[0], Host: in[1]})
	if err != nil {
		return err
	}
	defer sess.Close()
	// The stand-in is a random placeholder, not the key: safe to print.
	a.printf("base_url  %s\nheader    %s\nscheme    %s\nstand-in  %s\n", rep.BaseURL, rep.Header, rep.Scheme, rep.StandIn)
	a.eprintf("gateway open for %s -> %s; Ctrl-C to close\n", in[0], in[1])
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	return nil
}

func (a *App) brokerGit(in []string) error {
	if len(in) != 2 {
		return usagef("broker git TOKEN HOST")
	}
	rep, sess, err := broker.Open(brokerSocket(), broker.Request{Op: "git", Token: in[0], Host: in[1]})
	if err != nil {
		return err
	}
	defer sess.Close()
	// Run git so the credential is attached by the broker, never seen by git:
	a.printf("git -c url.%s.insteadOf=https://%s/ <command>\n", rep.BaseURL, in[1])
	a.eprintf("git gateway open for %s -> %s; Ctrl-C to close\n", in[0], in[1])
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	return nil
}

func (a *App) brokerInstall(sub string, in []string) error {
	user := "_ocluso"
	for i := 0; i < len(in); i++ {
		if in[i] == "--user" && i+1 < len(in) {
			user, i = in[i+1], i+1
			continue
		}
		return usagef("broker %s [--user NAME]", sub)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	plan := broker.DefaultPlan(user, os.Getuid(), exe)
	switch sub {
	case "install":
		a.eprintf("# Review this, then run it with sudo. ocluso does not run it for you.\n# It creates the %s account, a dedicated keychain, and a LaunchDaemon.\n", user)
		a.printf("%s", plan.Script())
	case "uninstall":
		a.printf("%s", plan.UninstallScript())
	case "migrate":
		a.printf("%s", plan.MigrateScript())
	}
	return nil
}
