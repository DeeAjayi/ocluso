//go:build !darwin

package cli

import (
	"fmt"
	"os"
)

// parentExe returns the file that process pid was started from.
func parentExe(pid int) string {
	p, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return ""
	}
	return p // ends in " (deleted)" if the file is gone, and then matches nothing
}
