package running

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const nameMax = 15

// processes are those of this user, and the others: a terminal can be root's (sshd).
func processes() (out []*process) {
	d, err := os.Open("/proc")
	if err != nil {
		return nil
	}
	defer d.Close()
	names, _ := d.Readdirnames(-1)
	for _, name := range names {
		if pid, err := strconv.Atoi(name); err == nil {
			if p := find(pid); p != nil {
				out = append(out, p)
			}
		}
	}
	return out
}

func find(pid int) *process {
	// Not os.ReadFile, which takes twice as long: there are hundreds of them.
	fd, err := syscall.Open("/proc/"+strconv.Itoa(pid)+"/stat", syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil
	}
	defer syscall.Close(fd)
	var buf [1024]byte // it is one line, given at once
	n, err := syscall.Read(fd, buf[:])
	if err != nil {
		return nil
	}
	return parseStat(pid, string(buf[:n]))
}

// parseStat reads /proc/PID/stat; nil for one that has ended and waits for its parent to notice.
func parseStat(pid int, line string) *process {
	from, to := strings.IndexByte(line, '('), strings.LastIndexByte(line, ')') // the name can have both
	if from < 0 || to < from {
		return nil
	}
	f := strings.Fields(line[to+1:])
	if len(f) < 20 || f[0] == "Z" || f[0] == "X" {
		return nil
	}
	parent, _ := strconv.Atoi(f[1])
	user, _ := strconv.Atoi(f[11])
	system, _ := strconv.Atoi(f[12])
	return &process{pid: pid, parent: parent, name: line[from+1 : to], start: f[19],
		cpu: time.Duration(user+system) * 10 * time.Millisecond}
}

// startKnown: Claude Code writes a process's start as the system does.
func startKnown(start string) bool {
	_, err := strconv.ParseInt(start, 10, 64)
	return err == nil
}

// memory is what a process has for itself, in memory or swapped out; not the program's file and
// libraries, which several can share.
func memory(p *process) (n int64) {
	data, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", p.pid))
	for line := range strings.Lines(string(data)) {
		key, v, _ := strings.Cut(line, ":")
		if key == "RssAnon" || key == "RssShmem" || key == "VmSwap" {
			kb, _ := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(v), " kB"), 10, 64)
			n += kb << 10
		}
	}
	return n
}

func arguments(pid int) (out []string) {
	data, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	for _, a := range bytes.Split(bytes.TrimSuffix(data, []byte{0}), []byte{0}) {
		out = append(out, string(a))
	}
	return out
}

func environment(pid int) map[string]string {
	data, _ := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
	out := map[string]string{}
	for _, e := range bytes.Split(data, []byte{0}) {
		if k, v, ok := strings.Cut(string(e), "="); ok {
			out[k] = v
		}
	}
	return out
}

// settled is whether it runs for long already.
func (p *process) settled() bool {
	start, _ := strconv.ParseInt(p.start, 10, 64)
	var up syscall.Sysinfo_t
	return syscall.Sysinfo(&up) == nil && time.Duration(up.Uptime)*time.Second-time.Duration(start)*10*time.Millisecond > settles
}

// orphan is whether the system is its parent, as that of services and of what was detached: the
// user's systemd, or the first process.
func (p *process) orphan(parent *process) bool {
	return p.parent == 1 || parent != nil && parent.name == "systemd"
}

// origin is where it comes from; false: it is not itself yet.
func (p *process) origin() (o origin, ok bool) {
	if strings.HasPrefix(p.name, "(") { // systemd, about to become the program
		return o, false
	}
	var st syscall.Stat_t
	if syscall.Stat("/proc/"+strconv.Itoa(p.pid), &st) != nil || int(st.Uid) != os.Getuid() {
		return o, true // not the user's
	}
	if p.name == "terminus" || p.name == "claude-terminus" || p.name == own() {
		return o, true // an app of its own, whoever started it
	}
	if o = startedBy(environment(p.pid)); o.session != "" {
		return o, true
	}
	group, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", p.pid))
	if temporary(string(group), func(unit string) bool {
		_, err := os.Stat(filepath.Join(fmt.Sprintf("/run/user/%d/systemd/transient", os.Getuid()), unit))
		return err == nil
	}) {
		o.folder, _ = os.Readlink(fmt.Sprintf("/proc/%d/cwd", p.pid))
	}
	return o, true
}
