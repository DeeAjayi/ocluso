// Command fakeop is a test stand-in for the 1Password CLI (`op`). It
// implements the subset tokenward uses, stores items as JSON files in
// $FAKE_OP_DIR, and appends every argv to $FAKE_OP_DIR/argv.log so tests
// can assert that values never appear on a command line.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	dir := os.Getenv("FAKE_OP_DIR")
	if dir == "" {
		fmt.Fprintln(os.Stderr, "[ERROR] FAKE_OP_DIR not set")
		os.Exit(1)
	}
	os.MkdirAll(dir, 0o700)
	if f, err := os.OpenFile(filepath.Join(dir, "argv.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		fmt.Fprintln(f, strings.Join(os.Args[1:], " "))
		f.Close()
	}
	args := os.Args[1:]
	flags := map[string]string{}
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "--vault", "--format":
			flags[a] = args[i+1]
			i++
		case "--reveal", "--archive":
			flags[a] = "1"
		default:
			pos = append(pos, a)
		}
	}
	if len(args) == 1 && args[0] == "--version" {
		fmt.Println("2.30.0")
		return
	}
	if len(pos) >= 1 && pos[0] == "whoami" {
		fmt.Println(`{"url":"my.1password.com","email":"test@example.com"}`)
		return
	}
	if len(pos) < 3 && !(len(pos) == 2 && pos[1] == "create") || pos[0] != "item" {
		fail("unsupported command: " + strings.Join(args, " "))
	}
	vault := flags["--vault"]
	if vault == "" {
		vault = "Private"
	}
	vdir := filepath.Join(dir, "vaults", vault)
	os.MkdirAll(vdir, 0o700)
	load := func(ref string) map[string]any {
		entries, _ := os.ReadDir(vdir)
		for _, e := range entries {
			b, _ := os.ReadFile(filepath.Join(vdir, e.Name()))
			var m map[string]any
			json.Unmarshal(b, &m)
			if m["id"] == ref || m["title"] == ref {
				return m
			}
		}
		return nil
	}
	save := func(m map[string]any) {
		b, _ := json.MarshalIndent(m, "", "  ")
		os.WriteFile(filepath.Join(vdir, m["id"].(string)+".json"), b, 0o600)
	}
	switch pos[1] {
	case "get":
		m := load(pos[2])
		if m == nil {
			fail(fmt.Sprintf("%q isn't an item in the %q vault. Specify the item with its UUID, name, or domain.", pos[2], vault))
		}
		if flags["--reveal"] == "" { // like op's human output: concealed values hidden
			for _, f := range m["fields"].([]any) {
				fm := f.(map[string]any)
				if fm["type"] == "CONCEALED" {
					delete(fm, "value")
				}
			}
		}
		b, _ := json.Marshal(m)
		fmt.Println(string(b))
	case "create":
		if len(pos) < 3 || pos[2] != "-" {
			fail("expected `op item create -` with JSON on stdin")
		}
		b, _ := io.ReadAll(os.Stdin)
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			fail("invalid JSON on stdin")
		}
		if load(m["title"].(string)) != nil {
			fail("duplicate title")
		}
		m["id"] = fmt.Sprintf("id%d", len(m["title"].(string))*7919%100000)
		m["vault"] = map[string]any{"name": vault}
		save(m)
		fmt.Println(`{"id":"` + m["id"].(string) + `"}`)
	case "edit":
		m := load(pos[2])
		if m == nil {
			fail("isn't an item")
		}
		b, _ := io.ReadAll(os.Stdin)
		var upd map[string]any
		if err := json.Unmarshal(b, &upd); err != nil {
			fail("invalid JSON on stdin")
		}
		upd["id"] = m["id"]
		save(upd)
		fmt.Println(`{"id":"` + m["id"].(string) + `"}`)
	case "delete":
		m := load(pos[2])
		if m == nil {
			fail(fmt.Sprintf("%q isn't an item in the %q vault.", pos[2], vault))
		}
		os.Remove(filepath.Join(vdir, m["id"].(string)+".json"))
		if flags["--archive"] != "" {
			os.MkdirAll(filepath.Join(dir, "archive"), 0o700)
			b, _ := json.Marshal(m)
			os.WriteFile(filepath.Join(dir, "archive", m["id"].(string)+".json"), b, 0o600)
		}
	default:
		fail("unsupported: " + pos[1])
	}
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "[ERROR] 2026/12/05 00:00:00 "+msg)
	os.Exit(1)
}
