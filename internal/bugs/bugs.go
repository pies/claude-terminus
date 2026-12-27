// Package bugs keeps a log, and writes a report when the app crashes, hangs or runs into an
// error of its own. Reports stay in a folder: they are sent nowhere.
package bugs

import (
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	keep      = 20               // reports
	hangs     = 10 * time.Second // without a sign of life
	tooSoon   = 30               // seconds: an app that crashes right after its start is not started again
	crashed   = "Claude Terminus crashed"
	timeStyle = "2006-01-02 15:04:05"
)

// Report is about one problem.
type Report struct {
	Title string // in a line
	Text  string // with the title
	Path  string
}

var (
	dir     string
	about   string // the versions
	found   func(*Report)
	started = time.Now()
	mu      sync.Mutex
	known   = map[string]bool{} // titles of errors, reported once
)

// Start sets up the log and the watch, in a folder of its own. f is called with each problem,
// from any goroutine. versions says what the app runs on. again is the program to start after
// a crash ("": none). It returns what happened in the last run and was not shown then.
func Start(folder, versions, again string, f func(*Report)) []*Report {
	dir, about, found = folder, versions, f
	if err := os.MkdirAll(dir, 0o700); err != nil {
		fmt.Fprintln(os.Stderr, "claude-terminus: no reports:", err)
		return nil
	}
	openLog()
	slog.Info("started", "version", Version())
	last := unseen()
	tidy()
	saveMaps()
	time.AfterFunc(20*time.Second, saveMaps) // with what was loaded later
	os.Remove(filepath.Join(dir, "ending"))
	if err := watch(again); err != nil {
		slog.Warn("no watch for crashes", "err", err)
	}
	return last
}

// Ending is called when the app ends as it should: after a crash then, it stays closed.
func Ending() {
	if dir != "" {
		os.WriteFile(filepath.Join(dir, "ending"), nil, 0o600)
		Alive()
		ending.Store(true)
	}
}

// Version is the commit that the app was built from.
func Version() string {
	rev, at, changed := "unknown", "", ""
	if b, ok := debug.ReadBuildInfo(); ok {
		for _, s := range b.Settings {
			switch s.Key {
			case "vcs.revision":
				rev = s.Value[:min(8, len(s.Value))]
			case "vcs.time":
				at = " of " + strings.Split(s.Value, "T")[0]
			case "vcs.modified":
				if s.Value == "true" {
					changed = ", changed since"
				}
			}
		}
	}
	return rev + at + changed
}

// --- crashes ---------------------------------------------------------------------------

// A crash may leave nothing of the app that could still do something, so a shell waits for it:
// Go writes what happened into its pipe, which ends with the app.
const watcher = `cd "$1" || exit; began=$2 again=$3
cat > crash.tmp
[ -s crash.tmp ] || { rm -f crash.tmp; exit; }
at=$(date "+%Y-%m-%d %H:%M:%S")
{ printf '%s\n%s\n' "` + crashed + `" "$at, $(($(date +%s) - began)) seconds after its start"
  printf '%s\n\n' "$4"; cat crash.tmp; printf '\nLog:\n'; tail -n 60 log; } > "$at crash.new"
rm -f crash.tmp
[ -n "$again" ] && [ ! -e ending ] && [ $(($(date +%s) - began)) -ge "$5" ] || exit
sleep 1
exec "$again"`

func watch(again string) error {
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	defer r.Close()
	defer w.Close()
	cmd := exec.Command("/bin/sh", "-c", watcher, "claude-terminus-watch", dir,
		strconv.FormatInt(started.Unix(), 10), again, header(), strconv.Itoa(tooSoon))
	cmd.Stdin, cmd.Stdout, cmd.Stderr = r, os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // Ctrl+C in a terminal is not for it
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	debug.SetTraceback("all")
	return debug.SetCrashOutput(w, debug.CrashOptions{})
}

func header() string { return "Version " + Version() + "\n" + about }

// saveMaps notes where the libraries are, for the address of a crash in one of them.
func saveMaps() {
	if data, err := os.ReadFile("/proc/self/maps"); err == nil {
		os.WriteFile(filepath.Join(dir, "maps"), data, 0o600)
	}
}

var pcLine = regexp.MustCompile(`(?m)^PC=0x([0-9a-f]+).*$`)

// place adds the library and the offset in it to the address of a crash.
func place(text, maps string) string {
	return pcLine.ReplaceAllStringFunc(text, func(line string) string {
		pc, err := strconv.ParseUint(pcLine.FindStringSubmatch(line)[1], 16, 64)
		if err != nil {
			return line
		}
		for _, m := range strings.Split(maps, "\n") { // "start-end r-xp offset device inode path"
			f := strings.Fields(m)
			if len(f) < 6 {
				continue
			}
			a, b, _ := strings.Cut(f[0], "-")
			start, err1 := strconv.ParseUint(a, 16, 64)
			end, err2 := strconv.ParseUint(b, 16, 64)
			offset, err3 := strconv.ParseUint(f[2], 16, 64)
			if err1 == nil && err2 == nil && err3 == nil && start <= pc && pc < end {
				return fmt.Sprintf("%s\nin %s at 0x%x", line, filepath.Base(f[5]), pc-start+offset)
			}
		}
		return line
	})
}

