package inspect

import (
	"fmt"
	"log/slog"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	Frozen = 250 * time.Millisecond // a window that stands still this long is noticed
	logged = 200                    // freezes in one run; the rest are only counted
)

type freeze struct {
	at   time.Time
	long time.Duration
	in   string
}

type freezeList struct {
	mu      sync.Mutex
	n       int
	longest time.Duration
	last    []freeze // the latest ten
}

var freezes freezeList

func (l *freezeList) add(f freeze) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.n++
	l.longest = max(l.longest, f.long)
	l.last = append(l.last, f)
	l.last = l.last[max(0, len(l.last)-10):]
	if l.n <= logged {
		slog.Info("the window froze", "ms", f.long.Milliseconds(), "in", f.in)
	}
}

func (l *freezeList) count() (int, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.n, l.longest.Round(10 * time.Millisecond)
}

// Freezes tells of the window's freezes since the start.
func Freezes() string { return freezes.String() }

func (l *freezeList) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.n == 0 {
		return "Freezes  none\n"
	}
	s := fmt.Sprintf("Freezes  %d of more than %s, the longest %s; the latest:\n", l.n, Frozen, l.longest.Round(10*time.Millisecond))
	for _, f := range l.last {
		s += fmt.Sprintf("  %s  %5d ms  %s\n", f.at.Format("Jan 2 15:04:05"), f.long.Milliseconds(), f.in)
	}
	return s
}

// Loop is the main loop, as its watcher sees it.
type Loop struct {
	Busy  func() time.Duration        // for how long it has been at one thing (0: it waits for events)
	Ended func() (int, time.Duration) // how many times it was busy for longer than Frozen, and how long the last time
	Wait  func()                      // returns once it is busy: the watcher costs nothing before
}

// WatchFreezes notes when the main loop does one thing for long, and what.
func WatchFreezes(l Loop) {
	go func() {
		seen, in, before := 0, "", time.Duration(0)
		for {
			time.Sleep(100 * time.Millisecond)
			if n, long := l.Ended(); n > seen {
				if in == "" {
					in = "(not caught)"
				}
				freezes.add(freeze{time.Now(), long, in})
				seen, in = n, ""
			}
			now := l.Busy()
			if now < before { // that was something else, and short
				in = ""
			}
			if in == "" && now > Frozen/2 { // early: it may end before the next look
				in = doing()
			}
			if before = now; now == 0 {
				l.Wait()
			}
		}
	}()
}

// stacks are what all goroutines do.
func stacks() string {
	buf := make([]byte, 4<<20)
	return string(buf[:runtime.Stack(buf, true)])
}

func doing() string { return inApp(stacks()) }

// inApp is what the main goroutine does, in a line: the GTK function it called, and the
// app's functions that led there, the innermost first.
func inApp(stacks string) string {
	_, s, ok := strings.Cut("\n\n"+stacks, "\n\ngoroutine 1 [")
	if !ok {
		return "(unknown)"
	}
	s, _, _ = strings.Cut(s, "\n\n")
	c, ours := "", []string{}
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(line, "\t") || strings.HasPrefix(line, "created by ") {
			continue
		}
		if i := strings.LastIndex(line, "("); i > 0 {
			line = line[:i] // the arguments
		}
		if _, name, ok := strings.Cut(line, "._Cfunc_"); ok && c == "" && len(ours) == 0 {
			c = name
		}
		if name, ok := strings.CutPrefix(line, "claude-terminus/internal/"); ok && len(ours) < 6 {
			ours = append(ours, name)
		}
	}
	if len(ours) == 0 {
		return "GTK's own work, such as layout and drawing"
	}
	if c != "" {
		ours = append([]string{c}, ours...)
	}
	return strings.Join(ours, " < ")
}
