package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/DeeAjayi/ocluso/internal/audit"
	"github.com/DeeAjayi/ocluso/internal/config"
	"github.com/DeeAjayi/ocluso/internal/rcscan"
	"github.com/DeeAjayi/ocluso/internal/setup"
	"github.com/DeeAjayi/ocluso/internal/store"
)

// usualCommands are the programs that read a variable by themselves.
var usualCommands = map[string][]string{
	"GITHUB_TOKEN": {"gh", "tofu", "terraform", "terragrunt"}, "GH_TOKEN": {"gh"},
	"GITLAB_TOKEN": {"glab", "tofu", "terraform", "terragrunt"},
	"NPM_TOKEN":    {"npm", "npx", "pnpm", "pnpx", "yarn", "bun", "bunx"}, "NODE_AUTH_TOKEN": {"npm", "npx", "pnpm", "pnpx", "yarn", "bun", "bunx"},
	"AWS_ACCESS_KEY_ID": {"aws", "tofu", "terraform", "terragrunt"}, "AWS_SECRET_ACCESS_KEY": {"aws", "tofu", "terraform", "terragrunt"}, "AWS_SESSION_TOKEN": {"aws", "tofu", "terraform", "terragrunt"},
	"CLOUDFLARE_API_TOKEN": {"wrangler", "tofu", "terraform", "terragrunt"},
	"DIGITALOCEAN_TOKEN":   {"tofu", "terraform", "terragrunt"}, "DIGITALOCEAN_ACCESS_TOKEN": {"doctl"},
	"HEROKU_API_KEY": {"heroku"}, "VERCEL_TOKEN": {"vercel"}, "NETLIFY_AUTH_TOKEN": {"netlify"},
	"SUPABASE_ACCESS_TOKEN": {"supabase"}, "PULUMI_ACCESS_TOKEN": {"pulumi"}, "STRIPE_API_KEY": {"stripe"},
	"SENTRY_AUTH_TOKEN": {"sentry-cli"}, "SNYK_TOKEN": {"snyk"}, "NEON_API_KEY": {"neonctl"},
	"HF_TOKEN": {"hf", "huggingface-cli"}, "FLY_API_TOKEN": {"fly", "flyctl"}, "VAULT_TOKEN": {"vault"},
}

type startKey struct {
	rcscan.Finding
	token    string // existing token with this value
	commands []string
	asked    bool // the user said how they will use it
	skip     string
}

