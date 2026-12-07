package cli

import (
	"os"

	"golang.org/x/sys/unix"
)

// quietInput stops the terminal from showing what is typed until the returned
// function is called. term.ReadPassword does that only after the prompt is
// on screen, and not between two prompts, so a quick or two-line paste could
// show a key. What is left of such a paste is thrown away at the end: the
// shell would otherwise run it and remember it.
func quietInput(tty *os.File) (done func()) {
	fd := int(tty.Fd())
	old, err := unix.IoctlGetTermios(fd, getTermios)
	if err != nil {
		return func() {}
	}
	quiet := *old
	quiet.Lflag &^= unix.ECHO
	if unix.IoctlSetTermios(fd, setTermios, &quiet) != nil {
		return func() {}
	}
	return func() {
		dropInput(fd)
		_ = unix.IoctlSetTermios(fd, setTermios, old)
	}
}
