package procscan

import (
	"bytes"
	"encoding/binary"
	"os"

	"golang.org/x/sys/unix"
)

func list() []Proc {
	ps, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Getuid())
	if err != nil {
		return nil
	}
	var out []Proc
	for _, kp := range ps {
		pid := int(kp.Proc.P_pid)
		if pid == os.Getpid() {
			continue
		}
		name := unix.ByteSliceToString(kp.Proc.P_comm[:])
		out = append(out, Proc{PID: pid, Name: name, Shell: isShell(name) && kp.Eproc.Tdev != -1})
	}
	return out
}

// environ returns the environment the process was started with. macOS leaves
// it out for system programs such as /bin/zsh.
func environ(pid int) []byte {
	b, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil || len(b) < 4 {
		return nil
	}
	argc := int(binary.LittleEndian.Uint32(b))
	b = b[4:]
	// executable path, padding, then argc arguments, then the environment
	i := bytes.IndexByte(b, 0)
	if i < 0 {
		return nil
	}
	b = bytes.TrimLeft(b[i:], "\x00")
	for ; argc > 0; argc-- {
		if i = bytes.IndexByte(b, 0); i < 0 {
			return nil
		}
		b = b[i+1:]
	}
	if end := bytes.Index(b, []byte{0, 0}); end >= 0 {
		b = b[:end]
	}
	return b
}
