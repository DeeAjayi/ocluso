//go:build testkeyring

package policy

// Compiled ONLY with `-tags testkeyring`: the end-to-end tests can't write
// files as root. In release builds nothing in the environment moves the file.

import (
	"os"
	"path/filepath"
)

func init() {
	testPath = func() string { return os.Getenv("OCLUSO_TEST_POLICY") }
	testOwner = func() (uint32, string) {
		if p := testPath(); p != "" {
			return uint32(os.Getuid()), filepath.Dir(p)
		}
		return 0, "/"
	}
}
