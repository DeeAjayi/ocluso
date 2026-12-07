package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/DeeAjayi/ocluso/internal/audit"
	"github.com/DeeAjayi/ocluso/internal/commitcheck"
	"github.com/DeeAjayi/ocluso/internal/config"
	"github.com/DeeAjayi/ocluso/internal/keyring"
	"github.com/DeeAjayi/ocluso/internal/rcscan"
	"github.com/DeeAjayi/ocluso/internal/redact"
	"github.com/DeeAjayi/ocluso/internal/store"
)

// exitNotChecked is for a check that could not run. The git hook lets the
// commit through then: only exitErr (a key was found) stops it.
const exitNotChecked = 2

// quietWait is how long the hook waits for the keychain. It answers within
// milliseconds unless it is locked and asks for a password.
const quietWait = 10 * time.Second

// cmdCommitCheck stops a commit that contains a key.
func (a *App) cmdCommitCheck(in []string) error {
	p, err := parse(in, []spec{{"install", "", kBool}, {"remove", "", kBool}, {"json", "", kBool}, {"quiet", "q", kBool}}, false)
	if err != nil {
		return err
	}
	if len(p.pos) > 0 || p.has("install") && p.has("remove") {
		return usagef("usage: ocluso commit-check [--install | --remove] [--json] [--quiet]")
	}
	git, err := commitcheck.FindGit(config.ShimDir())
	if p.has("install") || p.has("remove") {
		if rerr := a.refuseAgent("changing this repository's git hook"); rerr != nil {
			return rerr
		}
		if err != nil {
			return err
		}
		return a.commitHook(git, p.has("install"), p.has("json"))
	}
	if err != nil {
		return notChecked(err)
	}

	f, err := a.load()
	var skipped []string
	if err != nil { // still look for provider formats
		skipped = append(skipped, "your stored keys: "+err.Error())
		f = &store.File{}
	}
	secrets, names, unread := a.quietSecrets(f, p.has("quiet"))
	skipped = append(skipped, unread...)
	finder := commitcheck.NewFinder(secrets)
	scan, partial, err := git.Staged(finder, func(v string) string {
		if t, _ := f.Retired(v); t != nil {
			return t.Name
		}
		return ""
	})
	if err != nil {
		return notChecked(errors.New(printable(finder.Mask(err.Error()))))
	}
	if partial {
		skipped = append(skipped, "binary files (git could not compare one of them, probably because of its size)")
	}
	tokens := map[string]bool{}
	var at []string
	for i := range scan.Hits {
		h := &scan.Hits[i]
		h.File = finder.Mask(h.File) // a key can be in the name, too
		at = append(at, hitPlace(*h)+" "+what(*h))
		if h.Token != "" {
			tokens[h.Token] = true
		}
	}
	if len(scan.Hits) > 0 {
		a.audit(audit.Entry{Event: "denied", Via: "commit-check", Tokens: keys(tokens), Command: "commit", Result: "key in a commit: " + shorten(at, 3)})
	}
	if p.has("json") {
		err = json.NewEncoder(a.Stdout).Encode(map[string]any{"ok": len(scan.Hits) == 0, "hits": append([]commitcheck.Hit{}, scan.Hits...),
			"allowed": scan.Allowed, "searched": append([]string{}, names...), "skipped": append([]string{}, skipped...)})
		if err == nil && len(scan.Hits) > 0 {
			err = exitError{exitErr, ""}
		}
		return err
	}
	for _, s := range skipped {
		a.eprintf("ocluso: not checked: %s\n", printable(finder.Mask(s)))
	}
	if scan.Allowed > 0 && (len(scan.Hits) > 0 || !p.has("quiet")) {
		a.eprintf("ocluso: %s marked %s let through\n", plural(scan.Allowed, "line"), commitcheck.AllowMark)
	}
	if len(scan.Hits) == 0 {
		if !p.has("quiet") {
			a.printf("No keys in the staged changes.\n")
		}
		return nil
	}
	a.printHits(scan.Hits)
	return exitError{exitErr, ""}
}

func notChecked(err error) error {
	return exitError{exitNotChecked, "ocluso: the staged changes were not checked for keys: " + err.Error()}
}

const showHits = 20

func (a *App) printHits(hits []commitcheck.Hit) {
	found := map[string]bool{}
	wide := 0
	for i, h := range hits {
		found[what(h)] = true
		if i < showHits {
			wide = min(max(wide, len(hitPlace(h))), 50)
		}
	}
	a.eprintf("ocluso: stopped. A key is about to be committed:\n\n")
	for i, h := range hits {
		if i == showHits {
			a.eprintf("  and %s more\n", plural(len(hits)-i, "place"))
			break
		}
		a.eprintf("  %-*s  %s\n", wide, hitPlace(h), what(h))
	}
	a.eprintf("\nTake it out of the file, run git add again, then commit. Programs can get the key with: ocluso run -t NAME -- COMMAND\n")
	if a.Agent {
		a.eprintf("Do not work around this check. If it is not a real key, ask the user.\n")
		return
	}
	a.eprintf("Not a real key? Put %s in a comment on that line. No room for a comment: git commit --no-verify\n", commitcheck.AllowMark)
}

func hitPlace(h commitcheck.Hit) string {
	if h.Line == 0 {
		return printable(h.File)
	}
	return fmt.Sprintf("%s:%d", printable(h.File), h.Line)
}

func what(h commitcheck.Hit) string {
	switch {
	case h.Old:
		return "an old value of " + h.Token
	case h.Token != "":
		return h.Token
	}
	return h.Kind
}

