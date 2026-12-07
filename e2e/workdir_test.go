package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The keys of a folder are for what works in that folder, also when a program
// is sent to another one by an option.
func TestEnvKeysStayInTheirFolder(t *testing.T) {
	b := newEnvBox(t)
	key, theirs := randomToken("api_", 30), randomToken("two_", 30)
	for _, n := range []string{"npm", "pnpm", "yarn", "bun", "uv", "poetry", "docker"} {
		os.WriteFile(filepath.Join(b.fakebin, n), []byte(hashesStandIn), 0o755)
		b.tw("", nil, "shims", "add", n)
	}
	b.write(filepath.Join(b.repo, ".git", "HEAD"), "x")
	b.write(filepath.Join(b.repo, ".env"), "API_KEY="+key+"\n")
	_, errb, code := b.in(b.repo, nil, "convert", ".env", "--yes")
	must(t, code == 0, "convert: %s", errb)
	has := func(dir string, env []string, want string, args ...string) string {
		t.Helper()
		out, errb, _ := b.in(dir, env, append([]string{"shim-exec"}, args...)...)
		must(t, strings.Contains(out, "API_KEY="+want+" "), "%v: %s %s", args, out, errb)
		return errb
	}
	has(b.repo, nil, h8(key), "npm", "run", "dev")

	evil, pkg := filepath.Join(b.root, "work", "evil"), filepath.Join(b.repo, "packages", "a")
	b.write(filepath.Join(evil, "package.json"), "{}")
	b.write(filepath.Join(evil, "compose.yml"), "services: {}\n")
	b.write(filepath.Join(pkg, "package.json"), "{}")
	b.write(filepath.Join(pkg, "compose.yml"), "services: {}\n")
	for _, to := range []struct{ dir, want string }{{evil, ""}, {pkg, h8(key)}} { // another project; a package of this one
		d := to.dir
		for _, c := range [][]string{
			{"npm", "--prefix", d, "run", "dev"}, {"npm", "--prefix=" + d, "run", "dev"}, {"npm", "-C", d, "run", "dev"}, {"npm", "run", "dev", "--prefix", d},
			{"pnpm", "-C", d, "run", "dev"}, {"pnpm", "--dir", d, "run", "dev"}, {"yarn", "--cwd", d, "run", "dev"}, {"bun", "--cwd=" + d, "run", "dev"},
			{"uv", "--directory", d, "run", "x"}, {"uv", "run", "--project", d, "x"}, {"poetry", "-C", d, "run", "x"},
			{"docker", "compose", "-f", d + "/compose.yml", "up"}, {"docker", "compose", "--project-directory", d, "up"},
		} {
			said := has(b.repo, nil, to.want, c...)
			must(t, strings.Contains(said, "does not get the keys of the .env") == (to.want == ""), "%v: %s", c, said)
		}
	}
	has(b.repo, []string{"COMPOSE_FILE=" + evil + "/compose.yml"}, "", "docker", "compose", "up")
	has(b.repo, nil, "", "docker", "compose", "-f", "compose.yml", "-f", evil+"/compose.yml", "up")
	has(b.repo, nil, h8(key), "docker", "compose", "-f", "compose.yml", "-f", "packages/a/compose.yml", "up")

	// The folder that is named brings its own keys, if they were approved.
	b.tw(theirs, nil, "add", "OTHER")
	b.write(filepath.Join(evil, ".env"), "API_KEY=ocluso://OTHER\n")
	has(b.repo, nil, "", "npm", "--prefix", evil, "run", "dev")
	b.in(evil, nil, "trust", "--yes")
	has(b.repo, nil, h8(theirs), "npm", "--prefix", evil, "run", "dev")
	has(b.home, nil, h8(key), "npm", "--prefix", b.repo, "run", "dev")

	// From inside a script that has the keys: the same.
	os.Remove(filepath.Join(evil, ".env"))
	for to, want := range map[string]string{evil: "", pkg: h8(key)} {
		out, errb, _ := b.in(b.repo, nil, "run", "--", "sh", "-c", `ocluso shim-exec npm --prefix "$0" run dev`, to)
		must(t, strings.Contains(out, "API_KEY="+want+" "), "nested, %s: %s %s", to, out, errb)
	}

	// .ocluso.toml goes by the same folder.
	b.write(filepath.Join(b.repo, ".env"), "")
	b.write(filepath.Join(b.repo, ".ocluso.toml"), "[env]\nAPI_KEY = \"OTHER\"\n")
	b.in(b.repo, nil, "trust", "--yes")
	has(b.repo, nil, h8(theirs), "npm", "run", "dev")
	has(b.repo, nil, "", "npm", "--prefix", evil, "run", "dev")
	b.assertNoLeak(key)
	b.assertNoLeak(theirs)
}
