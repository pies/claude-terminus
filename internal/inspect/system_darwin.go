package inspect

import (
	"net"
	"time"
)

func resident() int { return 0 }

func times() (main, all time.Duration, ok bool) { return 0, 0, false }

func allowTrace(*net.UnixConn) (undo func(), err error) { return func() {}, nil }

func cStacks(pid string) []string { return []string{"sample", pid, "1"} }
