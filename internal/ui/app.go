package ui

import (
	"cmp"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	glibv2 "github.com/diamondburned/gotk4/pkg/glib/v2"

	"claude-terminus/internal/bugs"
	"claude-terminus/internal/claude"
	"claude-terminus/internal/markdown"
	"claude-terminus/internal/project"
	"claude-terminus/internal/server"
	"claude-terminus/internal/todo"
	"claude-terminus/internal/vault"
)

// App has the windows and remembers their tabs for the next start.
type App struct {
	todoConfig  *todo.Config              // the app's list; nil: to be read
	todos       map[string]*todo.Compiler // by Claude's file; another computer's: see listThere
	lists       []*farList
	vault       *vaultSettings
	browser     string // for links: an app's id; "": GNOME's default
	imported    bool
	checked     bool          // the programs the app runs, at the first start
	seen        string        // the version whose news were offered last
	vaults      *vault.Server // for sessions that run in the app; made when needed
	noVaults    bool
	vaultQueued atomic.Bool
	here        atomic.Bool // the user is at a window
	vaultAsked  bool
	vaultWarned map[vaulter]bool
	publishing  bool
	published   string
	*adw.Application
	style          *Style
	windows        []*Window
	byTab          map[uintptr]tab // by its widget
	account        string          // of new tabs outside projects
	closed         []windowState   // projects, the last closed first
	saved          []byte
	saving         bool
	newer, restart bool // version
	restartWaits   bool // the restart waits until nothing runs
	claude         claudeUpdate
	frozen         bool // quitting: what is saved stays
	waits          []func()
	keys           map[string][]string // see keys.go
	onKeys         func()              // they changed
	asking         bool                // for new ones: none work
	closedTabs     []closedTab         // tabs closed in this run, the last one last (Ctrl+Shift+T)
	usage          map[string]*usage   // by account
	problems       []*bugs.Report      // of the last run
	dragging       bool                // a tab
	carried        *pane               // its only tab is dragged
	landed         func()              // where it was dropped
	dragged        *taskDrag           // a task of a To Do list, dragged to a session
	dropOn         func() *pane        // a tab was dropped on its conversation
	link           link                // to the server
	computers      []*computer         // others, whose sessions can be used here
	icons          tabIcons            // Claude chooses tabs' icons
}

// tabState is a conversation, or a file if that is set.
type tabState struct {
	Todo     bool     `json:"todo,omitempty"`
	Icon     string   `json:"icon,omitempty"`
	AutoIcon bool     `json:"autoIcon,omitempty"` // Claude chooses it
	NoIcon   bool     `json:"noIcon,omitempty"`   // the user wants none
	IconFor  string   `json:"iconFor,omitempty"`  // the conversation Claude chose it for
	Messages bool     `json:"messages,omitempty"` // only the messages: the tool calls are hidden
	Draft    string   `json:"draft,omitempty"`    // in the prompt
	Pictures []string `json:"pictures,omitempty"` // of the prompt: files in drafts/
	ID       string   `json:"id,omitempty"`
	Computer string   `json:"computer,omitempty"` // another one that it runs on
	File     string   `json:"file,omitempty"`
	Cwd      string   `json:"cwd"`
	Account  string   `json:"account,omitempty"`
	Model    string   `json:"model,omitempty"`
	Mode     string   `json:"mode,omitempty"`
	Title    string   `json:"title,omitempty"`
	Color    string   `json:"color,omitempty"`
	Effort   string   `json:"effort,omitempty"`
	NoThink  bool     `json:"noThinking,omitempty"`
	Dirs     []string `json:"dirs,omitempty"`
	Fork     string   `json:"fork,omitempty"` // until the session has a transcript of its own
	At       string   `json:"at,omitempty"`
}

type windowState struct {
	ID         string           `json:"id,omitempty"`
	Project    *project.Project `json:"project,omitempty"`
	Closed     int64            `json:"closed,omitempty"` // when
	Width      int              `json:"width"`
	Height     int              `json:"height"`
	Maximized  bool             `json:"maximized,omitempty"`
	Layout     *layoutState     `json:"layout,omitempty"`
	TodoOpen   bool             `json:"todo_open,omitempty"`  // the To Do sidebar shows
	TodoRight  bool             `json:"todo_right,omitempty"` // it is at the right
	TodoWidth  int              `json:"todo_width,omitempty"`
	FeedHeight int              `json:"feed_height,omitempty"` // of the To Do sidebar's feed
	FeedHidden bool             `json:"feed_hidden,omitempty"` // the feed is hidden
	FeedAlone  bool             `json:"feed_alone,omitempty"`  // the sidebar shows the feed without the list
	TodoOn     string           `json:"todo_on,omitempty"`     // the to-do list of another computer: listThere
	Tools      *toolsState      `json:"tools,omitempty"`       // the tool windows: these take the place of the To Do fields
	// Before there were splits:
	Selected int        `json:"selected,omitempty"`
	Tabs     []tabState `json:"tabs,omitempty"`
}

