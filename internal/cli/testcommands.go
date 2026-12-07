//go:build testkeyring

package cli

// Compiled only for the end-to-end tests: joinRepo and repoNeeds are called
// from plain `ocluso`, not from a command of their own.
func init() {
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
