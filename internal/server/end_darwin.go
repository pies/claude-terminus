package server

import "syscall"

// peer is the process at the other end of a Unix socket: LOCAL_PEERPID of SOL_LOCAL.
func peer(fd int) (int, error) { return syscall.GetsockoptInt(fd, 0, 2) }