type state struct {
	Font      string         `json:"font,omitempty"` // "": GNOME's monospace font
	FontSize  float64        `json:"font_size,omitempty"`
	Account   string         `json:"account,omitempty"`
	Zoom      float64        `json:"zoom,omitempty"`
	Vault     *vaultSettings `json:"aws_vault,omitempty"`
	Browser   string         `json:"browser,omitempty"`
	Mode      string         `json:"mode,omitempty"`        // of new tabs
	Keep      bool           `json:"keepRunning,omitempty"` // sessions run in the server
	AutoIcons bool           `json:"autoIcons,omitempty"`   // Claude chooses the icons of tabs without one
	Imported  bool           `json:"imported,omitempty"`    // Claude Terminal's projects were copied
	Checked   bool           `json:"checked,omitempty"`     // see checkSetup
	Seen      string         `json:"seen,omitempty"`        // see offerWhatsNew
	Windows   []windowState  `json:"windows"`
	Active    string         `json:"active,omitempty"`     // the window in use last, by its ID
	Closed    []windowState  `json:"closed,omitempty"`     // projects
	Tabs      []closedTab    `json:"closedTabs,omitempty"` // closed tabs, for Ctrl+Shift+T
}

func stateFile() string { return filepath.Join(claude.StateHome(), "claude-terminus", "state.json") }

var theApp *App // for links, which are in no window while they are made

func NewApp(application *adw.Application) *App {
	theApp = &App{Application: application, byTab: map[uintptr]tab{}, todos: map[string]*todo.Compiler{}, vaultWarned: map[vaulter]bool{}, usage: map[string]*usage{}}
	return theApp
}

