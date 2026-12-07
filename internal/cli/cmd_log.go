package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/DeeAjayi/ocluso/internal/audit"
	"github.com/DeeAjayi/ocluso/internal/config"
)

// cmdLog shows the audit trail: who used which token, when, for what.
func (a *App) cmdLog(in []string) error {
	p, err := parse(in, []spec{{"since", "", kString}, {"token", "t", kString}, {"agents", "", kBool},
		{"event", "", kString}, {"limit", "n", kString}, {"json", "", kBool}, {"follow", "f", kBool}, {"verify", "", kBool},
		{"to", "", kOpt}, {"level", "", kString}, {"preview", "", kBool}, {"send", "", kBool}, {"stdin", "", kBool}, {"ca-file", "", kString}, {"yes", "y", kBool}}, false)
	if err != nil {
		return err
	}
	if p.has("to") {
		return a.cmdLogTo(p)
	}
	for _, o := range []string{"level", "preview", "send", "stdin", "ca-file", "yes"} {
		if p.has(o) {
			return usagef("--%s only goes with --to", o)
		}
	}
	if p.has("verify") {
		return a.verifyLog(p)
	}
	f := audit.Filter{Token: p.str("token"), AgentOnly: p.has("agents"), Event: p.str("event"), Limit: 50}
	if len(p.pos) == 1 && f.Token == "" {
		f.Token = p.pos[0]
	}
	if s := p.str("since"); s != "" {
		d, err := parseSince(s)
		if err != nil {
			return usagef("%v", err)
		}
		f.Since = a.Now().Add(-d)
	}
	if l := p.str("limit"); l != "" {
		if _, err := fmt.Sscanf(l, "%d", &f.Limit); err != nil {
			return usagef("--limit must be a number")
		}
	}
	entries, err := audit.Read(f)
	if err != nil {
		return err
	}
	if p.has("json") {
		if entries == nil {
			entries = []audit.Entry{}
		}
		enc := json.NewEncoder(a.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{"entries": entries, "path": audit.Path()})
	}
	if len(entries) == 0 && !p.has("follow") {
		a.printf("No matching activity in %s\n", audit.Path())
		if s, err := a.load(); f.Token != "" && err == nil && s.Get(f.Token) == nil {
			a.printf("%s\n", upperFirst(noToken(s, f.Token).Error()))
		}
		return nil
	}
	a.printEntries(entries)
	if !p.has("follow") {
		return nil
	}
	all, _ := audit.Read(audit.Filter{})
	seen := len(all)
	for {
		time.Sleep(time.Second)
		all, err := audit.Read(audit.Filter{})
		if err != nil || len(all) <= seen {
			if len(all) < seen { // rotated
				seen = 0
			}
			continue
		}
		f.Limit = 0
		var fresh []audit.Entry
		for _, e := range all[seen:] {
			if matched, _ := matchOne(f, e); matched {
				fresh = append(fresh, e)
			}
		}
		seen = len(all)
		a.printEntries(fresh)
	}
}

func matchOne(f audit.Filter, e audit.Entry) (bool, error) {
	if !f.Since.IsZero() && e.Time.Before(f.Since) {
		return false, nil
	}
	if f.AgentOnly && (e.Actor == "" || e.Actor == "human") {
		return false, nil
	}
	if f.Event != "" && e.Event != f.Event {
		return false, nil
	}
	if f.Token != "" {
		for _, t := range e.Tokens {
			if t == f.Token {
				return true, nil
			}
		}
		return false, nil
	}
	return true, nil
}

func (a *App) printEntries(es []audit.Entry) {
	if len(es) == 0 {
		return
	}
	home := config.Home()
	tw := tabwriter.NewWriter(a.Stdout, 0, 0, 2, ' ', 0)
	for _, e := range es {
		cwd := e.Cwd
		if home != "" && strings.HasPrefix(cwd, home) {
			cwd = "~" + strings.TrimPrefix(cwd, home)
		}
		what := e.Command
		if what == "" {
			what = "-"
		}
		if len(what) > 70 {
			what = what[:69] + "…"
		}
		res := e.Result
		if e.Hidden > 0 {
			res += ", value hidden from output"
		}
		if e.DurationMS > 0 {
			res += fmt.Sprintf(" (%s)", (time.Duration(e.DurationMS) * time.Millisecond).Round(time.Millisecond))
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			e.Time.Local().Format("Jan 02 15:04:05"), e.Actor, eventLabel(e), firstNonEmpty(strings.Join(e.Tokens, ","), "-"),
			what, firstNonEmpty(res, "-"), firstNonEmpty(cwd, "-"), e.Parent)
	}
	tw.Flush()
}

func eventLabel(e audit.Entry) string {
	if e.Via != "" && e.Via != "cli" {
		return e.Event + "/" + e.Via
	}
	return e.Event
}

// parseSince accepts Go durations plus d/w suffixes (e.g. 30m, 24h, 7d, 2w).
func parseSince(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "d") || strings.HasSuffix(s, "w") {
		n, err := parseDays(s)
		return time.Duration(n) * 24 * time.Hour, err
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("bad time span %q (use e.g. 24h, 7d or 2w)", s)
	}
	return d, nil
}

// verifyLog compares the log with the copy in the system log. Every program
// running as the user can edit the file, but not the copy.
func (a *App) verifyLog(p *args) error {
	d := 24 * time.Hour
	if s := p.str("since"); s != "" {
		var err error
		if d, err = parseSince(s); err != nil {
			return usagef("%v", err)
		}
	}
	since := a.Now().Add(-d)
	sys, err := audit.System(since)
	if err != nil {
		return fmt.Errorf("can't read the system log: %w. On Linux you may need to be in the systemd-journal group", err)
	}
	gone, err := audit.Missing(sys)
	if err != nil {
		return err
	}
	if p.has("json") {
		return json.NewEncoder(a.Stdout).Encode(map[string]any{"since": since.UTC(), "system_entries": len(sys), "missing": append([]audit.Entry{}, gone...)})
	}
	switch {
	case len(sys) == 0:
		a.printf("The system log has no copy for this period, so there is nothing to compare with.\nIt keeps entries for a few days, and only since ocluso 0.4 on macOS.\n")
		return nil
	case len(gone) == 0:
		a.printf("Nothing was removed or changed: all %s in the system log are in ocluso's log too.\n", plural(len(sys), "entry"))
		a.printf("This can't show what never went through ocluso.\n")
		return nil
	}
	a.printf("%s removed from ocluso's log, or changed. From the system's copy:\n\n", plural(len(gone), "entry"))
	a.printEntries(gone)
	return exitError{exitErr, ""}
}
