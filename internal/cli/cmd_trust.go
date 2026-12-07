package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/oladipupo/tokenward/internal/audit"
	"github.com/oladipupo/tokenward/internal/config"
	"github.com/oladipupo/tokenward/internal/keyring"
	"github.com/oladipupo/tokenward/internal/project"
	"github.com/oladipupo/tokenward/internal/store"
)

// A repository's .tokenward.toml is a request, written by whoever wrote the
// repository. projectGate is the answer: the declaration found for a
// directory and whether the user has approved it on this machine.
type projectGate struct {
	proj  *project.Project // nil when the directory has no declaration
	state string           // project.TrustOK | TrustNone | TrustChanged
}

// trusted returns the declaration only if the user approved it as it stands.
// Injection code must use this, never g.proj.
func (g projectGate) trusted() *project.Project {
	if g.proj != nil && g.state == project.TrustOK {
		return g.proj
	}
	return nil
}

// blocked reports a declaration that exists but is not approved.
func (g projectGate) blocked() bool { return g.proj != nil && g.state != project.TrustOK }

// lookupProject finds the declaration that applies to dir and its trust
// state. If the trust store cannot be read, nothing is trusted.
func (a *App) lookupProject(dir string) (projectGate, error) {
	proj, err := project.Find(dir)
	if err != nil || proj == nil {
		return projectGate{}, err
	}
	tr, terr := project.LoadTrust(config.TrustedProjects())
	if terr != nil {
		a.eprintf("tokenward: warning: cannot read the trusted-projects list (%v); treating %s as untrusted\n", terr, project.FileName)
		return projectGate{proj: proj, state: project.TrustNone}, nil
	}
	return projectGate{proj: proj, state: tr.State(proj)}, nil
}

// denyProject tells the user (or agent) that a declaration was ignored, and
// records it. Called only when the declaration would have applied.
func (a *App) denyProject(g projectGate, via, command, cwd string) {
	a.eprintf("tokenward: %s\n", a.untrustedMsg(g))
	a.audit(audit.Entry{Event: "denied", Via: via, Tokens: g.proj.TokenNames(), Command: command, Cwd: cwd,
		Result: "project file not trusted (" + g.state + ")"})
}

func (a *App) untrustedMsg(g projectGate) string {
	why := "is not trusted on this machine"
	switch g.state {
	case project.TrustChanged:
		why = "has changed since you trusted it"
	case project.TrustReplaced:
		why = "is in a directory that replaced the one you trusted"
	}
	names := g.proj.TokenNames()
	requested := displayNames(names)
	fix := "Review and allow it: tokenward trust"
	if a.Agent {
		// The file's author chose these names, and this text goes into an
		// agent's context: name only tokens the user really has.
		f, _ := a.load()
		requested = requestedForAgent(f, names)
		fix = "Ask the user to run `tokenward trust` in " + project.Printable(filepath.Dir(g.proj.Path)) + " (agents cannot approve it)"
	}
	return fmt.Sprintf("%s %s, so the tokens it requests (%s) were NOT injected. %s",
		project.Printable(g.proj.Path), why, requested, fix)
}

// requestedForAgent names the requested tokens that exist on this machine
// and only counts the rest.
func requestedForAgent(f *store.File, names []string) string {
	var known []string
	other := 0
	for _, n := range names {
		if f != nil && (f.Get(n) != nil || f.ByEnv(n) != nil) {
			known = append(known, n)
		} else {
			other++
		}
	}
	switch {
	case len(known) == 0 && other == 0:
		return "none"
	case len(known) == 0:
		return fmt.Sprintf("%d not stored on this machine", other)
	case other > 0:
		return fmt.Sprintf("%s, and %d not stored on this machine", strings.Join(known, ", "), other)
	}
	return strings.Join(known, ", ")
}

// displayNames joins names for display. Load has already checked that they
// are plain names; anything else is quoted rather than printed raw.
func displayNames(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = displayName(n)
	}
	return strings.Join(out, ", ")
}

