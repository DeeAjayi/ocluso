package broker

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"time"
)

// Open connects to the broker at the unix socket path and asks it to open a
// gateway for req. On success it returns the reply and an io.Closer that keeps
// the gateway open; close it to end the session. The real key never reaches
// the caller: the reply carries only the loopback address and, for HTTP, a
// stand-in.
func Open(path string, req Request) (Reply, io.Closer, error) {
	c, err := net.DialTimeout("unix", path, 5*time.Second)
	if err != nil {
		return Reply{}, nil, err
	}
	// A broker that never answers must not hang the caller.
	c.SetDeadline(time.Now().Add(30 * time.Second))
	if err := json.NewEncoder(c).Encode(req); err != nil {
		c.Close()
		return Reply{}, nil, err
	}
	var rep Reply
	if err := json.NewDecoder(c).Decode(&rep); err != nil {
		c.Close()
		return Reply{}, nil, err
	}
	if rep.Error != "" {
		c.Close()
		return rep, nil, errors.New(rep.Error)
	}
	c.SetDeadline(time.Time{})
	return rep, c, nil
}
