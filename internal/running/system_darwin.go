package running

import (
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const nameMax = 1 << 10

const columns = "pid=,ppid=,rss=,time=,lstart=,comm="

func processes() (out []*process) {
	data, _ := exec.Command("/bin/ps", "-axo", columns).Output()
	for line := range strings.Lines(string(data)) {
		if p := parsePS(line); p != nil {
			out = append(out, p)
		}
	}
	return out
}

func find(pid int) *process {
	data, _ := exec.Command("/bin/ps", "-o", columns, "-p", strconv.Itoa(pid)).Output()
	return parsePS(string(data))
}

// parsePS reads "12 1 2048 0:07.12 Sat Dec 27 10:00:00 2026 /Applications/A B.app/…/A B".
func parsePS(line string) *process {
	f := strings.Fields(line)
	if len(f) < 10 || f[9] == "<defunct>" {
		return nil
	}
	pid, _ := strconv.Atoi(f[0])
	parent, _ := strconv.Atoi(f[1])
	kb, _ := strconv.ParseInt(f[2], 10, 64)
	return &process{pid: pid, parent: parent, name: filepath.Base(strings.Join(f[9:], " ")), start: strings.Join(f[4:9], " "),
		cpu: parseTime(f[3]), resident: kb << 10}
}

// parseTime reads "7:12.34", or with hours or days before it.
func parseTime(s string) time.Duration {
	days, rest, ok := strings.Cut(s, "-")
	if !ok {
		days, rest = "0", s
	}
	d, _ := strconv.Atoi(days)
	seconds := 0.0
	for _, part := range strings.Split(rest, ":") {
		n, _ := strconv.ParseFloat(part, 64)
		seconds = seconds*60 + n
	}
	return time.Duration(d)*24*time.Hour + time.Duration(seconds*float64(time.Second))
}

// startKnown: Claude Code may write a process's start in another way than ps.
func startKnown(string) bool { return false }

func memory(p *process) int64 { return p.resident }

func arguments(pid int) []string {
	data, _ := exec.Command("/bin/ps", "-ww", "-o", "args=", "-p", strconv.Itoa(pid)).Output()
	return strings.Fields(string(data))
}

// environment is what ps shows of it, after the arguments: nothing for programs that macOS protects.
func environment(pid int) map[string]string {
	data, _ := exec.Command("/bin/ps", "-Eww", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
	out := map[string]string{}
	for _, e := range strings.Fields(string(data)) {
		if k, v, ok := strings.Cut(e, "="); ok {
			out[k] = v
		}
	}
	return out
}

// settled is whether it runs for long already.
func (p *process) settled() bool {
	start, err := time.ParseInLocation("Mon Jan 2 15:04:05 2006", p.start, time.Local)
	return err == nil && time.Since(start) > settles
}

// orphan is whether launchd is its parent: that of what was detached.
func (p *process) orphan(*process) bool { return p.parent == 1 }

func (p *process) origin() (origin, bool) {
	if p.name == "terminus" || p.name == own() {
		return origin{}, true
	}
	return startedBy(environment(p.pid)), true
}
