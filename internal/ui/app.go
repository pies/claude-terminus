package ui

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"iter"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	glibv2 "github.com/diamondburned/gotk4/pkg/glib/v2"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/project"
)

// App has the windows and remembers their tabs for the next start.
type App struct {
	publishing bool
	published  string
	*adw.Application
	style   *Style
	windows []*Window
	byTab   map[uintptr]tab // by its widget
	account string          // of new tabs outside projects
	closed  []windowState   // projects, the last closed first
	saved   []byte
	saving  bool
	frozen  bool // quitting: what is saved stays
	waits   []func()
	usage   map[string]*usage // by account
	dropOn  *pane             // a tab was dropped on its conversation
}

// tabState is a conversation, or a file if that is set.
type tabState struct {
	ID      string `json:"id,omitempty"`
	File    string `json:"file,omitempty"`
	Cwd     string `json:"cwd"`
	Account string `json:"account,omitempty"`
	Model   string `json:"model,omitempty"`
	Mode    string `json:"mode,omitempty"`
	Title   string `json:"title,omitempty"`
}

type windowState struct {
	ID        string           `json:"id,omitempty"`
	Project   *project.Project `json:"project,omitempty"`
	Closed    int64            `json:"closed,omitempty"` // when
	Width     int              `json:"width"`
	Height    int              `json:"height"`
	Maximized bool             `json:"maximized,omitempty"`
	Layout    *layoutState     `json:"layout,omitempty"`
	// Before there were splits:
	Selected int        `json:"selected,omitempty"`
	Tabs     []tabState `json:"tabs,omitempty"`
}

type state struct {
	Account string        `json:"account,omitempty"`
	Zoom    float64       `json:"zoom,omitempty"`
	Windows []windowState `json:"windows"`
	Closed  []windowState `json:"closed,omitempty"` // projects
}

func stateFile() string { return filepath.Join(claude.StateHome(), "claude-terminus", "state.json") }

var theApp *App // for links, which are in no window while they are made

func NewApp(application *adw.Application) *App {
	theApp = &App{Application: application, byTab: map[uintptr]tab{}, usage: map[string]*usage{}}
	return theApp
}

// Show brings up the windows of last time, or the ones that are open.
func (a *App) Show() *Window {
	first := a.style == nil
	if first {
		a.style = NewStyle()
		addIcons()
		a.actions()
		a.exportStatus()
		var st state
		claude.ReadJSON(stateFile(), &st)
		a.account = st.Account
		a.closed = slices.DeleteFunc(st.Closed, func(ws windowState) bool { return ws.Project == nil })
		if st.Zoom > 0 {
			a.style.SetZoom(st.Zoom)
		}
		for _, ws := range st.Windows {
			if ws.Layout == nil {
				ws.Layout = &layoutState{Tabs: ws.Tabs, Selected: ws.Selected}
			}
			if ws.Layout.tabs() > 0 || ws.Project != nil {
				a.newWindow().restore(ws)
			}
		}
	}
	w := a.active()
	if w == nil {
		w = a.newWindow()
	}
	w.Present()
	if first {
		a.readUsage()
	}
	return w
}

// active is the window in use, or that was in use last.
func (a *App) active() *Window {
	for _, w := range a.windows {
		if w.IsActive() {
			return w
		}
	}
	if last := a.ActiveWindow(); last != nil {
		for _, w := range a.windows {
			if glib.InternObject(w).Native() == glib.InternObject(last).Native() {
				return w
			}
		}
	}
	if len(a.windows) > 0 {
		return a.windows[0]
	}
	return nil
}

var appKeys = map[string][]string{
	"win.new-here": {"<Ctrl><Shift>t"}, "win.launch": {"<Ctrl><Shift>o"}, "win.close-tab": {"<Ctrl><Shift>w"},
	"win.next-tab": {"<Ctrl>Page_Down"}, "win.prev-tab": {"<Ctrl>Page_Up"},
	"win.tab-left": {"<Ctrl><Shift>Page_Up"}, "win.tab-right": {"<Ctrl><Shift>Page_Down"},
	"win.split-left": {"<Ctrl><Shift>l"}, "win.split-right": {"<Ctrl><Shift>r"}, "win.split-down": {"<Ctrl><Shift>d"},
	"win.remove-pane": {"<Ctrl><Shift>g"}, "win.tab-to-other": {"<Ctrl><Shift>m"},
	"win.send-tab-prev": {"<Ctrl><Alt>Page_Up"}, "win.send-tab-next": {"<Ctrl><Alt>Page_Down"},
	"win.focus-left": {"<Alt>Left"}, "win.focus-right": {"<Alt>Right"}, "win.focus-up": {"<Alt>Up"}, "win.focus-down": {"<Alt>Down"},
	"win.swap-left": {"<Alt><Shift>Left"}, "win.swap-right": {"<Alt><Shift>Right"},
	"win.swap-up": {"<Alt><Shift>Up"}, "win.swap-down": {"<Alt><Shift>Down"},
	"app.new-window": {"<Ctrl><Shift>n"}, "win.all-sessions": {"<Ctrl><Shift>s"}, "win.search": {"<Ctrl><Shift>f"}, "win.projects": {"<Ctrl><Shift>p"}, "app.quit": {"<Ctrl><Shift>q"},
	"app.zoom-in": {"<Ctrl>plus", "<Ctrl>equal", "<Ctrl>KP_Add"}, "app.zoom-out": {"<Ctrl>minus", "<Ctrl>KP_Subtract"},
	"app.zoom-reset": {"<Ctrl>0", "<Ctrl>KP_0"},
}

