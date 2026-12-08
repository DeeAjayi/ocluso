//go:build !darwin && !linux

package agent

import (
	"errors"
	"net"
)

// Peer is not known here, so ocluso's SSH agent serves nobody.
func Peer(*net.UnixConn) (pid, uid int, err error) { return 0, -1, errors.New("not supported") }
