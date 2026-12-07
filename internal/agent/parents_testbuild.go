//go:build testkeyring

package agent

import "os"

// The end-to-end tests may themselves be started by an agent. Release builds
// have no such switch.
func ignoreParents() bool { return os.Getenv("OCLUSO_TEST_IGNORE_PARENTS") != "" }
