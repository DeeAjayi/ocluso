// Command fakeagent stands in for a terminal AI agent in tests: it runs a
// shell command as its child.
package main

import (
	"os"
	"os/exec"
)

func main() {
	c := exec.Command("/bin/sh", "-c", os.Args[1])
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		os.Exit(1)
	}
}