// unseen are the last run's reports that nobody could see.
func unseen() []*Report {
	files, _ := filepath.Glob(filepath.Join(dir, "*.new"))
	maps, _ := os.ReadFile(filepath.Join(dir, "maps"))
	var all []*Report
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		r := &Report{Text: place(string(data), string(maps)), Path: strings.TrimSuffix(path, ".new") + ".txt"}
		r.Title, _, _ = strings.Cut(r.Text, "\n")
		if os.WriteFile(r.Path, []byte(r.Text), 0o600) == nil {
			os.Remove(path)
		}
		all = append(all, r)
	}
	return all
}

func tidy() {
	files, _ := filepath.Glob(filepath.Join(dir, "*.txt")) // the names start with the time
	slices.Sort(files)
	for _, path := range files[:max(0, len(files)-keep)] {
		os.Remove(path)
	}
}

// --- errors ----------------------------------------------------------------------------

// Catch goes after defer: a panic ends what was being done, and not the app.
func Catch() {
	if e := recover(); e != nil {
		Panicked(e, debug.Stack())
	}
}

// Panicked reports an error of the app, the first time.
func Panicked(e any, stack []byte) {
	title := fmt.Sprintf("Error: %v", e)
	title, _, _ = strings.Cut(title, "\n")
	slog.Error("panic", "what", title)
	at := title + where(string(stack))
	mu.Lock()
	again := known[at]
	known[at] = true
	mu.Unlock()
	if !again {
		write("error", title, string(stack), true)
	}
}

// where is the line of the app that a stack is about: below the panic, the first of ours.
func where(stack string) string {
	if _, after, ok := strings.Cut(stack, "\npanic("); ok {
		stack = after
	}
	ours := false
	for _, l := range strings.Split(stack, "\n") {
		// A line with the function is followed by one with its file, whose folder can have any name.
		if ours && strings.Contains(l, ".go:") {
			file, _, _ := strings.Cut(strings.TrimSpace(l), " ")
			return " (" + filepath.Base(file) + ")"
		}
		ours = strings.HasPrefix(l, "claude-terminus/") || strings.HasPrefix(l, "main.")
	}
	return ""
}

func write(kind, title, text string, tell bool) *Report {
	now := time.Now()
	if kind == "error" {
		title += where(text)
	}
	r := &Report{Title: title, Path: filepath.Join(dir, now.Format(timeStyle)+" "+kind+".txt")}
	r.Text = fmt.Sprintf("%s\n%s, %d seconds after its start\n%s\n\n%s\nLog:\n%s\n", title, now.Format(timeStyle),
		int(now.Sub(started).Seconds()), header(), text, Log())
	if !tell { // it is shown when the app goes on, or at its next start
		r.Path = strings.TrimSuffix(r.Path, ".txt") + ".new"
	}
	if dir != "" {
		if err := os.WriteFile(r.Path, []byte(r.Text), 0o600); err != nil {
			slog.Warn("cannot write a report", "err", err)
		}
	}
	if tell && found != nil {
		found(r)
	}
	return r
}

// --- hanging ---------------------------------------------------------------------------

var (
	beat   atomic.Int64 // when there was a sign of life last, after the start
	ending atomic.Bool
)

// Paused says whether the main loop waits for a good reason, such as an open macOS menu
// (macOS runs its own loop meanwhile). That time does not count.
var Paused = func() bool { return false }

// Alive is called by the main loop every few seconds.
func Alive() { beat.Store(int64(time.Since(started))) }

// WatchLoop notices when the main loop stands still. (The clock stands still too while the
// computer sleeps.)
func WatchLoop() {
	Alive()
	go func() {
		var r *Report
		var since time.Duration
		for !ending.Load() {
			time.Sleep(time.Second)
			if r == nil && Paused() {
				Alive()
				continue
			}
			last := time.Duration(beat.Load())
			switch still := time.Since(started) - last; {
			case r == nil && still > hangs:
				buf := make([]byte, 1<<20)
				buf = buf[:runtime.Stack(buf, true)]
				slog.Error("the app does not respond")
				r, since = write("hang", "Claude Terminus stopped responding", string(buf), false), last
			case r != nil && last > since:
				path := strings.TrimSuffix(r.Path, ".new") + ".txt"
				old := r.Title
				r.Title = fmt.Sprintf("Claude Terminus did not respond for %d seconds", int((last - since).Seconds()))
				r.Text = strings.Replace(r.Text, old, r.Title, 1)
				if os.WriteFile(path, []byte(r.Text), 0o600) == nil {
					os.Remove(r.Path)
				}
				r.Path = path
				slog.Info(r.Title)
				if found != nil {
					found(r)
				}
				r = nil
			}
		}
	}()
}

// Dir is the folder of the reports.
func Dir() string { return dir }
