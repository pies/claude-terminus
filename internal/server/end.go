package server

import (
	"errors"
	"net"
	"os"
	"syscall"
)

// End has this computer's server end, whatever works in it. Its sessions are kept. An older server
// has no call for that: it is told by its process.
func (k *Client) End() error {
	c, ok := k.c.(*net.UnixConn)
	if !ok {
		return errors.New("Not this computer's server")
	}
	raw, err := c.SyscallConn()
	if err != nil {
		return err
	}
	pid := 0
	var asked error
	if err := raw.Control(func(fd uintptr) { pid, asked = peer(int(fd)) }); err != nil {
		return err
	}
	if asked != nil {
		return asked
	}
	if pid <= 1 || pid == os.Getpid() {
		return errors.New("The server's process was not found")
	}
	return syscall.Kill(pid, syscall.SIGTERM)
}
