//go:build testkeyring

package cli

import "os"

// Compiled only for the end-to-end tests: joinRepo and repoNeeds are called
// from plain `ocluso`, not from a command of their own.
func init() {
	managedClaude = func() string { return os.Getenv("OCLUSO_TEST_MANAGED_CLAUDE") } // not this machine's
	// The stand-in clients live in a temporary folder, which is refused otherwise.
	testClientDir = func() string { return os.Getenv("OCLUSO_TEST_KUBE_CLIENTS") }
	testCommands = map[string]func(*App) error{
		"_join": func(a *App) error {
			did, err := a.joinRepo(".")
			if !did && err == nil {
				a.printf("nothing new\n")
			}
			return err
		},
		"_needs": func(a *App) error { a.printf("%v\n", a.repoNeeds(".")); return nil },
	}
}
