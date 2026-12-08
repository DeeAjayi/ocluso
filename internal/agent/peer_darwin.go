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
		if pid, err = unix.GetsockoptInt(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERPID); err != nil {
			return
		}
		var x *unix.Xucred
		if x, err = unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED); err == nil {
			uid = int(x.Uid)
		}
	})
	if err == nil {
		err = cerr
	}
	return pid, uid, err
}
