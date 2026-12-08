package agent

import (
	"net"

	"golang.org/x/sys/unix"
)

// Peer returns the process and user at the other end of a local connection.
func Peer(c *net.UnixConn) (pid, uid int, err error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return 0, -1, err
	}
	uid = -1
	cerr := raw.Control(func(fd uintptr) {
		var u *unix.Ucred
		if u, err = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED); err == nil {
			pid, uid = int(u.Pid), int(u.Uid)
		}
	})
	if err == nil {
		err = cerr
	}
	return pid, uid, err
}
