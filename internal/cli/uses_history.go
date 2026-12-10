package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/DeeAjayi/ocluso/internal/audit"
)

// `where` reads the newest two log files, which is quick, but a key used once
// a quarter would drop out of them, and that is the one forgotten when it is
// replaced. So what leaves those two files is summed up in audit-uses.json,
// once, when `where` next runs: names, folders and counts, as in the log.

const pastVersion = 1

// pastUse sums up the uses of one token in one folder.
type pastUse struct {
	Token    string    `json:"token"`
	Cwd      string    `json:"cwd"`
	Server   string    `json:"server,omitempty"` // an MCP server's command: its folder is found later
	Uses     int       `json:"uses"`
	Last     time.Time `json:"last"`
	Commands []string  `json:"commands,omitempty"`
	Agents   []string  `json:"agents,omitempty"`
}

// pastUses is what the older log files said.
type pastUses struct {
	Version int        `json:"version"`
	Upto    time.Time  `json:"upto"`            // entries before this are counted here, the rest are in the newest two files
	Since   *time.Time `json:"since,omitempty"` // the oldest entry counted
	Folders []string   `json:"folders,omitempty"`
	Uses    []pastUse  `json:"uses,omitempty"`

	rows    map[[3]string]int // token, folder, server -> index in Uses
	folders map[string]bool
}

func pastPath() string {
	if audit.Path() == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(audit.Path()), "audit-uses.json")
}

// loadPast returns the summary of everything before boundary, the oldest
// entry of the newest two files, first adding what has left them since the
// last time. It is a summary of the log, so problems only make it smaller.
func loadPast(boundary time.Time) *pastUses {
	p := &pastUses{Version: pastVersion}
	file := pastPath()
	if file == "" {
		return p
	}
	if lock, err := os.OpenFile(file+".lock", os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600); err == nil {
		defer lock.Close()
		_ = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX) // one adds, the others then read it
	}
	if b, err := os.ReadFile(file); err == nil && json.Unmarshal(b, p) != nil || p.Version != pastVersion {
		p = &pastUses{Version: pastVersion}
	}
	switch {
	case boundary.IsZero() || boundary.Equal(p.Upto):
		return p
	case boundary.Before(p.Upto): // the log was replaced, or the clock went back
		p = &pastUses{Version: pastVersion}
	}
	if audit.EachOlder(p.Upto, boundary, p.add) != nil {
		return p // not saved: the next run tries again
	}
	p.Upto = boundary
	p.tidy()
	p.save(file)
	return p
}

func (p *pastUses) add(e audit.Entry) {
	if p.rows == nil {
		p.rows, p.folders = map[[3]string]int{}, map[string]bool{}
		for i, u := range p.Uses {
			p.rows[[3]string{u.Token, u.Cwd, u.Server}] = i
		}
		for _, d := range p.Folders {
			p.folders[d] = true
		}
	}
	if t := e.Time; !t.IsZero() && (p.Since == nil || t.Before(*p.Since)) {
		p.Since = &t
	}
	cwd := filepath.Clean(e.Cwd)
	if !filepath.IsAbs(e.Cwd) {
		cwd = ""
	} else if !p.folders[cwd] {
		p.folders[cwd] = true
		p.Folders = append(p.Folders, cwd)
	}
	if e.Event != "access" {
		return
	}
	server := ""
	if e.Via == "mcp-server" {
		server = e.Command
	}
	for _, n := range e.Tokens {
		k := [3]string{n, cwd, server}
		i, ok := p.rows[k]
		if !ok {
			i = len(p.Uses)
			p.rows[k] = i
			p.Uses = append(p.Uses, pastUse{Token: n, Cwd: cwd, Server: server})
		}
		u := &p.Uses[i]
		u.Uses++
		if e.Time.After(u.Last) {
			u.Last = e.Time
		}
		if c := programOf(e.Command); c != "" && !slices.Contains(u.Commands, c) {
			u.Commands = append(u.Commands, c)
		}
		if a := e.Actor; a != "" && a != "human" && !slices.Contains(u.Agents, a) {
			u.Agents = append(u.Agents, a)
		}
	}
}

// tidy drops folders that are gone: they only serve to find MCP settings in
// them. Uses in a folder that is gone stay, as `where` shows those too.
func (p *pastUses) tidy() {
	p.Folders = slices.DeleteFunc(p.Folders, gone)
	slices.Sort(p.Folders)
}

func (p *pastUses) save(file string) {
	b, err := json.Marshal(p)
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".audit-uses-*") // 0600, like the log
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil || tmp.Close() != nil {
		tmp.Close()
		return
	}
	_ = os.Rename(tmp.Name(), file)
}