func (a *App) actions() {
	add := func(name string, f func()) {
		act := gio.NewSimpleAction(name, nil)
		act.ConnectActivate(func(*glibv2.Variant) { f() })
		a.AddAction(act)
	}
	add("new-window", func() { w := a.newWindow(); w.Present(); w.launchTab() })
	add("new-project", a.newProject)
	add("quit", a.Quit)
	zoom := func(f func(z float64) float64) func() {
		return func() { a.style.SetZoom(f(a.style.Zoom)); a.Save() }
	}
	add("zoom-in", zoom(func(z float64) float64 { return z * 1.1 }))
	add("zoom-out", zoom(func(z float64) float64 { return z / 1.1 }))
	add("zoom-reset", zoom(func(float64) float64 { return 1 }))
	focus := gio.NewSimpleAction("focus-session", glibv2.NewVariantType("s"))
	focus.ConnectActivate(func(v *glibv2.Variant) {
		if c := a.session(v.String()); c != nil {
			a.focus(c)
		}
	})
	a.AddAction(focus)
	// The request may have been answered meanwhile, and another one may wait: that isn't it.
	allow := gio.NewSimpleAction("allow", glibv2.NewVariantType("s"))
	allow.ConnectActivate(func(v *glibv2.Variant) {
		id, request, _ := strings.Cut(v.String(), " ")
		if c := a.session(id); c != nil && len(c.S.Pending) > 0 && c.S.Pending[0].ID == request {
			a.allow(id)
		}
	})
	a.AddAction(allow)
	for action, keys := range appKeys {
		a.SetAccelsForAction(action, keys)
	}
	for n := 1; n <= 9; n++ {
		a.SetAccelsForAction(fmt.Sprintf("win.tab-%d", n), []string{fmt.Sprintf("<Alt>%d", n)})
	}
}

// focus goes to a conversation's tab.
func (a *App) focus(t tab) {
	if p := t.in(); p != nil {
		p.view.SetSelectedPage(p.view.Page(t))
		p.win.activate(p)
		p.win.Present()
		t.Focus()
	}
}

func (a *App) conversations() iter.Seq[*Conversation] {
	return func(yield func(*Conversation) bool) {
		for _, t := range a.byTab {
			if c, ok := t.(*Conversation); ok && !yield(c) {
				return
			}
		}
	}
}

func (a *App) openIDs() []string {
	var ids []string
	for c := range a.conversations() {
		ids = append(ids, c.S.ID)
	}
	return ids
}

// attention marks a tab nobody looks at, and notifies if its window is not in use.
func (a *App) attention(c *Conversation, what string) {
	p := c.pane
	if p == nil || p.win.IsActive() && p.current() == c {
		return
	}
	w := p.win
	p.view.Page(c).SetNeedsAttention(true)
	if w.IsActive() {
		return
	}
	n := gio.NewNotification(c.Label())
	switch what {
	case "waiting":
		body := c.S.WaitingText()
		if p := c.S.Pending; len(p) > 0 && !p[0].IsQuestion() {
			body += "\n" + p[0].Detail()
			if p[0].CanAllow() {
				n.AddButtonWithTarget("Allow", "app.allow", glibv2.NewVariantString(c.S.ID+" "+p[0].ID))
			}
		}
		n.SetBody(body)
		n.SetPriority(gio.NotificationPriorityHigh)
	case "failed":
		n.SetBody("Stopped: " + c.S.Error)
		n.SetPriority(gio.NotificationPriorityHigh)
	default:
		n.SetBody("Claude is done")
	}
	n.SetDefaultActionAndTarget("app.focus-session", glibv2.NewVariantString(c.S.ID))
	n.AddButtonWithTarget("Open", "app.focus-session", glibv2.NewVariantString(c.S.ID))
	a.SendNotification(c.S.ID, n)
}

// --- state -----------------------------------------------------------------------------

// Save writes the tabs down, soon.
func (a *App) Save() {
	if !a.saving && !a.frozen {
		a.saving = true
		glib.TimeoutAdd(500, func() bool { a.saving = false; a.saveNow(); return false })
	}
}

func (a *App) saveNow() {
	if a.frozen {
		return
	}
	st := state{Account: a.account, Zoom: a.style.Zoom, Closed: a.closed}
	for _, w := range a.windows {
		st.Windows = append(st.Windows, w.state())
	}
	data, err := json.MarshalIndent(st, "", " ")
	if err != nil || string(data) == string(a.saved) {
		return
	}
	if err := claude.WriteFile(stateFile(), data, 0o600); err != nil {
		fmt.Println("claude-terminus: cannot save the tabs:", err)
		return
	}
	a.saved = data
}

// Quit closes everything; the tabs come back at the next start.
func (a *App) Quit() {
	if a.style != nil {
		a.saveNow()
	}
	a.frozen = true
	for _, w := range slices.Clone(a.windows) {
		w.end()
	}
	a.Application.Quit()
}

// Wait is for the end of the claudes that were stopped.
func (a *App) Wait() {
	var all sync.WaitGroup
	for _, f := range a.waits {
		all.Go(f)
	}
	all.Wait()
}

// newID is a session id (a random UUID).
func newID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
