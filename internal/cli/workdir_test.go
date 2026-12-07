package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWorkDir(t *testing.T) {
	t.Setenv("COMPOSE_FILE", "")
	dir := t.TempDir() // its own repository, wherever the tests run
	os.Mkdir(filepath.Join(dir, ".git"), 0o755)
	os.Mkdir(filepath.Join(dir, "x"), 0o755)
	t.Chdir(dir)
	here := physical(".")
	other := filepath.Join(here, "x")
	for _, c := range []struct {
		dir  string // "?" = can't tell
		argv []string
	}{
		{here, []string{"npm", "run", "dev"}}, {other, []string{"npm", "--prefix", "x", "ci"}}, {other, []string{"npm", "ci", "-prefix=x"}}, {here, []string{"npm", "run", "a", "--", "--prefix", "x"}},
		{here, []string{"npm", "--prefer-offline", "ci"}}, {"?", []string{"npm", "ci", "--prefix"}},
		{other, []string{"pnpm", "-C", "x", "dev"}}, {other, []string{"pnpm", "--dir=x", "dev"}}, {other, []string{"yarn", "--cwd", "x", "dev"}}, {other, []string{"yarn", "./x", "dev"}},
		{other, []string{"uv", "--directory", "x", "run", "a"}}, {other, []string{"poetry", "-C", "x", "run", "a"}}, {other, []string{"tofu", "-chdir=x", "plan"}}, {here, []string{"tofu", "plan", "-chdir=x"}},
		{other, []string{"docker", "compose", "-f", "x/compose.yml", "up"}}, {here, []string{"docker", "compose", "logs", "-f"}}, {here, []string{"docker", "build", "-f", "x/Dockerfile", "."}},
		{"?", []string{"docker", "compose", "-f", "a.yml", "-f", "/elsewhere/b.yml", "up"}}, {here, []string{"docker", "compose", "-f", "a.yml", "-f", "x/b.yml", "up"}}, {"?", []string{"docker", "compose", "-f", "-", "up"}}, {other, []string{"docker", "stack", "deploy", "-c", "x/c.yml", "s"}}, {here, []string{"python3", "-C", "x"}},
	} {
		dir, why := workDir(c.argv[0], c.argv[1:])
		if (why != "") != (c.dir == "?") || why == "" && dir != c.dir {
			t.Errorf("%v: %s %s", c.argv, dir, why)
		}
	}
}