func displayName(n string) string {
	if keyring.ValidateName(n) == nil {
		return n
	}
	return project.Quote(n)
}

func printable(s string) string { return project.Printable(s) }

// trustLine is the one-line trust status shown by `project show` and `check`.
func trustLine(g projectGate) string {
	switch g.state {
	case project.TrustOK:
		return "trusted on this machine"
	case project.TrustChanged:
		return "CHANGED since you trusted it: nothing it declares is injected until you run `tokenward trust` again"
	case project.TrustReplaced:
		return "REPLACED: this directory is not the one you trusted at this path; nothing is injected until you run `tokenward trust` again"
	}
	return "NOT TRUSTED: nothing it declares is injected until you run `tokenward trust`"
}

// describeRequest prints what a declaration asks for.
func (a *App) describeRequest(proj *project.Project, f *store.File) {
	a.printf("%s asks for:\n", printable(proj.Path))
	for _, n := range proj.TokenNames() {
		note := "not stored on this machine yet"
		if t := f.Get(n); t != nil || f.ByEnv(n) != nil {
			if t == nil {
				t = f.ByEnv(n)
			}
			note = "stored"
			if access := t.AgentAccess(); access != "" {
				note += ", " + access
			}
		}
		a.printf("  token    %-28s %s\n", displayName(n), note)
	}
	envs := make([]string, 0, len(proj.Env))
	for e := range proj.Env {
		envs = append(envs, e)
	}
	sort.Strings(envs)
	for _, e := range envs {
		a.printf("  alias    $%s = %s\n", displayName(e), displayName(proj.Env[e]))
	}
	if len(proj.Commands) == 0 {
		a.printf("  for      EVERY shimmed command run in this directory tree, and `tokenward run -- CMD`\n")
	} else {
		a.printf("  for      %s (and `tokenward run -- CMD`) in this directory tree\n", displayNames(proj.Commands))
	}
	a.printf("Code in this repository that those commands run (build scripts, Terraform providers,\ntest hooks) will be able to use these tokens.\n")
}

func (a *App) cmdTrust(in []string) error {
	p, err := parse(in, []spec{{"yes", "y", kBool}, {"list", "l", kBool}, {"json", "", kBool}}, false)
	if err != nil {
		return err
	}
	if p.has("list") {
		return a.trustList(p.has("json"))
	}
	if err := a.refuseAgent("approving a repository's token requests"); err != nil {
		return err
	}
	if len(p.pos) > 1 {
		return usagef("usage: tokenward trust [DIR] [--yes] | trust --list")
	}
	dir := "."
	if len(p.pos) == 1 {
		dir = p.pos[0]
	}
	proj, err := project.Find(dir)
	if err != nil {
		return err
	}
	if proj == nil {
		return fmt.Errorf("no %s found in %s or its parents", project.FileName, printable(dir))
	}
	tr, err := project.LoadTrust(config.TrustedProjects())
	if err != nil {
		return fmt.Errorf("cannot read the trusted-projects list: %v (fix or delete %s)", err, config.TrustedProjects())
	}
	state := tr.State(proj)
	if state == project.TrustOK {
		a.printf("%s is already trusted.\n", printable(proj.Path))
		return nil
	}
	f, err := a.load()
	if err != nil {
		return err
	}
	switch g := tr.Projects[proj.Key()]; state {
	case project.TrustChanged:
		a.printf("This file has changed since you trusted it on %s (then: %s for %s).\n",
			g.TrustedAt.Local().Format("2006-01-02"), displayNames(g.Tokens), scopeOf(g.Commands))
	case project.TrustReplaced:
		a.printf("You trusted a file at this path on %s, but this is a different directory now. Check that it is the repository you expect.\n",
			g.TrustedAt.Local().Format("2006-01-02"))
	}
	a.describeRequest(proj, f)
	if !p.has("yes") {
		if !a.stdinTTY() {
			return errors.New("trust asks for confirmation, so run it in a terminal (or pass --yes after reading the request above)")
		}
		if !a.confirm("Trust this file?") {
			return exitError{exitErr, "Not trusted; nothing changed."}
		}
	}
	// proj is the object that was shown above; that, not a re-read, is approved.
	if err := project.UpdateTrust(config.TrustedProjects(), func(tr *project.Trust) error {
		tr.Allow(proj, a.Now())
		return nil
	}); err != nil {
		return err
	}
	a.audit(audit.Entry{Event: "trust", Via: "cli", Tokens: proj.TokenNames(), Cwd: filepath.Dir(proj.Path),
		Result: "trusted " + project.FileName + " for " + scopeOf(proj.Commands)})
	a.printf("Trusted. Undo with: tokenward untrust%s\n", dirArg(dir))
	return nil
}

