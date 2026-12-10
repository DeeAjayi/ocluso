package cli

import (
	"bufio"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// staleAfter is how long a folder may go without using a key before `where`
// and `impact` say so: it may not need the key any more, or it runs rarely.
const staleAfter = 90 * 24 * time.Hour

// repoAddress names the repository in dir by its origin remote, the way it is
// the same on every computer: "github.com/owner/name". "" if dir is not a
// repository, has no origin, or its origin is a folder. A user name or token
// in the address is left out.
func repoAddress(dir string) string {
	gitDir := filepath.Join(dir, ".git")
	if b, err := os.ReadFile(gitDir); err == nil { // a worktree: "gitdir: PATH"
		d, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir:")
		if !ok {
			return ""
		}
		if gitDir = strings.TrimSpace(d); !filepath.IsAbs(gitDir) {
			gitDir = filepath.Join(dir, gitDir)
		}
		if c, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
			if common := strings.TrimSpace(string(c)); filepath.IsAbs(common) {
				gitDir = common
			} else {
				gitDir = filepath.Join(gitDir, common)
			}
		}
	}
	f, err := os.Open(filepath.Join(gitDir, "config"))
	if err != nil {
		return ""
	}
	defer f.Close()
	in := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(l, "[") {
			// The section's name ignores case, the subsection's doesn't.
			sec, sub, _ := strings.Cut(strings.Trim(l, "[] \t"), " ")
			in = strings.EqualFold(sec, "remote") && strings.TrimSpace(sub) == `"origin"`
			continue
		}
		if k, v, ok := strings.Cut(l, "="); in && ok && strings.EqualFold(strings.TrimSpace(k), "url") {
			return normalRepo(configValue(v))
		}
	}
	return ""
}

// configValue is a git config value without quotes or a comment after it.
func configValue(v string) string {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, `"`) {
		if end := strings.Index(v[1:], `"`); end >= 0 {
			return v[1 : end+1]
		}
		return ""
	}
	if i := strings.IndexAny(v, "#;"); i >= 0 {
		v = v[:i]
	}
	return strings.TrimSpace(v)
}

// normalRepo turns https://user:token@GitHub.com/o/r.git, git@github.com:o/r
// and ssh://git@github.com:22/o/r into github.com/o/r.
func normalRepo(raw string) string {
	var host, path string
	switch {
	case strings.Contains(raw, "://"):
		u, err := url.Parse(raw)
		if err != nil || u.Scheme == "file" {
			return ""
		}
		host, path = u.Hostname(), u.Path
	case strings.Contains(raw, ":") && !strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "."):
		h, p, _ := strings.Cut(raw, ":")
		if i := strings.LastIndex(h, "@"); i >= 0 {
			h = h[i+1:]
		}
		host, path = h, p
	default:
		return "" // a folder: no address another computer shares
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if host == "" || path == "" || strings.ContainsAny(host+path, " \t\n@") {
		return ""
	}
	return strings.ToLower(host) + "/" + path
}
