// Package inspect answers `terminus debug`: what the running app uses its memory and CPU for.
// It is on a socket of its own, not on D-Bus, so that it answers while the window is frozen.
package inspect

import (
	"bufio"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync"
	"time"
)

// App is what the app tells about itself. Only UI runs in the main loop.
type App struct {
	Version string
	Dir     string                         // for the profiles
	CMemory func() int                     // of GTK and other C code, in MB (0: not known)
	UI      func(answer func(tabs string)) // calls answer from the main loop
}

var started = time.Now()

// Socket is where the app listens, in its state folder.
func Socket(state string) string { return filepath.Join(state, "claude-terminus", "debug.sock") }

// Serve answers on the socket, until the app ends.
func Serve(path string, a App) error {
	os.Remove(path) // of a run that crashed: there is one app at a time
	l, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	os.Chmod(path, 0o600)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go a.serve(c.(*net.UnixConn))
		}
	}()
	return nil
}

func (a App) serve(c *net.UnixConn) {
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	in := bufio.NewReader(c)
	line, err := in.ReadString('\n')
	if err != nil {
		return
	}
	c.SetReadDeadline(time.Time{})
	f := append(strings.Fields(line), "", "")
	switch f[0] {
	case "status":
		fmt.Fprint(c, a.status())
	case "cpu":
		n, _ := strconv.Atoi(f[1])
		answer(c, func() (string, error) { return a.cpu(time.Duration(min(max(n, 1), 600)) * time.Second) })
	case "heap":
		answer(c, a.heap)
	case "widgets":
		answer(c, a.widgets)
	case "stacks":
		fmt.Fprint(c, stacks())
	case "trace": // the other side may look into this process while it is connected
		undo, err := allowTrace(c)
		if err != nil {
			fmt.Fprintln(c, "error:", err)
			return
		}
		defer undo()
		fmt.Fprintln(c, "pid", os.Getpid())
		in.ReadString('\n')
	default:
		fmt.Fprintln(c, "error: this version of the app does not know", strconv.Quote(f[0]))
	}
}

func answer(c net.Conn, f func() (string, error)) {
	text, err := f()
	if err != nil {
		fmt.Fprintln(c, "error:", err)
		return
	}
	fmt.Fprintln(c, text)
}

func (a App) status() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Version %s, process %d, running for %s\n\n", a.Version, os.Getpid(), time.Since(started).Round(time.Second))
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	b.WriteString("Memory   ")
	if mb := resident(); mb > 0 {
		fmt.Fprintf(&b, "%d MB in all; ", mb)
	}
	fmt.Fprintf(&b, "Go %d MB in %d objects", m.HeapAlloc>>20, m.HeapObjects)
	if mb := a.CMemory(); mb > 0 {
		fmt.Fprintf(&b, "; GTK and other C code %d MB", mb)
	}
	fmt.Fprintf(&b, "\nCPU      %s\n", use(time.Second))
	b.WriteString(freezes.String())
	b.WriteString("\n" + a.tabs())
	return b.String()
}

func (a App) tabs() string {
	got := make(chan string, 1)
	a.UI(func(tabs string) { got <- tabs })
	select {
	case s := <-got:
		return s
	case <-time.After(3 * time.Second):
		return "The window is frozen: no answer in 3 seconds. It is in " + doing() + "\n"
	}
}

// use says how busy the main thread, and all the others, are.
func use(d time.Duration) string {
	main0, all0, ok := times()
	time.Sleep(d)
	main1, all1, _ := times()
	if !ok {
		return "not known on this system"
	}
	part := func(t time.Duration) float64 { return 100 * t.Seconds() / d.Seconds() }
	return fmt.Sprintf("the window's thread %.0f%%, the others %.0f%% (over %s)", part(main1-main0), part((all1-main1)-(all0-main0)), d)
}

var profiling sync.Mutex

func (a App) cpu(d time.Duration) (string, error) {
	if !profiling.TryLock() {
		return "", fmt.Errorf("a CPU profile is being made already")
	}
	defer profiling.Unlock()
	f, err := a.create("cpu.pprof")
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err := pprof.StartCPUProfile(f); err != nil {
		return "", err
	}
	text := use(d)
	pprof.StopCPUProfile()
	return f.Name() + "\n" + text, nil
}

func (a App) heap() (string, error) {
	for range 3 { // widgets take a few rounds: each frees what it kept
		runtime.GC()
		time.Sleep(200 * time.Millisecond)
	}
	return a.profile("heap", "heap.pprof", 0)
}

func (a App) widgets() (string, error) {
	if pprof.Lookup("gotk4-object-box") == nil || !strings.Contains(os.Getenv("GOTK4_DEBUG"), "profile-objects") {
		return "", fmt.Errorf("the app has to be started with GOTK4_DEBUG=profile-objects for this")
	}
	a.heap()
	return a.profile("gotk4-object-box", "widgets.pprof", 0)
}

func (a App) profile(name, file string, debug int) (string, error) {
	f, err := a.create(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return f.Name(), pprof.Lookup(name).WriteTo(f, debug)
}

func (a App) create(name string) (*os.File, error) {
	return os.OpenFile(filepath.Join(a.Dir, name), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
}

// LogMemory notes in the log what the app uses.
func (a App) LogMemory() {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	n, longest := freezes.count()
	slog.Info("memory", "all_mb", resident(), "go_mb", m.HeapAlloc>>20, "go_objects", m.HeapObjects, "c_mb", a.CMemory(),
		"freezes", n, "longest", longest)
}
