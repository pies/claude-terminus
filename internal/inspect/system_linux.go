package inspect

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// resident is the memory of the process, in MB.
func resident() int {
	data, _ := os.ReadFile("/proc/self/status")
	for _, line := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(line, "VmRSS:"); ok {
			kb, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(v), " kB"))
			return kb >> 10
		}
	}
	return 0
}

// times are what the main thread, and all threads, have computed so far.
func times() (main, all time.Duration, ok bool) {
	m, ok1 := ticks(fmt.Sprintf("/proc/self/task/%d/stat", os.Getpid()))
	a, ok2 := ticks("/proc/self/stat")
	return m, a, ok1 && ok2
}

func ticks(path string) (time.Duration, bool) {
	data, _ := os.ReadFile(path)
	_, rest, _ := strings.Cut(string(data), ") ") // the name before it may have spaces
	f := strings.Fields(rest)
	if len(f) < 13 {
		return 0, false
	}
	user, _ := strconv.Atoi(f[11])
	system, _ := strconv.Atoi(f[12])
	return time.Duration(user+system) * 10 * time.Millisecond, true
}

// allowTrace lets the program at the other end, and the ones it starts, attach a debugger.
// Many systems allow that only for a process's own parents.
func allowTrace(c *net.UnixConn) (undo func(), err error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return nil, err
	}
	var peer *syscall.Ucred
	var err2 error
	if err = raw.Control(func(fd uintptr) {
		peer, err2 = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil {
		return nil, err
	}
	if err2 != nil {
		return nil, err2
	}
	const setPtracer = 0x59616d61 // PR_SET_PTRACER; it fails where nothing is restricted
	syscall.RawSyscall(syscall.SYS_PRCTL, setPtracer, uintptr(peer.Pid), 0)
	return func() { syscall.RawSyscall(syscall.SYS_PRCTL, setPtracer, 0, 0) }, nil
}

// cStacks is the command that shows where the main thread of a process is, in C too.
func cStacks(pid string) []string {
	return []string{"gdb", "-p", pid, "-batch", "-nx", "-iex", "set debuginfod enabled off",
		"-ex", "thread apply 1 backtrace 45"}
}
