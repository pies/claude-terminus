package ui

import (
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"syscall"
	"time"

	"claude-terminus/internal/bugs"
)

// watchMemory gives freed memory back to the system every few minutes (C's allocator keeps it
// otherwise: hundreds of megabytes after some tabs were closed), and logs once an hour how much
// the app has. `pkill -USR1 -x claude-terminus` writes what Go keeps to reports/heap.pprof, for
// `go tool pprof`; with GOTK4_DEBUG=profile-objects also the widgets, to reports/widgets.txt.
func watchMemory() {
	go func() {
		ask := make(chan os.Signal, 1)
		signal.Notify(ask, syscall.SIGUSR1)
		tick := time.NewTicker(5 * time.Minute)
		for n := 1; ; n++ {
			select {
			case <-tick.C:
				giveBack()
				if n%12 == 0 {
					logMemory()
				}
			case <-ask:
				writeMemory()
			}
		}
	}()
}

func logMemory() {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	slog.Info("memory", "go_mb", m.HeapAlloc>>20, "go_objects", m.HeapObjects, "c_mb", cMemory())
}

func writeMemory() {
	for range 3 { // widgets take a few rounds: each frees what it kept
		runtime.GC()
		time.Sleep(200 * time.Millisecond)
	}
	logMemory()
	write := func(profile, name string, debug int) {
		p := pprof.Lookup(profile)
		if p == nil {
			return
		}
		f, err := os.OpenFile(filepath.Join(bugs.Dir(), name), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			slog.Error("memory", "error", err)
			return
		}
		defer f.Close()
		p.WriteTo(f, debug)
	}
	write("heap", "heap.pprof", 0)
	write("gotk4-object-box", "widgets.txt", 1)
}