// cmdStart is the whole setup behind one question: the keys in shell files,
// in this folder's .env and in MCP settings are stored, the shell and agents
// are connected, the keys are checked and taken out of the files. Running it
// again does only what is left.
func (a *App) cmdStart(in []string) error {
	if err := a.refuseAgent("first-time setup"); err != nil {
		return err
	}
	p, err := parse(in, []spec{{"yes", "y", kBool}, {"dry-run", "n", kBool}, {"no-check", "", kBool}, {"json", "", kBool}}, false)
	if err != nil {
		return err
	}
	if p.has("json") && !p.has("dry-run") {
		return usagef("start --json only previews: add --dry-run")
	}
	ask := !p.has("yes") && !p.has("dry-run")
	if ask && !a.stdinTTY() {
		return errors.New("start asks a few questions, so run it in a terminal (or preview with --dry-run and run with --yes)")
	}
	f, err := a.load()
	if err != nil {
		return err
	}
	st := &cleanupPlan{}
	stored, err := a.storedValues(f, st, nil)
	if err != nil {
		return err
	}
	ks := a.findStartKeys(f, stored)
	out := a.Stdout
	if p.has("json") {
		a.Stdout = io.Discard // the same plan, told as JSON below
	}
	if len(ks) == 0 {
		a.printf("No keys in your shell files.\n")
	} else {
		a.printf("Keys in your shell files:\n\n")
	}
	envPlan, notMoved := a.planStartEnv()
	mcpMove, mcpLeft := a.planStartMCP(f)
	mcpCount := len(mcpMove)
	notMoved = append(notMoved, mcpLeft...)
	if dir, ok := startDir(); ok {
		notMoved = append(notMoved, a.configKeys(f, dir)...)
	}
	for _, k := range looseKeys(config.Home()) {
		notMoved = append(notMoved, fmt.Sprintf("a key in %s:%d, inside a function, alias or command", tilde(k.file), k.line))
	}
	if ask {
		a.askUnlinked(ks)
	}
	newKeys, linked, left := 0, 0, 0
	answered := map[string]*startKey{}
	for _, k := range ks {
		where := fmt.Sprintf("%s:%d", tilde(k.File), k.Line)
		if prev := answered[k.Name]; prev != nil && k.skip == "" { // the same key in two files: both move, or neither
			k.skip = prev.skip
		}
		if k.skip == "" && len(k.commands) == 0 && !k.asked {
			k.skip = "no program is linked to it"
		}
		answered[k.Name] = k
		if k.skip != "" {
			left++
			a.printf("  %-24s %-16s left alone: %s\n", k.Name, where, k.skip)
			continue
		}
		if len(k.commands) > 0 {
			a.printf("  %-24s %-16s for %s\n", k.Name, where, strings.Join(k.commands, ", "))
		}
		linked++
		if k.token == "" {
			newKeys++
		}
	}
	o, err := a.setupOptions(p)
	if err != nil {
		return err
	}
	changes, skipped, err := a.planStartSetup(&o)
	if err != nil {
		return err
	}
	notMoved = append(notMoved, skipped...)
	envKeys := 0
	if envPlan != nil {
		envKeys, _ = envPlan.todo()
		a.printf("\nKeys in this folder:\n\n")
		for _, cf := range envPlan.Files {
			for _, c := range cf.Changes {
				if c.Action == "store" || c.Action == "reuse" {
					a.printf("  %-24s %s\n", c.Var, shown(cf.File))
				}
			}
		}
	}
	if mcpCount > 0 {
		a.printf("\nKeys in MCP settings:\n\n")
		for _, m := range mcpMove {
			a.printf("  %-24s %s\n", printable(m.srv.Name), printable(tilde(m.file)))
		}
	}
	defer func() {
		if len(notMoved) > 0 {
			a.printf("\nLeft for you to look at:\n  %s\n", strings.Join(notMoved, "\n  "))
		}
		if dir, ok := startDir(); ok && !p.has("json") && !a.repoNeeds(dir) {
			if f, err := a.load(); err == nil {
				a.printMissing(f, dir)
			}
		}
	}()
	if p.has("json") {
		return startJSON(out, ks, changes, envPlan, mcpMove, notMoved)
	}
	if newKeys+linked+len(changes)+envKeys+mcpCount == 0 {
		if left > 0 {
			a.printf("\nNothing to change. The keys above stay in your shell files.\n")
		} else {
			a.printf("Everything is set up already. Your keys: ocluso list\n")
		}
		return nil
	}
	a.printf("\nOcluso will:\n")
	if newKeys > 0 {
		kr, err := a.keyring()
		if err != nil {
			return err
		}
		a.printf("  - store %s in %s\n", plural(newKeys, "key"), kr.Description())
	}
	if len(changes) > 0 {
		a.printf("  - connect %s (%s; undo with `ocluso teardown`)\n", strings.Join(a.wantedNames(o), ", "), plural(len(changes), "file"))
	}
	if newKeys > 0 && !p.has("no-check") {
		a.printf("  - ask each key's provider whether it works and when it expires\n")
	}
	if linked > 0 {
		a.printf("  - take %s out of your shell files. Only the linked commands get them from then on;\n    other scripts that read them need `ocluso run`\n", plural(linked, "line"))
	}
	if envKeys > 0 {
		a.printf("  - store this folder's %s, and leave ocluso://NAME in the .env\n", plural(envKeys, "key"))
		if envPlan.Shim != "" && envPlan.refs {
			a.printf("  - let `%s` get them by itself, only in folders you approved\n", envPlan.Shim)
		}
	}
	if mcpCount > 0 {
		a.printf("  - start %s through ocluso, with the keys out of the settings (quit those apps first)\n", plural(mcpCount, "MCP server"))
	}
	if p.has("dry-run") {
		a.printf("\nDry run: nothing was changed.\n")
		return nil
	}
	if ask && !a.confirm("\nGo ahead?") {
		return errors.New("aborted; nothing changed")
	}

	// Store first, then connect, and only then touch the files.
	var names, moved []string
	mcpDone := 0
	for _, k := range ks {
		if k.skip != "" || contains(names, k.Name) {
			continue
		}
		moved = append(moved, k.Name)
		if k.token == "" {
			t := &store.Token{Name: k.Name, Env: []string{k.Name}, Commands: k.commands, CreatedAt: a.Now().UTC()}
			if _, _, err := a.storeNewToken(t, k.Value, "", true, "start"); err != nil {
				return fmt.Errorf("%s: %w (your shell files were not changed)", k.Name, err)
			}
			names = append(names, k.Name)
			continue
		}
		if err := a.update(func(f *store.File) error {
			if t := f.Get(k.token); t != nil {
				for _, c := range k.commands {
					if !contains(t.Commands, c) {
						t.Commands = append(t.Commands, c)
					}
				}
				a.syncShims(f)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	a.kr = nil // reopen: it was built before these tokens existed
	if len(changes) > 0 {
		if err := setup.Apply(o, changes, true); err != nil {
			return fmt.Errorf("%w (your keys are stored; your shell files still have them)", err)
		}
		a.audit(audit.Entry{Event: "setup", Via: "cli", Result: plural(len(changes), "file") + " changed"})
	}
	if err := a.startClean(ks); err != nil {
		a.eprintf("ocluso: warning: %v\n", err)
	}
	// The parts below stand on their own: one failing stops nothing else.
	if envPlan != nil {
		a.kr = nil
		if err := a.applyConvert(envPlan); err != nil {
			a.eprintf("ocluso: warning: %v\n", err)
		}
		for _, cf := range envPlan.Files {
			for _, n := range cf.notes {
				a.printf("%s: %s\n", shown(cf.File), n)
			}
			for _, c := range cf.Changes {
				if cf.Done && c.Action == "store" && c.Token != "" && !contains(names, c.Token) {
					names = append(names, c.Token)
				}
			}
		}
	}
	if mcpCount > 0 {
		a.kr = nil
		n, err := a.moveStartMCP(mcpMove)
		if err != nil {
			a.eprintf("ocluso: warning: %v\n", err)
		}
		mcpDone = n
	}
	a.kr = nil
	if len(names) > 0 && !p.has("no-check") {
		if _, err := a.runChecks(names, false, true); err != nil {
			a.eprintf("ocluso: warning: %v\n", err)
		}
	}
	if f, err = a.load(); err != nil {
		return err
	}
	a.printStarted(f, envPlan)
	if mcpDone > 0 {
		a.printf("\n%s now started through ocluso. Open those apps again; they may ask you to approve the change.\n", plural(mcpDone, "MCP server"))
	}
	a.printf("\nDone. New terminals are ready")
	if line := refreshLine(moved); line != "" && (len(changes) > 0 || len(moved) > 0) {
		a.printf("; for this one, paste:\n\n  %s\n\n", line)
	} else {
		a.printf(".\n")
	}
	for n, k := range answered {
		if k.skip == "" && len(k.commands) == 0 && n != "" {
			a.printf("  %s: ocluso run -t %s -- COMMAND\n", k.Name, firstNonEmpty(k.token, k.Name))
		}
	}
	if envPlan != nil {
		a.printStart(envPlan)
		a.printf("\n")
	}
	if len(names)+len(moved)+mcpDone > 0 {
		a.printf("These keys were in plain text. When you have a minute, replace each one: ocluso rotate NAME --check\n")
	}
	a.startHints()
	return nil
}

// otherShell names the shell a startup file belongs to if it isn't the
// user's: ocluso only connects the shell in $SHELL.
func otherShell(file string) string {
	base := filepath.Base(file)
	mine := firstNonEmpty(filepath.Base(os.Getenv("SHELL")), "zsh")
	switch {
	case base == ".zshenv":
		return "scripts may rely on .zshenv"
	case strings.HasSuffix(base, ".env") || strings.HasPrefix(base, ".env"):
		return "other programs may read this .env file"
	case strings.HasPrefix(base, ".z") && mine != "zsh", (strings.HasPrefix(base, ".bash") || base == ".profile") && mine != "bash", base == "config.fish":
		return "your shell is " + mine + ", and this file is for another one"
	}
	return ""
}

// findStartKeys decides what can safely be moved. Anything unclear stays: a
// key stored from the wrong line would be used everywhere.
func (a *App) findStartKeys(f *store.File, stored map[string]string) []*startKey {
	var out []*startKey
	kr, _ := a.keyring()
	files := rcscan.Files(config.Home())
	for _, x := range rcscan.Scan(config.Home()) {
		k := &startKey{Finding: x}
		out = append(out, k)
		for n, v := range stored {
			if x.Value != "" && v == x.Value && (k.token == "" || n == x.Name) {
				k.token = n
			}
		}
		t := f.Get(k.token)
		for _, c := range usualCommands[x.Name] {
			if _, err := exec.LookPath(c); err == nil {
				k.commands = append(k.commands, c)
			}
		}
		if t != nil {
			for _, c := range t.Commands {
				if !contains(k.commands, c) {
					k.commands = append(k.commands, c)
				}
			}
		}
		file, link := neededBy(x.Name)
		for _, c := range link {
			if !contains(k.commands, c) {
				k.commands = append(k.commands, c)
			}
		}
		nt := &store.Token{Name: x.Name, Env: []string{x.Name}, Commands: k.commands}
		if t != nil {
			c := *t
			c.Commands = k.commands
			nt = &c
		}
		retired, at := f.Retired(x.Value)
		ok, why := rcscan.CanRemove(x, files)
		switch other := otherShell(x.File); {
		case !ok:
			k.skip = why
		case other != "":
			k.skip = other
		case file != "":
			k.skip = printable(tilde(file)) + " takes it from your environment"
		case t == nil && f.Get(x.Name) == nil && kr != nil && orphan(kr, x.Name, x.Value):
			k.skip = "your keychain already holds another value called " + x.Name + " that ocluso has no record of"
		case rcscan.InBlock(x):
			k.skip = "it is set inside a function or condition"
		case validateValue(x.Value) != nil || strings.ContainsAny(x.Value, " \t$\\'\"`;&|<>()"):
			k.skip = "its value uses shell syntax; add it with: ocluso add " + x.Name
		case t != nil && !contains(t.AllNames(), x.Name):
			k.skip = fmt.Sprintf("the same key is stored as %s; to use this name too: ocluso map %s %s", t.Name, t.Name, x.Name)
		case t == nil && retired != nil:
			k.skip = "an old value of " + retired.Name + ", replaced on " + at.Local().Format("2 Jan 2006")
		case t == nil && f.Get(x.Name) != nil && f.Get(x.Name).From != "":
			k.skip = fmt.Sprintf("ocluso already reads %s from %s; remove this line with: ocluso cleanup %s:%d", x.Name, storeLabel(f.Get(x.Name).Store), tilde(x.File), x.Line)
		case t == nil && f.Get(x.Name) != nil:
			k.skip = "ocluso has a different value for it"
		case f.Conflict(nt) != nil:
			k.skip = f.Conflict(nt).Error()
		}
	}
	// AWS keys work as a set: all of them move, or none.
	aws, partial := map[string]bool{}, false
	for _, k := range out {
		if strings.HasPrefix(k.Name, "AWS_") {
			aws[k.Name] = true
			partial = partial || k.skip != ""
		}
	}
	if len(aws) > 0 && (partial || !aws["AWS_ACCESS_KEY_ID"] || !aws["AWS_SECRET_ACCESS_KEY"]) {
		for _, k := range out {
			if strings.HasPrefix(k.Name, "AWS_") && k.skip == "" {
				k.skip = "the rest of this AWS key can't be moved with it"
			}
		}
	}
	return out
}

// askUnlinked asks once about all the keys no known program reads by itself.
func (a *App) askUnlinked(ks []*startKey) {
	var open []*startKey
	var names []string
	for _, k := range ks {
		if k.skip == "" && len(k.commands) == 0 {
			open = append(open, k)
			if !contains(names, k.Name) {
				names = append(names, k.Name)
			}
		}
	}
	if len(open) == 0 {
		return
	}
	a.printf("  Which commands need %s, for example python3, node?\n    r = none, I'll use `ocluso run`   Enter = leave it where it is: ", strings.Join(names, " and "))
	cmds, run := a.askCommands()
	for _, k := range open {
		k.commands, k.asked = append([]string{}, cmds...), run
	}
}

// askCommands reads program names from the terminal. run means the user will
// use `ocluso run`; neither means leave the key alone.
func (a *App) askCommands() (out []string, run bool) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, false
	}
	defer tty.Close()
	in := bufio.NewReader(tty)
	for {
		line, err := in.ReadString('\n')
		if strings.TrimSpace(line) == "r" && len(out) == 0 {
			return nil, true
		}
		var bad []string
		for _, c := range strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(", \t\r\n", r) }) {
			if _, e := exec.LookPath(c); e != nil || !store.ValidCommandName(c) {
				bad = append(bad, c)
			} else if !contains(out, c) {
				out = append(out, c)
			}
		}
		if len(bad) == 0 || err != nil {
			return out, false
		}
		fmt.Fprintf(tty, "    Not found: %s. Type it again, or Enter to go on without: ", printable(strings.Join(bad, ", ")))
	}
}

