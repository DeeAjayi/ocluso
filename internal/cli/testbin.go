//go:build testkeyring

package cli

import "os"

// testBin lets the tests pretend ocluso is installed elsewhere.
func testBin() string { return os.Getenv("OCLUSO_BIN") }
