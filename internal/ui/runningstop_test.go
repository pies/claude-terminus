package ui

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gio/v2"

	"claude-terminus/internal/claude"
)

// TestRunningStop shows a session of its own in Running, folds the tree, and stops the session.
// Its reader sees a folder of the test only. It opens a window, so it runs only when asked for.
func TestRunningStop(t *testing.T) {
	if os.Getenv("TERMINUS_LEAKS") == "" {
		t.Skip("set TERMINUS_LEAKS=1 to run it; it needs a display")
	}
	home := t.TempDir()
	for _, v := range []string{"HOME", "XDG_STATE_HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME"} {
		t.Setenv(v, home)
	}
	before := claude.Home
	claude.Home = home
	defer func() { claude.Home = before }()
	t.Setenv("PATH", "")
	t.Setenv("TERMINUS_NO_FEED", "1")
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	cmd := exec.Command("/bin/sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { cmd.Wait(); close(ended) }()
	defer cmd.Process.Kill()
	dir := t.TempDir()
	pid := cmd.Process.Pid
	data, _ := json.Marshal(map[string]any{"pid": pid, "sessionId": "x", "cwd": home, "name": "Mine", "status": "idle",
		"startedAt": time.Now().UnixMilli()})
	if err := os.WriteFile(filepath.Join(dir, fmt.Sprint(pid, ".json")), data, 0o600); err != nil {
		t.Fatal(err)
	}

	application := adw.NewApplication("local.pies.ClaudeTerminusRunning", gio.ApplicationNonUnique)
	if err := application.Register(t.Context()); err != nil {
		t.Fatal(err)
	}
	a := NewApp(application)
	a.style = NewStyle()
	addIcons()
	w := a.newWindow()
	w.Present()
	v := w.runs
	v.reader.Dir = dir
	w.tools.show("running")
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(8 * time.Second); !ok(); {
			if time.Now().After(end) {
				t.Fatal("not in time: " + what)
			}
			spin(20 * time.Millisecond)
		}
	}
	until("the session shows", func() bool { return len(v.rows) == 1 })
	r := v.rows[0]
	if r.s.Pid != pid || r.title.Text() != "Mine" || len(v.groups) != 2 {
		t.Fatalf("%+v, %d groups", r.s, len(v.groups))
	}
	v.folded[r.s.Host] = true
	v.fold()
	if r.Visible() {
		t.Error("it shows in a folded computer")
	}
	v.folded[r.s.Host] = false
	v.fold()
	if !r.Visible() {
		t.Error("it doesn't show again")
	}
	r.stop.Activate()
	until("it ended", func() bool {
		select {
		case <-ended:
			return true
		default:
			return false
		}
	})
	until("its row is gone", func() bool { return len(v.rows) == 0 && len(v.groups) == 0 && v.empty.Visible() })
}
