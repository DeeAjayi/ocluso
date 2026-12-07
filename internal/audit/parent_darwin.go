//go:build darwin

package audit

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// parentDesc returns "name[pid]" of the parent process (no process spawn).
func parentDesc() string {
	ppid := os.Getppid()
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", ppid)
	if err != nil {
		return fmt.Sprintf("[%d]", ppid)
	}
	b := kp.Proc.P_comm[:]
	n := 0
	for n < len(b) && b[n] != 0 {
		n++
	}
	name := make([]byte, n)
	for i := 0; i < n; i++ {
		name[i] = byte(b[i])
	}
	return fmt.Sprintf("%s[%d]", name, ppid)
}
