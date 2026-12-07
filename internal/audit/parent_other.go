//go:build !darwin

package audit

import (
	"fmt"
	"os"
	"strings"
)

// parentDesc returns "name[pid]" of the parent process.
func parentDesc() string {
	ppid := os.Getppid()
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", ppid))
	if err != nil {
		return fmt.Sprintf("[%d]", ppid)
	}
	return fmt.Sprintf("%s[%d]", strings.TrimSpace(string(b)), ppid)
}