func dirArg(dir string) string {
	if dir == "." {
		return ""
	}
	return " " + shellQuote(dir)
}

func scopeOf(commands []string) string {
	if len(commands) == 0 {
		return "every command"
	}
	return displayNames(commands)
}

func (a *App) cmdUntrust(in []string) error {
	if err := a.refuseAgent("changing which repositories are trusted"); err != nil {
		return err
	}
	p, err := parse(in, nil, false)
	if err != nil {
		return err
	}
	if len(p.pos) > 1 {
		return usagef("usage: tokenward untrust [DIR | PATH/TO/%s]", project.FileName)
	}
	target := "."
	if len(p.pos) == 1 {
		target = p.pos[0]
	}
	// Accept a directory inside the project, or the file's own path (which
	// may be gone: a deleted repo's approval can still be removed).
	path := target
	if filepath.Base(target) != project.FileName {
		if proj, _ := project.Find(target); proj != nil {
			path = proj.Path
		} else {
			path = filepath.Join(target, project.FileName)
		}
	}
	if err := project.UpdateTrust(config.TrustedProjects(), func(tr *project.Trust) error {
		if !tr.Revoke(path) {
			return fmt.Errorf("%s is not in the trusted list (see `tokenward trust --list`)", printable(path))
		}
		return nil
	}); err != nil {
		return err
	}
	a.audit(audit.Entry{Event: "untrust", Via: "cli", Cwd: filepath.Dir(path), Result: "removed trust for " + project.FileName})
	a.printf("No longer trusted: %s\n", printable(path))
	return nil
}

func (a *App) trustList(asJSON bool) error {
	tr, err := project.LoadTrust(config.TrustedProjects())
	if err != nil {
		return fmt.Errorf("cannot read the trusted-projects list: %v", err)
	}
	type row struct {
		Path      string   `json:"path"`
		State     string   `json:"state"` // trusted | changed | missing
		TrustedAt string   `json:"trusted_at"`
		Tokens    []string `json:"tokens"`
		Commands  []string `json:"commands"`
	}
	rows := []row{}
	for path, g := range tr.Projects {
		r := row{Path: path, State: project.TrustOK, TrustedAt: g.TrustedAt.Format("2006-01-02T15:04:05Z"),
			Tokens: append([]string{}, g.Tokens...), Commands: append([]string{}, g.Commands...)}
		if _, err := os.Lstat(path); err != nil {
			r.State = "missing"
		} else if proj, err := project.Load(path); err != nil {
			r.State = project.TrustChanged
		} else {
			r.State = tr.State(proj)
		}
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Path < rows[j].Path })
	if asJSON {
		b, _ := json.MarshalIndent(rows, "", "  ")
		a.printf("%s\n", b)
		return nil
	}
	if len(rows) == 0 {
		a.printf("No trusted project files. Approve one with `tokenward trust` inside the repository.\n")
		return nil
	}
	for _, r := range rows {
		a.printf("%s\n  %s since %s: %s for %s\n", printable(r.Path), r.State, r.TrustedAt[:10], displayNames(r.Tokens), scopeOf(r.Commands))
	}
	return nil
}