// shorten joins the first n items and counts the rest.
func shorten(l []string, n int) string {
	if len(l) <= n {
		return strings.Join(l, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(l[:n], ", "), len(l)-n)
}

// quietSecrets reads the stored values worth searching for, from stores that
// never ask the user. brief leaves out what is no news at every commit.
func (a *App) quietSecrets(f *store.File, brief bool) (secrets []redact.Secret, names, skipped []string) {
	kr, err := a.keyring()
	if err != nil {
		return nil, nil, nil // the metadata can't be read; the caller says so
	}
	type answer struct {
		name, value string
		err         error
	}
	var ask []string
	asking := map[string][]string{} // store -> tokens
	for _, t := range f.Tokens {
		if t.AWSProfile != "" {
			continue // nothing is stored
		}
		if s := kr.StoreName(t.Name); !keyring.Quiet(s) {
			asking[s] = append(asking[s], t.Name)
			continue
		}
		ask = append(ask, t.Name)
	}
	answers := make(chan answer, len(ask))
	slots := make(chan struct{}, 8)
	for _, n := range ask {
		go func() {
			slots <- struct{}{}
			v, err := kr.Get(n)
			<-slots
			answers <- answer{n, v, err}
		}()
	}
	waiting := map[string]bool{}
	for _, n := range ask {
		waiting[n] = true
	}
	var failed, plain []string
	late := time.After(quietWait)
	for len(waiting) > 0 {
		select {
		case r := <-answers:
			delete(waiting, r.name)
			switch {
			case r.err != nil:
				failed = append(failed, r.name)
			case rcscan.Searchable(r.value):
				secrets = append(secrets, redact.Secret{Name: r.name, Value: r.value})
				names = append(names, r.name)
			default:
				plain = append(plain, r.name)
			}
			continue
		case <-late:
		}
		failed = append(failed, keys(waiting)...)
		break
	}
	sort.Slice(secrets, func(i, j int) bool { return secrets[i].Name < secrets[j].Name })
	sort.Strings(names)
	sort.Strings(failed)
	sort.Strings(plain)
	for _, s := range sortedStores(asking) {
		why := "kept in " + s
		if s == keyring.OnePasswordName {
			why = "1Password would ask for Touch ID"
		}
		skipped = append(skipped, fmt.Sprintf("%s (%s)", shorten(asking[s], 4), why))
	}
	if len(failed) > 0 {
		skipped = append(skipped, shorten(failed, 4)+" (the keychain gave no value; see: ocluso doctor)")
	}
	if len(plain) > 0 && !brief {
		skipped = append(skipped, shorten(plain, 4)+" (too short or too ordinary to search for)")
	}
	return secrets, names, skipped
}

func sortedStores(m map[string][]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// commitHook adds the check to this repository's pre-commit hook, or takes it out.
func (a *App) commitHook(git *commitcheck.Git, install, asJSON bool) error {
	var path string
	var changed bool
	var err error
	if install {
		bin, berr := selfPath()
		if berr != nil {
			return berr
		}
		path, changed, err = git.Install(bin)
	} else {
		path, changed, err = git.Remove()
	}
	var m *commitcheck.Manual
	if err != nil && !errors.As(err, &m) {
		if errors.Is(err, fs.ErrPermission) {
			return fmt.Errorf("%s can't be changed: permission denied. Nothing was changed", tilde(path))
		}
		return errors.New(printable(err.Error()))
	}
	if m == nil { // so that doctor can look after it
		dir := git.Root(path)
		if f, err := a.load(); err == nil && (install && f.Settings.CommitHooks[path] != dir || !install && f.Settings.CommitHooks[path] != "") {
			if err := a.update(func(f *store.File) error {
				if f.Settings.CommitHooks == nil {
					f.Settings.CommitHooks = map[string]string{}
				}
				f.Settings.CommitHooks[path] = dir
				if !install {
					delete(f.Settings.CommitHooks, path)
				}
				return nil
			}); err != nil {
				a.eprintf("ocluso: warning: ocluso doctor won't look after this hook: %v\n", err)
			}
		}
	}
	if asJSON {
		out := map[string]any{"installed": install && m == nil, "changed": changed, "hook": path, "reason": "", "add": ""}
		if m != nil {
			out["hook"], out["reason"], out["add"] = m.File, m.Why, m.Add
		}
		if err := json.NewEncoder(a.Stdout).Encode(out); err != nil {
			return err
		}
		if m != nil {
			return exitError{exitErr, ""}
		}
		return nil
	}
	hook := printable(tilde(path))
	switch {
	case m != nil && !install:
		return exitError{exitErr, fmt.Sprintf("Nothing was changed: %s.\nIf you added the check to %s yourself, take it out there.", printable(m.Why), printable(tilde(m.File)))}
	case m != nil && m.Add == "":
		return exitError{exitErr, fmt.Sprintf("Nothing was changed: %s.\nTo add the check, run this from %s, and stop the commit if it exits with 1:\n\n  ocluso commit-check --quiet", printable(m.Why), printable(tilde(m.File)))}
	case m != nil:
		return exitError{exitErr, fmt.Sprintf("Nothing was changed: %s.\nTo add the check, put this in %s:\n\n%s", printable(m.Why), printable(tilde(m.File)), m.Add)}
	case !changed && install:
		a.printf("Already on: commits in this repository are checked for keys.\n")
	case !changed:
		a.printf("Nothing to remove: %s has no ocluso check.\n", hook)
	case install:
		a.printf("On. Commits in this repository are checked for keys first (%s).\nUndo: ocluso commit-check --remove\n", hook)
	default:
		a.printf("Off. ")
		if _, err := os.Lstat(path); err != nil {
			a.printf("Removed %s, which ocluso had made.\n", hook)
		} else {
			a.printf("%s is as it was before.\n", hook)
		}
	}
	return nil
}
