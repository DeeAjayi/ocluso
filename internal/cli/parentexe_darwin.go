package cli

import (
	"bytes"
	"syscall"
	"unsafe"
)

// parentExe returns the file that process pid runs, as proc_pidpath does. The
// kernel looks that up. (kern.procargs2 is the process's own memory, which it
// can overwrite.)
func parentExe(pid int) string {
	const (
		sysProcInfo     = 336
		callPidInfo     = 2
		pidPathInfo     = 11
		pidPathInfoSize = 4 * 1024
	)
	buf := make([]byte, pidPathInfoSize)
	_, _, errno := syscall.Syscall6(sysProcInfo, callPidInfo, uintptr(pid), pidPathInfo, 0, uintptr(unsafe.Pointer(&buf[0])), pidPathInfoSize)
	if errno != 0 {
		return ""
	}
	p, _, _ := bytes.Cut(buf, []byte{0})
	return string(p)
}
