// Package procscan finds running programs that were started with a given
// environment variable. It compares names only: values are skipped while
// parsing and are never kept, returned or printed.
package procscan

import (
	"bytes"
	"sort"
)

// Proc is one running program of the current user.
type Proc struct {
	PID   int      `json:"pid"`
	Name  string   `json:"name"`
	Vars  []string `json:"vars,omitempty"`  // which of the wanted variables it was started with
	Shell bool     `json:"shell,omitempty"` // an interactive shell: see Holding
}

// activeMarker is set in processes tokenward itself started; those hold a
// token on purpose.
const activeMarker = "TOKENWARD_ACTIVE"

// Holding lists the user's processes that were started with any of vars, and
// every shell attached to a terminal. A shell exports variables after it has
// started, which the system does not show from outside, so open shells are
// reported as "may still have it". Processes the system does not let us
// inspect are left out.
func Holding(vars []string) []Proc {
	want := map[string]bool{}
	for _, v := range vars {
		want[v] = true
	}
	var out []Proc
	for _, p := range list() {
		names, active := match(environ(p.PID), want)
		if active {
			continue
		}
		p.Vars = names
		if len(names) > 0 || p.Shell {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PID < out[j].PID })
	return out
}

// match returns which wanted names occur in a NUL-separated environment block.
func match(env []byte, want map[string]bool) (names []string, active bool) {
	for len(env) > 0 {
		var e []byte
		if i := bytes.IndexByte(env, 0); i >= 0 {
			e, env = env[:i], env[i+1:]
		} else {
			e, env = env, nil
		}
		eq := bytes.IndexByte(e, '=')
		if eq <= 0 {
			continue
		}
		name := string(e[:eq])
		if name == activeMarker {
			active = true
		}
		if want[name] && eq+1 < len(e) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names, active
}

func isShell(name string) bool {
	switch name {
	case "zsh", "-zsh", "bash", "-bash", "fish", "-fish":
		return true
	}
	return false
}
