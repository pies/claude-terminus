package ui

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"terminus/internal/claude"
	"terminus/internal/running"
	"terminus/internal/server"
	"terminus/internal/todo"
)

// TestLeaks makes and throws away what comes and goes in a long run, and fails when memory
// stays behind. It opens windows and takes a while, so it runs only when asked for:
//
//	TERMINUS_LEAKS=1 go test ./internal/ui -run 'TestLeaks/todo' -v
func TestLeaks(t *testing.T) {
	if os.Getenv("TERMINUS_LEAKS") == "" {
		t.Skip("set TERMINUS_LEAKS=1 to run it; it needs a display")
	}
	// Nothing of the user's, and no Claude Code.
	home := t.TempDir()
	for _, v := range []string{"HOME", "XDG_STATE_HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME"} {
		t.Setenv(v, home)
	}
	before := claude.Home
	claude.Home = home
	defer func() { claude.Home = before }()
	t.Setenv("PATH", "")
	t.Setenv("TERMINUS_NO_FEED", "1")
	choose()
	startServer = func() error { go server.Run(); return nil } // it goes on until the tests are over
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	application := adw.NewApplication("local.pies.TerminusLeaks", gio.ApplicationNonUnique)
	if err := application.Register(t.Context()); err != nil {
		t.Fatal(err)
	}
	a := NewApp(application)
	a.style = NewStyle()
	addIcons()
	win := gtk.NewWindow()
	win.SetDefaultSize(1100, 800)
	tabs := adw.NewTabView()
	win.SetChild(tabs)
	c := NewConversation("leaks", home, "", "", false)
	tabs.Append(c)
	win.Present()
	spin(400 * time.Millisecond)

	const words = "Some **bold** text with `code` and a [link](https://example.com) that goes on for a while. "
	shown := func(w gtk.Widgetter) { // in the conversation, for a moment
		c.list.Append(w)
		spin(3 * time.Millisecond)
	}
	gone := func(w gtk.Widgetter) {
		c.list.Remove(w)
		takeApart(w)
	}
	tool := func() *toolRow {
		return newToolRow(&claude.Activity{ID: "t", Name: "Bash", Time: "12:00", Input: claude.Args{"command": "ls -la"},
			Text: strings.Repeat("a line of output\n", 60)}, home)
	}
	n := 0
	var list *todoView
	var runs *runningView
	var strip *pane
	for _, test := range []struct {
		name string
		step func()
	}{
		{"text", func() {
			r := newTextRow(strings.Repeat(words, 5), home, "12:00")
			shown(r)
			gone(r)
		}},
		{"tool", func() {
			r := tool()
			shown(r)
			gone(r)
		}},
		{"opentool", func() {
			r := tool()
			c.list.Append(r)
			r.expander.SetExpanded(true)
			spin(3 * time.Millisecond)
			gone(r)
		}},
		{"picture", func() {
			n++
			r := userRow("look", []string{testPicture(n)}, home)
			shown(r)
			gone(r)
		}},
		{"bar", func() {
			c.S.Turns++
			c.S.ContextUsed += 1000
			c.bar.update()
			spin(time.Millisecond)
		}},
		{"conversation", func() {
			n++
			d := NewConversation(fmt.Sprint("leaks", n), home, "", "", false)
			for range 5 {
				d.addPrompt("Do it", nil)
				d.add(newTextRow(words, home, "12:00"))
				d.add(tool())
			}
			closeTab(tabs, d, func() { d.Close() })
		}},
		{"file", func() {
			path := filepath.Join(home, "main.go")
			os.WriteFile(path, []byte("package main\n\n"+strings.Repeat("func f() { println(1) }\n", 300)), 0o600)
			f := newFileView(path, home)
			closeTab(tabs, f, func() { (&Window{app: a}).drop(f) })
		}},
		{"tabbar", func() { // tabs in groups come and go in a window
			if strip == nil {
				w := a.newWindow()
				w.Present()
				strip = w.firstPane()
				os.WriteFile(filepath.Join(home, "a.txt"), []byte("a"), 0o600)
				strip.restore(tabState{File: filepath.Join(home, "a.txt"), Cwd: home})
			}
			g := strip.win.newGroup()
			for range 3 {
				strip.restore(tabState{File: filepath.Join(home, "a.txt"), Cwd: home, Group: g.ID})
			}
			for i := 0; i < 50 && (strip.bar.due || len(strip.bar.tabs) != 4); i++ {
				spin(20 * time.Millisecond)
			}
			if len(strip.win.groups()) != 1 || len(strip.bar.tabs) != 4 {
				t.Fatalf("%d groups, %d tabs", len(strip.win.groups()), len(strip.bar.tabs))
			}
			a.fold(g, n%2 == 0)
			n++
			for _, f := range strip.tabs()[1:] {
				strip.view.ClosePage(strip.view.Page(f))
			}
			for i := 0; i < 50 && (strip.bar.due || len(strip.bar.tabs) != 1); i++ {
				spin(20 * time.Millisecond)
			}
			a.closedTabs = nil
			delete(a.groups, g.ID)
		}},
		{"running", func() {
			if runs == nil {
				w := a.newWindow()
				w.Present()
				runs = w.runs
			}
			var all []*running.Session // others each time, and some that stay
			for i := range 20 {
				s := &running.Session{Pid: i + 1, ID: fmt.Sprint(i), Cwd: home, App: running.Terminal, CPU: float64(n % 90)}
				if i%2 == 0 {
					n++
					s.Pid = 1000 + n
				}
				all = append(all, s)
			}
			for _, s := range all {
				for p := range 1 + n%5 {
					s.Processes = append(s.Processes, running.Process{Pid: p, Depth: p, Command: fmt.Sprint("command ", n)})
				}
			}
			runs.fill(all)
			for _, r := range runs.rows {
				r.open = true
				r.showProcesses()
			}
			spin(10 * time.Millisecond)
		}},
		{"preferences", func() {
			if a.vault == nil {
				a.vault = &vaultSettings{}
			}
			if a.active() == nil {
				a.newWindow().Present()
				spin(300 * time.Millisecond)
			}
			d, keys := a.preferences()
			keys.build()
			d.SetVisiblePageName("Inbox") // which builds it
			spin(5 * time.Millisecond)
			for end := time.Now().Add(3 * time.Second); len(keys.fill) < 30; {
				if time.Now().After(end) {
					t.Fatalf("the shortcuts are not there: %d", len(keys.fill))
				}
				spin(5 * time.Millisecond)
			}
			d.ForceClose()
			spin(5 * time.Millisecond)
		}},
		{"notices", func() {
			if a.active() == nil {
				a.newWindow().Present()
				spin(300 * time.Millisecond)
			}
			var all []server.Notice
			for i := range 20 {
				all = append(all, server.Notice{ID: fmt.Sprint("event/l/", i), Kind: "event", Title: "Call the bank", Body: words, List: "l", Task: fmt.Sprint(i), Shown: true, At: time.Unix(int64(i), 0)})
			}
			w := a.active()
			a.takeNotices(&a.link, all)
			w.bell.Popup()
			spin(10 * time.Millisecond)
			a.takeNotices(&a.link, all[:7])
			spin(5 * time.Millisecond)
			w.bell.Popdown()
			spin(5 * time.Millisecond)
			a.takeNotices(&a.link, nil)
		}},
		{"todo", func() {
			if list == nil {
				todo.SetFile(filepath.Join(home, "todo.md"))
				a.todoConfig = nil // it knew of none
				for i := range 30 {
					text := fmt.Sprintf("Task %d | Its details, https://example.com/%d", i, i)
					if todo.CLI([]string{"add", text}, home, io.Discard, os.Stderr) != 0 {
						t.Fatal("no task was added")
					}
				}
				w := a.newWindow()
				if list = w.newTodoView(); list == nil {
					t.Fatal("no To Do list")
				}
				w.SetContent(list)
				w.Present()
				for end := time.Now().Add(5 * time.Second); widgetsIn(list.body) < 150 && time.Now().Before(end); {
					spin(100 * time.Millisecond) // the server sends it
					list.render()
				}
				if n := widgetsIn(list.body); n < 150 {
					t.Fatalf("To Do shows no tasks: %d widgets", n)
				}
			}
			list.shown = "" // else it sees that nothing changed
			list.render()
			spin(10 * time.Millisecond)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			run := func(d time.Duration) (times int) {
				for end := time.Now().Add(d); time.Now().Before(end); times++ {
					test.step()
				}
				spin(1200 * time.Millisecond)   // closed tabs are taken apart after a second
				if test.name == "preferences" { // many widgets in each other, which go one by one
					spin(4 * time.Second)
					for range 20 {
						runtime.GC()
						spin(60 * time.Millisecond)
					}
				}
				return times
			}
			run(3 * time.Second) // caches fill up
			objects, inC := settled()
			// C's caches go on growing for a while, a leak doesn't stop: it is in every part.
			for part := range 7 {
				times := run(4 * time.Second)
				objects2, inC2 := settled()
				perObjects, perC := float64(objects2-objects)/float64(times), float64(inC2-inC)/float64(times)
				t.Logf("%d times, each leaves %.1f Go objects and %.1f KB in C", times, perObjects, perC/1024)
				if perObjects < leakObjects && perC < leakBytes {
					return
				}
				if part == 6 {
					t.Error("a leak: `terminus debug heap` and `terminus debug widgets` help to find what holds it")
				}
				objects, inC = objects2, inC2
			}
		})
	}
}

// What each round may leave: the numbers are never quite still.
const (
	leakObjects = 30
	leakBytes   = 16 << 10
)

func spin(d time.Duration) {
	for end := time.Now().Add(d); time.Now().Before(end); {
		if !glib.MainContextDefault().Iteration(false) {
			time.Sleep(time.Millisecond)
		}
	}
}

// settled is the memory in use once what can go is gone: a widget takes some rounds.
func settled() (objects, inC int64) {
	for range 6 {
		runtime.GC()
		spin(60 * time.Millisecond)
	}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapObjects), int64(cMemory())
}

func closeTab(tabs *adw.TabView, w gtk.Widgetter, closed func()) {
	page := tabs.Append(w)
	tabs.SetSelectedPage(page)
	spin(60 * time.Millisecond)
	tabs.ClosePage(page)
	closed()
	spin(20 * time.Millisecond)
}

func testPicture(n int) string {
	m := image.NewGray(image.Rect(0, 0, 400, 300))
	for i := range m.Pix {
		m.Pix[i] = uint8(i * n)
	}
	var b bytes.Buffer
	png.Encode(&b, m)
	return base64.StdEncoding.EncodeToString(b.Bytes())
}
