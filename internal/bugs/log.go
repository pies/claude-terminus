package bugs

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
)

const (
	logSize  = 1 << 20 // then a new one starts; the one before is kept
	logLines = 60      // in a report
)

// handler writes the log to a file and, for the journal, to the standard error output. GTK's
// messages come here too.
type handler struct {
	mu    sync.Mutex
	file  *os.File
	size  int64
	lines []string
	last  string
	times int
	seen  map[string]bool
}

var theLog = &handler{seen: map[string]bool{}}

func openLog() {
	theLog.open()
	slog.SetDefault(slog.New(theLog))
}

func (h *handler) open() {
	path := filepath.Join(dir, "log")
	if st, err := os.Stat(path); err == nil && st.Size() > logSize {
		os.Rename(path, path+".old")
	}
	h.file, _ = os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	h.size = 0
	if h.file != nil {
		if st, err := h.file.Stat(); err == nil {
			h.size = st.Size()
		}
	}
}

// Log is its end.
func Log() string {
	theLog.mu.Lock()
	defer theLog.mu.Unlock()
	return strings.Join(theLog.lines, "\n")
}

func (h *handler) Enabled(_ context.Context, l slog.Level) bool { return l >= slog.LevelInfo }
func (h *handler) WithAttrs([]slog.Attr) slog.Handler           { return h }
func (h *handler) WithGroup(string) slog.Handler                { return h }

func (h *handler) Handle(_ context.Context, r slog.Record) error {
	domain, attrs := "", ""
	r.Attrs(func(a slog.Attr) bool {
		switch a.Key {
		case "glib_domain":
			domain = a.Value.String()
		case "priority", "code_file", "code_line", "code_func", "syslog_identifier": // GLib's
		default:
			attrs += fmt.Sprintf(" %s=%v", a.Key, a.Value)
		}
		return true
	})
	if domain != "" {
		if r.Level < slog.LevelWarn { // about Vulkan's drivers, at every start
			return nil
		}
		domain += ": "
	}
	what := fmt.Sprintf("%s %s%s%s", r.Level, domain, r.Message, attrs)
	h.mu.Lock()
	defer h.mu.Unlock()
	if what == h.last {
		h.times++
		return nil
	}
	if h.times > 0 {
		h.write(fmt.Sprintf("%s (that %d times more)", r.Time.Format(timeStyle), h.times))
	}
	h.last, h.times = what, 0
	h.write(r.Time.Format(timeStyle) + " " + what)
	if domain != "" && r.Level >= slog.LevelError && !h.seen[r.Message] && len(h.seen) < 50 {
		h.seen[r.Message] = true
		h.write(ours(string(debug.Stack()))) // what we did when GTK complained
	}
	return nil
}

func (h *handler) write(text string) {
	if text == "" {
		return
	}
	for _, l := range strings.Split(text, "\n") {
		h.lines = append(h.lines, l)
	}
	h.lines = h.lines[max(0, len(h.lines)-logLines):]
	fmt.Fprintln(os.Stderr, text)
	if h.file != nil {
		n, _ := fmt.Fprintln(h.file, text)
		if h.size += int64(n); h.size > logSize {
			h.file.Close()
			h.open()
		}
	}
}

// ours are the app's own lines of a stack.
func ours(stack string) string {
	var out []string
	for _, l := range strings.Split(stack, "\n") {
		if strings.HasPrefix(l, "\t") && strings.Contains(l, "claude-terminus/") && !strings.Contains(l, "internal/bugs/") {
			l, _, _ = strings.Cut(strings.TrimSpace(l), " ")
			out = append(out, "    at "+l[strings.LastIndex(l, "claude-terminus/")+len("claude-terminus/"):])
		}
	}
	return strings.Join(out, "\n")
}