// Show brings up the windows of last time, or the ones that are open.
func (a *App) Show() *Window {
	first := a.style == nil
	top := "" // the window to put on top
	if first {
		a.watchBugs()
		if !mac {
			hintedText()
		}
		claude.MoveAccounts()
		if mac {
			followMacAppearance()
		}
		a.style = NewStyle()
		addIcons()
		a.actions()
		a.exportStatus()
		var st state
		claude.ReadJSON(stateFile(), &st)
		a.account, a.browser, a.checked, a.seen = st.Account, st.Browser, st.Checked, st.Seen
		a.followKeys()
		if st.Mode != "" {
			newMode = st.Mode
		}
		setKeepRunning(st.Keep)
		go matchBoot()
		a.takeComputers(server.SavedComputers())
		if keepRunning && len(a.computers) > 0 { // what changed there, such as the shortcuts
			a.readComputers(true, nil)
		}
		autoTabIcons = st.AutoIcons
		after(2000, func() bool { a.checkIcons(); return true })
		a.setUpVaults(st.Vault)
		a.closedTabs = st.Tabs
		a.closed = slices.DeleteFunc(st.Closed, func(ws windowState) bool { return ws.Project == nil })
		a.style.Family = st.Font
		if st.FontSize > 0 {
			a.style.Size = st.FontSize
		}
		a.style.Apply()
		if st.Zoom > 0 {
			a.style.SetZoom(st.Zoom)
		}
		// The one in use last first: GNOME gives the first one the focus, and puts the ones
		// after it behind it.
		top = st.Active
		slices.SortStableFunc(st.Windows, func(a, b windowState) int {
			return cmp.Compare(boolInt(b.ID == top), boolInt(a.ID == top))
		})
		for _, ws := range st.Windows {
			if ws.Layout == nil {
				ws.Layout = &layoutState{Tabs: ws.Tabs, Selected: ws.Selected}
			}
			if ws.Layout.tabs() > 0 || ws.Project != nil {
				a.newWindow().restore(ws)
			}
		}
		// Once: Claude Terminal's projects, which it no longer has open then.
		if a.imported = st.Imported; !a.imported {
			open, closed := a.terminalProjects(func(name string) bool { return a.nameTaken(name, nil) })
			for _, ws := range open {
				a.newWindow().restore(ws)
			}
			a.closed = append(a.closed, closed...)
			a.imported = true
			a.Save()
		}
	}
	w := a.active()
	for _, o := range a.windows { // at the start: the one in use last goes on top
		if top != "" && o.id == top {
			w = o
		}
	}
	if w == nil {
		w = a.newWindow()
	}
	w.Present()
	if first {
		a.readUsage()
		a.watchProgram()
		a.watchClaude()
		a.showProblems()
		a.offerWhatsNew(w)
		a.checkSetup(false)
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

func (a *App) actions() {
	add := func(name string, f func()) {
		act := gio.NewSimpleAction(name, nil)
		act.ConnectActivate(func(*glibv2.Variant) { f() })
		a.AddAction(act)
	}
	add("new-window", func() { w := a.newWindow(); w.Present(); w.launchFirst() })
	add("new-project", a.newProject)
	add("quit", a.Quit)
	zoom := func(f func(z float64) float64) func() {
		return func() {
			for c := range a.conversations() { // all rows get a new size: the last ones first
				if c.stick && !c.find.RevealChild() {
					c.ease()
				}
			}
			a.style.SetZoom(f(a.style.Zoom))
			a.Save()
		}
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
	renew := gio.NewSimpleAction("renew-vault", glibv2.NewVariantType("s"))
	renew.ConnectActivate(func(id *glibv2.Variant) {
		for _, w := range a.windows {
			if v := w.usedVault(); v != nil && w.id == id.String() {
				w.Present()
				v.Renew()
			}
		}
	})
	a.AddAction(renew)
	add("shortcuts", a.showShortcuts)
	add("report-bug", func() {
		if w := a.active(); w != nil {
			w.reportBug(nil)
		}
	})
	add("preferences", a.showPreferences)
	add("check-setup", func() { a.checkSetup(true) })
	add("whats-new", func() { a.showWhatsNew("") })
	if mac {
		a.macMenus()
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

// attention marks a tab nobody looks at, and notifies if its window is not in use: of a question,
// a stop, and of an end only with a full answer, which it shows the start of.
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
		answer := c.fullAnswer()
		if answer == "" {
			return
		}
		n.SetBody(markdown.PlainStart(answer, 200))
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
		after(500, func() bool { a.saving = false; a.saveNow(); return false })
	}
}

func (a *App) saveNow() {
	if a.frozen {
		return
	}
	if a.transferring() { // a tab that is dragged is nowhere: it must not be forgotten
		a.Save()
		return
	}
	st := state{Account: a.account, Zoom: a.style.Zoom, Font: a.style.Family, FontSize: a.style.Size, Vault: a.vault, Closed: a.closed, Tabs: a.closedTabs, Browser: a.browser, Mode: newMode, AutoIcons: autoTabIcons, Keep: keepSetting, Imported: a.imported, Checked: a.checked, Seen: a.seen}
	for _, w := range a.windows {
		st.Windows = append(st.Windows, w.state())
	}
	if w := a.active(); w != nil {
		st.Active = w.id
	}
	data, err := json.MarshalIndent(st, "", " ")
	if err != nil || string(data) == string(a.saved) {
		return
	}
	if err := claude.WriteFile(stateFile(), data, 0o600); err != nil {
		warn("cannot save the tabs", err)
		return
	}
	a.saved = data
	// Pictures of prompts that are gone.
	dir := draftsDir()
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		if !strings.Contains(string(data), `"`+f.Name()+`"`) {
			os.Remove(filepath.Join(dir, f.Name()))
		}
	}
}

func draftsDir() string { return filepath.Join(claude.StateHome(), "claude-terminus", "drafts") }

// savePictures keeps the pictures of a prompt, by their contents.
func savePictures(images []claude.Image) (names []string) {
	for _, img := range images {
		name := fmt.Sprintf("%x", sha1.Sum([]byte(img.Data)))[:20] + "." + strings.TrimPrefix(img.MediaType, "image/")
		path := filepath.Join(draftsDir(), name)
		if _, err := os.Stat(path); err != nil {
			data, err := base64.StdEncoding.DecodeString(img.Data)
			if err != nil {
				continue
			}
			os.MkdirAll(draftsDir(), 0o700)
			if err := claude.WriteFile(path, data, 0o600); err != nil {
				warn("cannot save a picture of a prompt", err)
				continue
			}
		}
		names = append(names, name)
	}
	return names
}

// loadPictures reads them again.
func loadPictures(names []string) (images []claude.Image) {
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(draftsDir(), filepath.Base(name)))
		if err != nil {
			continue
		}
		mime := "image/" + strings.TrimPrefix(filepath.Ext(name), ".")
		images = append(images, claude.Image{MediaType: mime, Data: base64.StdEncoding.EncodeToString(data)})
	}
	return images
}

// Quit closes everything; the tabs come back at the next start.
func (a *App) Quit() {
	if a.style != nil {
		a.saveNow()
	}
	a.frozen = true
	bugs.Ending()
	if a.vaults != nil {
		a.vaults.Stop()
	}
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

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
