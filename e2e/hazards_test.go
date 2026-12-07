package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// In the environment a key beats every .env.<mode> file and reaches whatever
// the runner starts. Nothing of that may happen by itself.
func TestConvertHazards(t *testing.T) {
	b := newEnvBox(t)
	live, test, aws := randomToken("liv_", 30), randomToken("tst_", 30), randomToken("", 40)
	env := filepath.Join(b.repo, ".env")
	// npm stands for a script that loads .env.test and then .env.
	os.WriteFile(filepath.Join(b.fakebin, "npm"), []byte("#!/bin/sh\nfor f in .env.test .env; do [ -f $f ] && while IFS== read -r k v; do eval \"[ -n \\\"\\${$k+x}\\\" ] || export $k='$v'\"; done < $f; done\nexec hashes\n"), 0o755)
	b.write(filepath.Join(b.repo, "package.json"), `{"scripts":{"dev":"x"}}`)
	b.write(filepath.Join(b.repo, "package-lock.json"), "{}")
	b.write(filepath.Join(b.repo, ".env.test"), "API_KEY="+test+"\n")
	src := "API_KEY=" + live + "\nAWS_SECRET_ACCESS_KEY=" + aws + "\nOTHER=x\nGH_TOKEN=" + live + "x\n"
	b.write(env, src)
	out, errb, code := b.in(b.repo, nil, "convert", "--yes")
	must(t, code == 0 && strings.Contains(read(env), "API_KEY="+live+"\nAWS_SECRET_ACCESS_KEY="+aws+"\n") && strings.Contains(read(env), "GH_TOKEN=ocluso://"), "convert: %s %s", out, errb)
	must(t, strings.Contains(out, "CAREFUL: API_KEY is also set in .env.test") && strings.Contains(out, "which AWS account"), "the plan must say why: %s", out)
	npm := func(env ...string) string {
		out, errb, _ := b.in(b.repo, env, "shim-exec", "npm", "test")
		return out + errb
	}
	out = npm()
	must(t, strings.Contains(out, "API_KEY="+h8(test)), "npm test must use the test key: %s", out)

	// Chosen on purpose: still not by itself, only with ocluso run.
	b.in(b.repo, nil, "convert", "--yes", "--only", "API_KEY")
	must(t, strings.Contains(read(env), "API_KEY=ocluso://"), "--only: %s", read(env))
	out = npm()
	must(t, strings.Contains(out, "API_KEY="+h8(test)) && strings.Contains(out, "was not set for npm"), "shim with a mode file: %s", out)
	out, errb, _ = b.in(b.repo, nil, "run", "--", "hashes")
	must(t, strings.Contains(out, "API_KEY="+h8(live)) && strings.Contains(errb, ".env.test"), "run: %s %s", out, errb)
	// The mode file comes later.
	os.Remove(filepath.Join(b.repo, ".env.test"))
	out = npm()
	must(t, strings.Contains(out, "API_KEY="+h8(live)), "without a mode file: %s", out)
	b.write(filepath.Join(b.repo, ".env.test"), "API_KEY="+test+"\n")
	out = npm()
	must(t, strings.Contains(out, "API_KEY="+h8(test)), "a mode file that appears later: %s", out)

	// Installing packages runs other people's code: no keys.
	os.Remove(filepath.Join(b.repo, ".env.test"))
	os.WriteFile(filepath.Join(b.fakebin, "npm"), []byte(hashesStandIn), 0o755)
	for _, args := range [][]string{{"install"}, {"ci"}, {"exec", "x"}, {}} {
		out, _, _ = b.in(b.repo, nil, append([]string{"shim-exec", "npm"}, args...)...)
		must(t, strings.Contains(out, "API_KEY= "), "npm %v got keys: %s", args, out)
	}
	// .ocluso.toml follows the same rules for a command added like this.
	b.tw(live, nil, "add", "PROD_KEY")
	b.write(filepath.Join(b.repo, ".ocluso.toml"), "tokens = [\"PROD_KEY\"]\n")
	b.in(b.repo, nil, "trust", "--yes")
	for _, c := range []struct {
		env  []string
		args []string
		want string
	}{{nil, []string{"run", "dev"}, h8(live)}, {nil, []string{"install"}, ""}, {[]string{"PROD_KEY=mine"}, []string{"test"}, h8("mine")}} {
		out, _, _ = b.in(b.repo, c.env, append([]string{"shim-exec", "npm"}, c.args...)...)
		must(t, strings.Contains(out, "PROD_KEY="+c.want+" "), ".ocluso.toml, npm %v: %s", c.args, out)
	}

	// Something else here reads .env itself.
	for file, text := range map[string]string{"Makefile": "include .env\n", "compose.yaml": "services:\n  db:\n    environment:\n      X: ${NEW_SECRET}\n"} {
		d := filepath.Join(b.root, "work", "r-"+file)
		src := "NEW_SECRET=" + live + "n\n"
		b.write(filepath.Join(d, ".env"), src)
		b.write(filepath.Join(d, file), text)
		out, _, _ = b.in(d, nil, "convert", "--yes")
		must(t, read(filepath.Join(d, ".env")) == src && strings.Contains(out, "CAREFUL: "+file), "%s: %s", file, out)
		out, _, _ = b.in(d, nil, "convert", "--dry-run", "--json")
		must(t, strings.Contains(out, `"hazards":["`+file), "%s as data: %s", file, out)
		out, _, _ = b.in(d, nil, "start", "--dry-run")
		must(t, strings.Contains(out, ".env holds keys, but "+file), "start, %s: %s", file, out)
		b.in(d, nil, "convert", "--yes", "--only", "NEW_SECRET")
		must(t, strings.Contains(read(filepath.Join(d, ".env")), "ocluso://"), "%s, named: %s", file, read(filepath.Join(d, ".env")))
	}
}

// A key that came with a repository never becomes "your" key of that name.
func TestConvertedKeysBelongToTheirFolder(t *testing.T) {
	b := newEnvBox(t)
	theirs := randomToken("thr_", 30)
	b.write(filepath.Join(b.repo, ".env"), "OPENAI_API_KEY="+theirs+"\n")
	b.in(b.repo, nil, "convert", "--yes")
	out, _, _ := b.in(b.home, nil, "list", "--json")
	must(t, strings.Contains(out, `"MY_APP_OPENAI_API_KEY"`) && !strings.Contains(out, `"OPENAI_API_KEY"`), "list: %s", out)
	own := filepath.Join(b.root, "work", "own")
	b.write(filepath.Join(own, ".env"), "OPENAI_API_KEY=\n")
	b.in(own, nil, "convert", "--yes", "--only", "OPENAI_API_KEY")
	must(t, !strings.Contains(read(filepath.Join(own, ".env")), "ocluso"), "another project got it: %s", read(filepath.Join(own, ".env")))
}