// startClean takes the linked keys out of the shell files.
func (a *App) startClean(ks []*startKey) error {
	var refs []string
	for _, k := range ks {
		if k.skip == "" && (len(k.commands) > 0 || k.asked) {
			refs = append(refs, fmt.Sprintf("%s:%d", k.File, k.Line))
		}
	}
	if len(refs) == 0 {
		return nil
	}
	f, err := a.load()
	if err != nil {
		return err
	}
	stored, err := a.storedValues(f, &cleanupPlan{}, nil) // read back: proves each value is safely stored
	if err != nil {
		return err
	}
	// Setup may have added lines, so find each key again by name and value.
	byKey := map[string]bool{}
	for _, k := range ks {
		if k.skip == "" && (len(k.commands) > 0 || k.asked) {
			byKey[k.File+"\x00"+k.Name+"\x00"+k.Value] = true
		}
	}
	refs = nil
	for _, x := range rcscan.Scan(config.Home()) {
		if byKey[x.File+"\x00"+x.Name+"\x00"+x.Value] {
			refs = append(refs, fmt.Sprintf("%s:%d", x.File, x.Line))
		}
	}
	if len(refs) == 0 {
		return nil
	}
	lines, err := planRC(f, stored, refs)
	if err != nil {
		return err
	}
	for _, l := range lines {
		if l.Action != "remove" {
			a.printf("Left in %s:%d: %s (%s)\n", tilde(l.File), l.Line, l.Name, l.Reason)
		}
	}
	_, err = a.removeRC(lines)
	_, err2 := rcscan.ScrubBackups(config.BackupDir(), config.Home(), stored, false)
	return errors.Join(err, err2)
}

// startHints points at other plain-text copies, without changing anything.
func (a *App) startHints() {
	a.printf("Has an AI agent already seen these keys? ocluso seen\n")
	if f, err := a.load(); err == nil {
		if stored, err := a.storedValues(f, &cleanupPlan{}, nil); err == nil {
			if hits, _ := rcscan.ScanHistory(rcscan.HistoryFiles(config.Home()), stored); len(hits) > 0 {
				a.printf("Your shell history also holds some of these keys: ocluso cleanup\n")
			}
		}
	}
}
