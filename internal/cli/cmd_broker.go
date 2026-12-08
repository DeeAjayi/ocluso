package cli

import (
	"context"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/DeeAjayi/ocluso/internal/broker"
	"github.com/DeeAjayi/ocluso/internal/config"
)

// cmdBroker is the Phase-1 credential broker (see docs/BROKER.md): a daemon
// that holds values and performs HTTP requests on a caller's behalf, pinned to
// a per-token host allowlist, so the value never enters the caller's process.
// Human-only on the command line; agents talk to the socket directly.
func (a *App) cmdBroker(in []string) error {
	if err := a.refuseAgent("broker"); err != nil {
		return err
	}
	if len(in) == 0 {
		return usagef("broker serve | broker http TOKEN HOST")
	}
	sub, rest := in[0], in[1:]
	switch sub {
	case "serve":
		return a.brokerServe(rest)
	case "http":
		return a.brokerHTTP(rest)
	default:
		return usagef("broker: unknown subcommand %q (try: serve, http)", sub)
	}
}

func brokerSocket() string     { return filepath.Join(config.Dir(), "broker.sock") }
func brokerPolicyFile() string { return filepath.Join(config.Dir(), "broker.json") }

func (a *App) brokerServe(in []string) error {
	path := brokerSocket()
	for i := 0; i < len(in); i++ {
		if in[i] == "--socket" && i+1 < len(in) {
			path, i = in[i+1], i+1
			continue
		}
		return usagef("broker serve [--socket PATH]")
	}
	kr, err := a.keyring()
	if err != nil {
		return err
	}
	pol, err := broker.Load(brokerPolicyFile())
	if err != nil {
		return err
	}
	d := broker.New(kr, pol, os.Getuid())
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() { <-ctx.Done(); d.Close() }()
	a.eprintf("broker listening at %s (%d token(s) in policy)\n", path, len(pol.Tokens))
	return d.Serve(path)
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
