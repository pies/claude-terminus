// Package ui is the GTK interface.
package ui

import (
	"cmp"
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/graphene"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/bugs"
	"claude-terminus/internal/claude"
	"claude-terminus/internal/markdown"
	"claude-terminus/internal/paths"
	"claude-terminus/internal/server"
	"claude-terminus/internal/todo"
)

const maxImage = 8 << 20 // bytes of a dropped picture

var imageTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

// Conversation is a session with its messages and the prompt.
type Conversation struct {
	*gtk.Box
	S       *claude.Session
	Account string
	// OnChange is called when the session's state may have changed, OnAttention when there is
	// something to see: "waiting", "finished" or "failed".
	OnChange    func()
	OnAttention func(what string)

	pane         *pane // whose tab it is in
	proc         process
	resume       bool
	login        *gtk.ListBoxRow // the card that asks for it
	vault        vaulter         // that claude was started with
	stale        bool            // start claude again once it is idle
	program      string          // the claude that runs (claude.ProgramNow)
	opened       bool
	closed       bool
	endClicks    func()
	model        string
	effort       string
	dirs         []string // that Claude can use too
	fork, at     string   // the session this one goes on from, and its last message (or "")
	answers      []*textRow
	turnFrom     int             // the answers since the last prompt start here
	prompts      []promptRef     // the user's, in order: for the pinned one
	pinned       *gtk.Button     // at the top: the prompt of what shows, when it is out of sight
	pinnedRow    *gtk.ListBoxRow // the one it shows
	home         *Window         // of a session that started without a tab
	watch        func()          // called when something changed, for who waits for its end; or nil
	icon         string          // of its tab
	autoIcon     bool            // Claude chooses it (tabicons.go)
	noIcon       bool            // the user chose none: Claude doesn't choose one either
	iconSession  string          // the conversation Claude chose it for
	messagesOnly bool            // the tool calls are hidden
	list         *gtk.ListBox
	scroll       *gtk.ScrolledWindow
	allow        []string  // tools it may use without asking (a check's)
	first        string    // sent once claude has started (until then it is in the prompt)
	todoList     string    // the To Do list (its Target) of the task it was started for, if any
	task         *taskBar  // at the top: the To Do task it works on
	loading      bool      // its history is being read
	taskShown    string    // its taskState as the To Do lists last heard it
	stick        bool      // stay at the bottom as messages come
	far          *far      // its session runs in the server; nil: here
	computer     *computer // it runs on this other one (computers.go); nil: here
	moved        bool      // its session is on another computer now, and another tab has it
	goesOn       bool      // its session goes on in the server when this closes
	replaced     bool      // its tab is made anew: another one takes its place
	tabKey       string    // names its tab, also after /clear
	placeAgain   bool      // the view moved while its rows were placed
	unseen       bool      // something came below what is in view
	down         *gtk.Button
	texts        map[string]*textRow
	tools        map[string]*toolRow
	cards        []*card
	bar          *sessionBar
	entry        *promptEntry
	promptBox    *gtk.Box
	colorClass   string // of the prompt's color
	mark         *gtk.Label
	suggest      *suggestions
	search       *promptSearch
	find         *finder
	shell        bool      // the prompt is a ! command
	running      *shellRow // the ! command that runs
	hintBox      *gtk.Label
	status       *gtk.Label
	spinner      *adw.Spinner
	toBack       *gtk.Button
	attach       *gtk.Box
	images       []claude.Image

	history []string // this session's earlier prompts, newest first

	from       int             // the first row that shows; those before it are hidden (convearlier.go)
	earlier    *gtk.ListBoxRow // the row at the top with the button that shows them; nil until some are
	earlierBtn *gtk.Button
	easing     bool    // more of them come in, some at a time
	fromEnd    float64 // when earlier rows came in above: how far from the end the view was; else 0

	histI    int // -1: the draft being typed
	draft    string
	stash    string
	offered  string // the last ! command a link put into the prompt
	escAt    time.Time
	reloadAt time.Time     // a reload was asked for while Claude worked
	fold     func()        // folds the tool call whose text is being clicked
	presses  int           // on such texts
	copyFrom func() string // the text selected in the conversation
	hintID   int

	mu     sync.Mutex
	queue  []func() // from the process's goroutines, for the main loop
	queued bool
}

// newMode is the permission mode of new tabs, from Preferences; "": Claude Code's default.
// Restored tabs keep theirs.
var newMode = ""

// NewConversation opens a session: an earlier one if resume, else a new one with this id.
func NewConversation(id, cwd, account, model string, resume bool) *Conversation {
	c := &Conversation{Box: vbox(0, "conversation"), Account: account, resume: resume, model: model, tabKey: newKey(), stick: true,
		histI: -1, OnChange: func() {}, OnAttention: func(string) {}}
	c.S = claude.NewSession(id, cwd, c)
	c.S.OnLimits = func(limits []claude.Limit) {
		idle(func() {
			if c.pane != nil {
				c.pane.win.app.setUsage(c.Account, limits)
			}
		})
	}
	c.S.Mode = cmp.Or(newMode, claude.DefaultMode(cwd))
	c.forget()
	c.list = gtk.NewListBox()
	c.list.SetSelectionMode(gtk.SelectionNone)
	c.list.AddCSSClass("conv-list")
	c.list.SetVAlign(gtk.AlignEnd) // a short conversation sits at the bottom, by the prompt, as in a chat
	spanSelect(c.list)
	c.scroll = gtk.NewScrolledWindow()
	c.scroll.SetChild(c.list)
	if v, ok := c.scroll.Child().(*gtk.Viewport); ok {
		v.SetScrollToFocus(false) // else a press on a tall text moves it under the pointer
	}
	c.scroll.SetVExpand(true)
	c.scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	adj := c.scroll.VAdjustment()
	adj.ConnectValueChanged(c.stickAtEnd)
	adj.ConnectValueChanged(c.showPinned)
	for _, change := range []string{"upper", "page-size"} {
		adj.NotifyProperty(change, func() {
			if d := c.fromEnd; d > 0 && change == "upper" {
				c.fromEnd = 0
				adj.SetValue(adj.Upper() - d) // at once: in an idle call, the view would jump and come back
				c.placeAgain = true
				idle(c.stickAtEnd)
			}
			if c.stick {
				c.toBottom() // at once, else a frame shows it further up: a session came in from its top
				c.placeAgain = true
				idle(c.toBottom)
			}
			c.showDown()
			idle(c.showPinned)
		})
	}
	c.placeInTime()
	// As in Claude Code: a way back to the bottom, which says when something new is there.
	c.down = gtk.NewButton()
	c.down.SetCSSClasses([]string{"pill", "conv-down"})
	c.down.SetHAlign(gtk.AlignCenter)
	c.down.SetVAlign(gtk.AlignEnd)
	c.down.SetMarginBottom(12)
	c.down.SetFocusOnClick(false)
	c.down.SetVisible(false)
	c.down.ConnectClicked(func() {
		c.stick, c.unseen = true, false
		c.toBottom()
		c.showDown()
		c.Focus()
	})
	// A click in the conversation gives the focus back to the prompt.
	c.endClicks = onRelease(c.scroll, func() {
		after(50, func() bool { c.afterClick(); return false })
		if f := c.fold; f != nil {
			c.fold = nil
			f()
		}
	})
	c.find = newFinder(c)
	c.task = newTaskBar(c)
	c.Append(c.task)
	c.ConnectMap(func() { idle(c.task.update) })
	c.ConnectUnmap(func() { // what was shown again of the older rows would slow the way back
		if !c.closed {
			c.hideEarlier()
		}
	})
	c.Append(c.find)
	over := gtk.NewOverlay()
	over.SetChild(c.scroll)
	over.AddOverlay(c.down)
	c.pinned = c.newPinned()
	over.AddOverlay(c.pinned)
	c.takeTasks(over)
	c.Append(over)
	c.Append(c.composer())
	c.bar = newSessionBar(c.S, func() { c.send("/compact") }, func() {
		after(50, func() bool {
			if !c.closed {
				c.Focus()
			}
			return false
		})
	}, func(model string) { // also after a restart
		if c.model = model; model == "default" {
			c.model = ""
		}
	})
	c.bar.choice = func() string { return cmp.Or(c.model, "default") }
	c.bar.showTasks = func() { c.agentsMenu(c.bar.tasks) }
	c.Append(c.bar)
	return c
}

func (c *Conversation) composer() gtk.Widgetter {
	c.spinner = adw.NewSpinner()
	c.status = label("", "caption", "dim-label")
	c.toBack = gtk.NewButtonWithLabel("Run in Background")
	c.toBack.SetCSSClasses([]string{"flat", "caption"})
	c.toBack.SetFocusOnClick(false)
	keyTip(c.toBack, "Claude goes on without waiting for it", "prompt.background")
	c.toBack.ConnectClicked(c.S.ToBackground)
	line := hbox(6)
	line.SetMarginStart(12)
	line.Append(c.spinner)
	line.Append(c.status)
	line.Append(c.toBack)
	c.attach = hbox(6)
	c.attach.SetMarginStart(12)
	c.attach.SetVisible(false)

	c.entry = newPromptEntry()
	c.entry.Buffer().ConnectChanged(func() {
		if c.pane != nil {
			c.pane.win.app.Save() // what is typed comes back too
		}
	})
	keys := gtk.NewEventControllerKey()
	keys.SetPropagationPhase(gtk.PhaseCapture)
	keys.ConnectKeyPressed(func(keyval, _ uint, state gdk.ModifierType) bool {
		if debugKeys {
			slog.Info("key", "name", gdk.KeyvalName(keyval), "state", fmt.Sprintf("%#x", uint(state)), "mods", fmt.Sprintf("%#x", uint(state&gtk.AcceleratorGetDefaultModMask())))
		}
		return c.key(keyval, state&gtk.AcceleratorGetDefaultModMask())
	})
	control(c.entry, keys)
	drop := gtk.NewDropTarget(gdk.GTypeFileList, gdk.ActionCopy)
	drop.ConnectDrop(func(v *glib.Value, _, _ float64) bool {
		files, ok := v.GoValue().(*gdk.FileList)
		if ok {
			c.dropped(files)
		}
		return ok
	})
	drop.SetPropagationPhase(gtk.PhaseCapture) // before the field, which takes their names
	control(c, drop)
	scroll := gtk.NewScrolledWindow()
	scroll.SetChild(c.entry)
	scroll.SetPropagateNaturalHeight(true)
	scroll.SetMaxContentHeight(260)
	scroll.SetHExpand(true)
	scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyExternal) // one row high at first
	c.mark = label("❯", "conv-prompt-mark")
	c.mark.SetWidthChars(2)
	c.mark.SetVAlign(gtk.AlignStart)
	c.mark.SetTooltipText("Color of the prompt")
	markClick := gtk.NewGestureClick()
	markClick.ConnectReleased(func(int, float64, float64) { c.chooseColor() })
	control(c.mark, markClick)
	c.hintBox = label("", "caption", "dim-label")
	c.hintBox.SetVisible(false)
	c.promptBox = hbox(0, "conv-prompt")
	c.promptBox.Append(c.mark)
	c.promptBox.Append(scroll)
	c.promptBox.Append(c.hintBox)
	c.suggest = newSuggestions(c)
	c.search = newPromptSearch(c, c.promptBox)

	box := vbox(6)
	box.SetMarginTop(6)
	box.SetMarginBottom(4)
	box.Append(line)
	box.Append(c.attach)
	box.Append(c.promptBox)
	box.Append(c.suggest)
	return box
}

// Focus puts the cursor in the prompt, or in the line for answers of a command that runs.
func (c *Conversation) Focus() {
	if c.running != nil {
		c.running.input.GrabFocusWithoutSelecting()
	} else {
		c.entry.GrabFocus()
	}
}

// Working is whether something would be stopped by closing the conversation.
func (c *Conversation) Working() bool { return c.S.Busy || c.running != nil }

// taskState is how the To Do list shows it by the task it works on.
func (c *Conversation) taskState() string {
	switch {
	case c.S.WaitingText() != "":
		return "waiting"
	case c.Working():
		return "working"
	}
	return "open"
}

// --- process -------------------------------------------------------------------------

// Open shows the conversation so far and starts claude, the first time it is called.
func (c *Conversation) Open() {
	if c.opened {
		return
	}
	c.opened = true
	id, at := c.S.ID, ""
	if !c.resume {
		id, at = c.fork, c.at
	}
	if c.computer != nil || keepRunning && c.pane != nil {
		c.loading = true
		c.showColor()
		c.toServer()
		return
	}
	if id == "" { // a new one
		go paths.Warm(c.S.Cwd)
		c.showColor()
		c.start()
		return
	}
	c.loading = true
	cwd, account, resume := c.S.Cwd, c.Account, c.resume
	go func() { // a long one takes a while to read, and the files it names to look up
		h := claude.ReadHistory(id, at)
		for _, it := range h.Items {
			if it.Text != "" {
				markdown.Render(it.Text, cwd) // for the files it finds, which are kept
			}
		}
		var holder *claude.Holder
		if resume {
			holder = claude.HeldBy(id, account)
		}
		c.later(func() {
			c.loading = false
			if c.closed {
				return
			}
			title, color := c.S.Title, c.S.Color
			c.load(h)
			if !c.resume {
				c.S.Title, c.S.Color = cmp.Or(title, c.S.Title), cmp.Or(color, c.S.Color)
			}
			c.showColor()
			if c.proc == nil {
				c.startUnless(holder)
			}
		})
	}()
}

// elsewhere puts a new conversation on another computer, for what NewConversation read here.
func (c *Conversation) elsewhere(on *computer) {
	c.computer = on
	c.S.Mode = newMode // "": the default there
	c.bar.computer = on.Name
	c.bar.update()
}

// filesFrom is the folder that files in its texts are looked for from, to link them; "": they are
// on another computer.
func (c *Conversation) filesFrom() string {
	if c.computer != nil {
		return ""
	}
	return c.S.Cwd
}

// place is its folder, for the user, and the computer if it is another one.
func (c *Conversation) place() string {
	if c.computer != nil {
		return c.computer.Name + ": " + c.computer.shortPath(c.S.Cwd)
	}
	return claude.ShortPath(c.S.Cwd)
}

// notThere says that something can't be done with a session of another computer.
func (c *Conversation) notThere() bool {
	if c.computer == nil {
		return false
	}
	c.hint("Only on "+c.computer.Name+" itself", 3000)
	return true
}

// remember keeps a prompt in Claude Code's history; that of another computer is there.
func (c *Conversation) remember(text string) {
	if c.computer == nil {
		claude.RememberPrompt(c.Account, c.S.Cwd, c.S.ID, text)
	}
}

// earlierPrompts are the session's, the newest first.
func (c *Conversation) earlierPrompts() (out []string) {
	if c.computer == nil {
		return claude.SessionPrompts(c.Account, c.S.ID)
	}
	for _, p := range slices.Backward(c.prompts) {
		if p.text != "" && (len(out) == 0 || out[len(out)-1] != p.text) {
			out = append(out, p.text)
		}
	}
	return out
}

// Resumable is whether there is a conversation to go on with.
func (c *Conversation) Resumable() bool { return claude.FindTranscript(c.S.ID) != "" }

// Model is the model chosen for this session, "" if none was.
func (c *Conversation) Model() string { return c.model }

// Label is the session's name for its tab.
func (c *Conversation) Label() string {
	if c.S.Title != "" {
		return c.S.Title
	}
	return claude.Base(c.S.Cwd)
}

// held says that another claude has the session open: both would write its transcript.
func (c *Conversation) held(h *claude.Holder) {
	text := fmt.Sprintf("Another Claude has this session open (process %d). Close it there to go on with it here.", h.Pid)
	if h.JobID != "" {
		body := wrapped(fmt.Sprintf("It runs in the background as job %s. Stopping the job keeps the conversation, which then goes on here.", h.JobID), "dim-label")
		var r *gtk.ListBoxRow
		busy := false
		r = c.card("This session is open elsewhere.", body, "Stop It and Continue Here", func() {
			if busy {
				return
			}
			busy = true
			body.SetText("Stopping…")
			go func() {
				err := h.StopJob()
				c.later(func() {
					busy = false
					if err != nil {
						body.SetText("The job could not be stopped: " + err.Error())
						return
					}
					c.list.Remove(r)
					c.start()
					c.Focus()
				})
			}()
		})
		return
	}
	c.card("This session is open elsewhere.", wrapped(text, "dim-label"), "Try Again", nil)
}

// card is a box with a button, which starts claude if there is no run.
func (c *Conversation) card(title string, body gtk.Widgetter, button string, run func()) *gtk.ListBoxRow {
	box := vbox(6, "card", "conv-card")
	box.Append(label(title, "heading"))
	if body != nil {
		box.Append(body)
	}
	b := gtk.NewButtonWithLabel(button)
	b.SetHAlign(gtk.AlignStart)
	b.AddCSSClass("suggested-action")
	box.Append(b)
	r := row(box)
	b.ConnectClicked(func() {
		if run != nil {
			run()
			return
		}
		c.list.Remove(r)
		c.start()
		c.Focus()
	})
	c.add(r)
	c.Changed()
	return r
}

// askLogin is a card to log in with; the conversation goes on after that.
func (c *Conversation) askLogin() {
	if c.login != nil {
		c.list.Remove(c.login)
	}
	name := c.Account
	if name == "" {
		name = "main"
	}
	if c.computer != nil {
		c.login = c.card("Not logged in to Claude on "+c.computer.Name, wrapped("Log in there, then start it again.", "dim-label"), "Start Again", nil)
		c.watched()
		return
	}
	c.login = c.card("Not logged in to Claude.", wrapped("The “"+name+"” account needs a login.", "dim-label"), "Log In…", c.logIn)
	c.watched()
}

func (c *Conversation) logIn() {
	if c.notThere() {
		return
	}
	if c.pane != nil {
		c.pane.win.app.login(c.Account, c, func(bool) { c.Focus() })
	}
}

// relogin goes on with a new login or account.
func (c *Conversation) relogin() {
	asked := c.login != nil
	if asked {
		c.list.Remove(c.login)
		c.login = nil
	}
	switch {
	case c.proc != nil:
		c.stale = true
		c.renew()
	case asked && !c.closed:
		c.start()
	}
}

func (c *Conversation) watched() {
	if c.watch != nil {
		c.watch()
	}
}

// process is the claude of a conversation, here or in the server.
type process interface {
	Stop()
	Wait(d time.Duration)
}

func (c *Conversation) start() {
	if c.computer != nil { // its server looks whether it can be
		c.far.start()
		return
	}
	var h *claude.Holder
	if c.resume {
		h = claude.HeldBy(c.S.ID, c.Account)
	}
	c.startUnless(h)
}

func (c *Conversation) vaultNow() {
	c.vault = nil
	if c.computer != nil { // that one's settings hold: its state says which
		return
	}
	if c.pane != nil {
		c.vault = c.pane.win.vault(c.far != nil)
	} else if c.home != nil {
		c.vault = c.home.vault(c.far != nil)
	}
}

// startUnless starts claude, if no other one has the session.
func (c *Conversation) startUnless(h *claude.Holder) {
	if h != nil {
		c.held(h)
		return
	}
	if c.Account != "" && !claude.LoggedIn(c.Account) {
		c.askLogin()
		return
	}
	claude.PrepareAccount(c.Account)
	c.vaultNow()
	if c.far != nil {
		c.far.start()
		return
	}
	var proc *claude.Process
	proc, err := claude.Start(claude.Options{SessionID: c.S.ID, Resume: c.resume, Cwd: c.S.Cwd, Model: c.model,
		Mode: c.S.Mode, Env: c.env(), Effort: c.effort, Dirs: c.dirs, Fork: c.fork, At: c.at, MCP: c.terminusMCP(), Allow: c.allow},
		func(m *claude.Message) {
			c.later(func() {
				if c.proc == process(proc) {
					c.S.Handle(m)
				}
			})
		},
		func(code int, stderr string) {
			c.later(func() {
				if c.proc == process(proc) {
					c.exited(code, stderr)
				}
			})
		})
	if err != nil {
		c.exited(-1, err.Error())
		return
	}
	c.proc = proc
	c.program = claude.ProgramNow(theApp.claude.path)
	c.S.Started(proc)
	if c.S.NoThinking { // as it was before a restart
		c.S.SetThinking(false)
	}
	if !c.resume && c.fork != "" && c.S.Title != "" {
		c.S.Rename(c.S.Title) // else it has the other one's name
	}
	if c.vault != nil {
		c.vault.Want()
	}
	if text := c.first; text != "" {
		c.first = ""
		if c.entry.text() == text { // else the user is changing it
			c.entry.set("", true)
			c.send(text)
		}
	}
	c.Changed()
}

// later runs f in the main loop, in order.
func (c *Conversation) later(f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.queue = append(c.queue, f)
	if !c.queued {
		c.queued = true
		idle(func() {
			c.mu.Lock()
			todo := c.queue
			c.queue, c.queued = nil, false
			c.mu.Unlock()
			for _, f := range todo {
				func() {
					defer bugs.Catch() // the next ones still come
					f()
				}()
			}
		})
	}
}

// free lets go of all that it shows.
func (c *Conversation) free() {
	takeApart(c.search.pop)
	var rows []gtk.Widgetter
	for r := c.list.FirstChild(); r != nil; r = c.list.FirstChild() {
		c.list.Remove(r)
		rows = append(rows, r)
	}
	takeApartLater(rows...)
	takeApart(c)
	takeApart(c.entry) // by itself: found from its parent, it is just a text view
	c.forget()
}

// Close stops claude. The returned function waits for its end.
func (c *Conversation) Close() (wait func()) {
	c.closed = true
	c.watched()
	c.endClicks()
	c.search.pop.Unparent()
	after(1000, func() bool { // once its tab is gone
		c.free()
		after(5000, func() bool { go giveBack(); return false }) // once Go has let go of it too
		return false
	})
	if c.far != nil {
		c.proc = nil
		return c.far.end(c.goesOn || c.computer != nil)
	}
	if c.running != nil {
		c.running.cmd.Hangup()
	}
	p := c.proc
	c.proc = nil
	if p == nil {
		return func() {}
	}
	p.Stop()
	return func() { p.Wait(6 * time.Second) }
}

// SetAccount goes on with another account, once claude is idle.
func (c *Conversation) SetAccount(name string) {
	c.Account = name
	c.relogin()
}

// renew starts claude again if that waits for it to be idle. The conversation goes on.
func (c *Conversation) renew() {
	p := c.proc
	if !c.stale || c.closed || p == nil || c.inUse() {
		return
	}
	c.restart()
}

// inUse is whether starting claude again would cut something off.
func (c *Conversation) inUse() bool {
	return c.Working() || len(c.S.Pending)+len(c.S.Background)+len(c.S.Agents) > 0
}

// askReload reloads the session, at once if that stops nothing, else once Claude is done, or when
// it is asked again soon.
func (c *Conversation) askReload() {
	const soon = 4 * time.Second
	if c.proc != nil && c.inUse() && time.Since(c.reloadAt) > soon {
		c.reloadAt, c.stale = time.Now(), true
		c.hint("Reloads once Claude is done; again to stop it and reload now", uint(soon.Milliseconds()))
		return
	}
	c.reloadAt = time.Time{}
	c.hint("Reloading…", 1500)
	c.reload()
}

// moveTo goes on in another folder.
func (c *Conversation) moveTo(dir string) {
	if c.computer != nil { // it says so once it is there
		setup := c.far.setup()
		setup.Cwd = dir
		c.far.call(server.Call{Do: "reload", Setup: &setup, Now: true}, nil)
		return
	}
	c.S.Cwd = dir
	if c.proc != nil {
		c.restart()
	} else {
		c.Changed()
	}
}

// reload starts claude again for this conversation, which goes on where it was: it reads its
// settings, MCP servers, skills and CLAUDE.md files again.
func (c *Conversation) reload() {
	if c.proc != nil {
		c.restart()
		return
	}
	c.resume = c.Resumable()
	c.start()
}

func (c *Conversation) restart() {
	if c.far != nil {
		c.stale = false
		c.vaultNow() // its setting may have changed
		c.far.restart()
		return
	}
	p := c.proc
	c.stale, c.proc = false, nil
	c.S.Stopped()
	c.Changed()
	p.Stop()
	go func() {
		p.Wait(6 * time.Second)
		c.later(func() {
			if !c.closed && c.proc == nil {
				c.resume = c.Resumable()
				c.start()
			}
		})
	}()
}

func (c *Conversation) exited(code int, stderr string) {
	c.proc = nil
	c.S.Stopped()
	// Without a transcript there is nothing to resume: start it as new.
	c.resume = claude.FindTranscript(c.S.ID) != ""
	title := "Claude stopped."
	if code != 0 {
		title = fmt.Sprintf("Claude stopped (exit code %d).", code)
	}
	var body gtk.Widgetter
	if s := strings.TrimSpace(stderr); s != "" {
		body = textView(s, "side-mono")
	}
	if code == 127 { // the login shell found no claude
		title = "Claude Code isn't installed, or isn't on your login shell's PATH."
		body = wrapped("Install it from https://claude.com/claude-code, check that claude runs in a terminal, then start again.", "dim-label")
	}
	c.card(title, body, "Start Again", nil)
	c.watched()
}

// --- the conversation (claude.View) ----------------------------------------------------

func (c *Conversation) add(w gtk.Widgetter) {
	c.list.Append(w)
	c.hideEarlier()
	c.cameBelow()
}

// cameBelow is for something new at the end of the conversation.
func (c *Conversation) cameBelow() {
	if !c.stick && !c.unseen {
		c.unseen = true
		c.showDown()
	}
}

func (c *Conversation) showDown() {
	if c.down == nil {
		return
	}
	adj := c.scroll.VAdjustment()
	away := !c.stick && adj.Upper() > adj.PageSize()+40
	if !away {
		c.unseen = false
	}
	c.down.SetVisible(away)
	if c.unseen {
		c.down.SetLabel("↓  New messages below")
		c.down.AddCSSClass("conv-down-new")
	} else {
		c.down.SetLabel("↓  Scroll to bottom")
		c.down.RemoveCSSClass("conv-down-new")
	}
}

// placeInTime has the rows placed again before they are painted, when the view moved while they
// were placed. GTK tells of a new height only after it placed them, by the old position, and
// drops the request to do it again: they were painted there, and jumped to the end after.
func (c *Conversation) placeInTime() {
	var clock *gdk.FrameClock
	var layout glib.SignalHandle
	c.scroll.ConnectMap(func() {
		clock = gdk.BaseFrameClock(c.scroll.FrameClock())
		layout = clock.ConnectLayout(func() { // after GTK's own, which goes on while there is more to place
			if c.placeAgain {
				c.placeAgain = false
				gtk.BaseWidget(c.scroll.Child()).QueueAllocate()
			}
		})
	})
	c.scroll.ConnectUnmap(func() {
		if clock != nil {
			clock.HandlerDisconnect(layout)
			clock = nil
		}
	})
}

func (c *Conversation) toBottom() {
	adj := c.scroll.VAdjustment()
	adj.SetValue(adj.Upper() - adj.PageSize())
}

func (c *Conversation) forget() {
	c.texts, c.tools, c.cards = map[string]*textRow{}, map[string]*toolRow{}, nil
	c.answers, c.prompts, c.pinnedRow = nil, nil, nil
}

func (c *Conversation) load(h *claude.History) {
	c.S.Resume(h)
	if h.Cut {
		c.add(noteRow("Earlier messages are not shown", false))
	}
	for _, it := range h.Items {
		switch {
		case it.User != nil:
			c.addPrompt(it.User.Text, it.User.Images)
		case it.Tool != nil:
			c.ToolCall(it.Tool)
		case it.Shell != nil:
			r := newShellRow(it.Shell.Command)
			r.finish(it.Shell.Out, it.Shell.Err)
			c.add(r)
		default:
			r := newTextRow(it.Text, c.filesFrom(), it.Time)
			c.answers = append(c.answers, r)
			c.add(r)
		}
	}
	c.ease()
	c.bar.update()
}

// AssistantText shows a text paragraph by paragraph as it comes in.
func (c *Conversation) AssistantText(id, text string, whole bool) {
	at := ""
	if !strings.HasPrefix(id, "local-") { // not Claude's but a command's output
		at = time.Now().Format("15:04")
	}
	c.said(id, text, at, whole)
}

func (c *Conversation) said(id, text, at string, whole bool) {
	if !whole {
		text = markdown.Finished(text)
	}
	if r := c.texts[id]; r != nil {
		if r.text != text {
			r.setText(text)
			c.cameBelow()
		}
		return
	}
	if strings.TrimSpace(text) == "" {
		return
	}
	r := newTextRow(text, c.filesFrom(), at)
	c.texts[id] = r
	c.answers = append(c.answers, r)
	c.add(r)
	c.offerTerminal(text)
}

// stickAtEnd follows new messages if the end is in view.
func (c *Conversation) stickAtEnd() {
	adj := c.scroll.VAdjustment()
	c.stick = adj.Value()+adj.PageSize() >= adj.Upper()-40
	c.showDown()
}

func (c *Conversation) ToolCall(a *claude.Activity) {
	r := newToolRow(a, c.S.Cwd)
	// Its head stays under the pointer, so that another click closes it.
	r.expander.ConnectActivate(func() {
		c.stick = false
		after(100, func() bool { c.stickAtEnd(); return false }) // it has its new height
	})
	r.pressed = func(selected func() bool) { c.pressedIn(r, selected) }
	c.tools[a.ID] = r
	c.add(r)
	r.SetVisible(!c.messagesOnly)
	if a.Name == "Agent" || a.Name == "Task" { // what it does: in the sidebar at the right
		b := iconButton("view-reveal-symbolic", "Show what the agent does, at the right", func() {
			if w := c.window(); w != nil {
				w.showAgent(c, claude.Agent{Kind: a.Input.Str("subagent_type"), Text: a.Input.Str("description"), ToolUseID: a.ID})
			}
		})
		b.AddCSSClass("flat")
		b.AddCSSClass("conv-agent-show")
		b.SetVAlign(gtk.AlignCenter)
		r.head.InsertChildAfter(b, r.status)
	}
}

// onlyMessages hides the tool calls, or shows them again.
func (c *Conversation) onlyMessages(on bool) {
	c.messagesOnly = on
	for _, r := range c.tools {
		r.SetVisible(!on && !c.isEarlier(r.ListBoxRow))
	}
}

// pressedIn lets a click on a tool call's text fold it, but not one that selects text or
// takes a selection away.
func (c *Conversation) pressedIn(r *toolRow, selected func() bool) {
	c.presses++
	n := c.presses
	c.fold = nil
	if selected() {
		return
	}
	c.fold = func() {
		after(250, func() bool { // a double click selects a word
			if c.closed || c.presses != n || selected() || !r.expander.Expanded() {
				return false
			}
			c.stick = false
			adj := c.scroll.VAdjustment()
			if p, ok := r.ComputePoint(c.list, graphene.NewPointAlloc().Init(0, 0)); ok && float64(p.Y()) < adj.Value() {
				adj.SetValue(float64(p.Y())) // else its head is out of view
			}
			r.expander.SetExpanded(false)
			after(100, func() bool { c.stickAtEnd(); return false })
			return false
		})
	}
}

func (c *Conversation) ToolDone(a *claude.Activity) {
	if r := c.tools[a.ID]; r != nil {
		r.update()
	}
}

func (c *Conversation) Ask(p *claude.Permission) {
	r := newCard(c.S, p, c.S.Cwd, c.filesFrom())
	c.cards = append(c.cards, r)
	c.stick = true
	c.add(r)
	c.OnAttention("waiting")
}

func (c *Conversation) Settled(p *claude.Permission) {
	for _, k := range c.cards {
		if k.p == p && k.StateFlags()&gtk.StateFlagFocusWithin != 0 {
			defer c.Focus() // it was in the card, which goes away
		}
	}
	if c.pane != nil {
		c.pane.win.app.WithdrawNotification(c.S.ID)
	}
	c.cards = slices.DeleteFunc(c.cards, func(r *card) bool {
		if r.p != p {
			return false
		}
		r.settled()
		return true
	})
}

func (c *Conversation) Note(text string, isError bool) { c.add(noteRow(text, isError)) }

func (c *Conversation) Reset() {
	c.list.RemoveAll()
	c.from, c.earlier, c.earlierBtn, c.fromEnd = 0, nil, nil, 0
	c.forget()
	c.login = nil
}

// fullAnswer is the last full answer (the ones with an accent dot) since the last prompt; "" if
// there is none.
func (c *Conversation) fullAnswer() string {
	for i := len(c.answers) - 1; i >= min(c.turnFrom, len(c.answers)); i-- {
		if t := c.answers[i].text; markdown.IsFullAnswer(t) {
			return t
		}
	}
	return ""
}

func (c *Conversation) Finished() {
	if !c.S.Interrupted {
		c.OnAttention("finished")
	}
}
func (c *Conversation) Failed() {
	if strings.Contains(c.S.Error, "/login") { // "Not logged in · Please run /login"
		c.askLogin()
	}
	c.OnAttention("failed")
}

func (c *Conversation) Changed() {
	s := c.S
	text := "Working…"
	switch {
	case s.WaitingText() != "":
		text = s.WaitingText()
	case s.Compacting:
		text = "Compacting the conversation…"
	case s.Retry != "":
		text = s.Retry
	}
	if !s.Busy {
		text = "Running your command: what you type goes to it (Ctrl+C stops it)"
	}
	c.status.SetText(text)
	c.status.SetVisible(c.Working())
	c.spinner.SetVisible(c.Working())
	c.toBack.SetVisible(s.Busy && s.Waits())
	c.bar.update()
	c.OnChange()
	c.watched()
	if st := c.taskState(); st != c.taskShown && theApp != nil {
		was := c.taskShown
		c.taskShown = st // a task it works on shows it
		c.task.update()  // its own ID may be another one now (/clear)
		seen := map[*todo.Compiler]bool{}
		for _, v := range theApp.todoViews() {
			v.showState(c)
			v.redraw()
			if was == "working" && st == "open" && !seen[v.list] { // a turn is over: its task may move on
				seen[v.list] = true
				v.list.TaskSessionIdle(c.S.ID)
			}
		}
	}
	if c.stale {
		c.later(c.renew)
	}
}

// selectedIn is what is selected in a text, "" if it is none.
func selectedIn(w gtk.Widgetter) string {
	switch w := w.(type) {
	case *gtk.Label:
		a, b, ok := w.SelectionBounds()
		if text := []rune(w.Text()); ok && b <= len(text) {
			return string(text[a:b])
		}
	case *gtk.TextView:
		if a, b, ok := w.Buffer().SelectionBounds(); ok {
			return w.Buffer().Text(a, b, false)
		}
	}
	return ""
}

// afterClick copies what was selected, and gives the focus back to the prompt. The text stays
// selected, and Ctrl+C copies it once more.
func (c *Conversation) afterClick() {
	root := c.scroll.Root()
	if c.closed || root == nil {
		return
	}
	focus := root.Focus()
	if _, ok := focus.(*gtk.Text); ok { // a field to type in, as in a question
		return
	}
	if span != nil { // what was dragged over: a press anywhere has ended the one before
		copyText(c.entry, spanText())
		c.copyFrom = spanText
	} else if text := selectedIn(focus); text != "" {
		copyText(c.entry, text)
		c.copyFrom = func() string { return selectedIn(focus) }
	}
	if c.running != nil && c.running.input.StateFlags()&gtk.StateFlagFocusWithin != 0 {
		return
	}
	if !c.entry.HasFocus() {
		c.Focus()
	}
}

// copySelected copies what was selected in the conversation before the prompt got the focus.
func (c *Conversation) copySelected() bool {
	if c.copyFrom == nil {
		return false
	}
	text := c.copyFrom()
	c.copyFrom = nil
	if text != "" {
		copyText(c.entry, text)
	}
	return text != ""
}

// debugKeys logs the prompt's key presses (TERMINUS_DEBUG_KEYS=1), to see what a system sends.
var debugKeys = os.Getenv("TERMINUS_DEBUG_KEYS") != ""

// --- the prompt ------------------------------------------------------------------------

// key handles the keys of Claude Code's prompt; those that edit the line are in promptEntry.
func (c *Conversation) key(key uint, mods gdk.ModifierType) bool {
	if c.suggest.key(key, mods) {
		return true
	}
	if n := len(c.cards); n > 0 && mods == 0 && c.entry.empty() {
		open := c.cards[n-1]
		switch {
		case key >= gdk.KEY_1 && key <= gdk.KEY_9 && open.choose(int(key-gdk.KEY_0)),
			(key == gdk.KEY_Return || key == gdk.KEY_KP_Enter) && !open.p.IsQuestion() && open.choose(1),
			key == gdk.KEY_Escape && open.choose(len(open.options)):
			c.escAt = time.Time{}
			return true
		}
	}
	typed := pressed(key, mods)
	key, mods, does := promptKey(key, mods)
	if does == "" {
		c.escAt = time.Time{}
		return true
	}
	ctrl := mods == gdk.ControlMask
	cmd := mac && mods == gdk.MetaMask // ⌘ on a Mac
	enter := key == gdk.KEY_Return || key == gdk.KEY_KP_Enter
	if key == gdk.KEY_ISO_Left_Tab || key == gdk.KEY_Tab && mods == gdk.ShiftMask {
		c.S.CycleMode()
		return true
	}
	if key != gdk.KEY_Escape {
		defer func() { c.escAt = time.Time{} }()
	}
	switch {
	case does == "prompt.new-line":
		if c.entry.Buffer().HasSelection() {
			c.entry.Buffer().DeleteSelection(true, true)
		}
		c.entry.insert("\n")
	case !c.shell && key == gdk.KEY_exclam && c.entry.empty():
		c.setShell(true)
	case c.shell && key == gdk.KEY_BackSpace && mods == 0 && c.entry.cursor().IsStart() && !c.entry.Buffer().HasSelection():
		c.setShell(false)
	case enter && mods == 0:
		text, at := []rune(c.entry.text()), c.entry.cursor().Offset()
		if at > 0 && text[at-1] == '\\' { // "\" + Enter: a new line
			buf := c.entry.Buffer()
			buf.Delete(buf.IterAtOffset(at-1), buf.IterAtOffset(at))
			c.entry.insert("\n")
		} else {
			c.submit()
		}
	case key == gdk.KEY_Escape && mods == 0:
		switch {
		case c.running != nil:
			c.running.cmd.Interrupt()
		case c.shell && c.entry.empty():
			c.setShell(false)
		case c.S.Busy:
			c.S.Interrupt()
		case time.Since(c.escAt) < 800*time.Millisecond:
			if c.entry.empty() && len(c.images) == 0 {
				c.rewind()
			}
			c.clearInput()
			c.escAt = time.Time{}
		default:
			c.escAt = time.Now()
			if !c.entry.empty() {
				c.hint(theApp.keyLabel("prompt.stop")+" again to clear", 800)
			}
		}
	case key == gdk.KEY_Up && mods == 0, ctrl && key == gdk.KEY_p:
		if c.entry.onEdgeRow(true) {
			return c.recall(1) || ctrl
		}
		if ctrl {
			c.entry.Emit("move-cursor", gtk.MovementDisplayLines, -1, false)
		}
		return ctrl
	case key == gdk.KEY_Down && mods == 0, ctrl && key == gdk.KEY_n:
		if c.entry.onEdgeRow(false) {
			return c.recall(-1) || ctrl
		}
		if ctrl {
			c.entry.Emit("move-cursor", gtk.MovementDisplayLines, 1, false)
		}
		return ctrl
	case ctrl && key == gdk.KEY_r:
		c.search.start()
	case mods == gdk.AltMask && key == gdk.KEY_p: // as in Claude Code
		c.bar.modelBtn.Popup()
	case mods == gdk.AltMask && key == gdk.KEY_t:
		if !c.S.NoThinking && c.S.AlwaysThinks() {
			c.hint(claude.ModelName(c.S.Model)+" always thinks: it can't be turned off", 3000)
			break
		}
		c.S.SetThinking(c.S.NoThinking)
		c.hint(map[bool]string{true: "Thinking off", false: "Thinking on"}[c.S.NoThinking], 2000)
	case ctrl && key == gdk.KEY_b && c.S.Waits():
		c.S.ToBackground()
	case does == "prompt.background" && typed != comboOf("<Ctrl>b"): // there is no command; Ctrl+B goes back a character
	case cmd && key == gdk.KEY_c && !c.entry.Buffer().HasSelection():
		return c.copySelected()
	case ctrl && key == gdk.KEY_c && !c.entry.Buffer().HasSelection():
		switch {
		case c.copySelected():
		case c.running != nil:
			c.running.cmd.Interrupt()
		case c.S.Busy && c.entry.empty() && len(c.images) == 0:
			c.S.Interrupt()
		default:
			c.clearInput()
		}
	case ctrl && key == gdk.KEY_l:
		c.clearInput()
	case ctrl && key == gdk.KEY_s:
		if strings.TrimSpace(c.entry.text()) != "" {
			c.stash = c.prompt()
			c.setPrompt("", true)
			c.hint("Put aside, back after the next prompt", 3000)
		} else {
			c.unstash()
		}
	case c.entry.key(key, mods):
	case (mods == gdk.ControlMask|gdk.ShiftMask || mac && mods == gdk.MetaMask|gdk.ShiftMask) && (key == gdk.KEY_V || key == gdk.KEY_v):
		// The text as it is: all of it, not a "[Pasted text]" in its place, and never a picture.
		clip := c.entry.Clipboard()
		clip.ReadTextAsync(context.Background(), func(res gio.AsyncResulter) {
			if text, err := clip.ReadTextFinish(res); err == nil && text != "" {
				c.entry.insert(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"))
			}
		})
	case (ctrl || cmd) && key == gdk.KEY_v:
		clip := c.entry.Clipboard()
		if f := clip.Formats(); f.ContainGType(gdk.GTypeTexture) && !f.ContainMIMEType("text/plain") {
			clip.ReadTextureAsync(context.Background(), func(res gio.AsyncResulter) {
				if t, err := clip.ReadTextureFinish(res); err == nil && t != nil {
					c.addImage("image/png", gdk.BaseTexture(t).SaveToPNGBytes().Data())
				}
			})
			return true
		}
		return false
	default:
		return false
	}
	return true
}

// prompt is what is being typed, as it is kept in the history: a command with its "!".
func (c *Conversation) prompt() string {
	if c.shell {
		return "! " + c.entry.text()
	}
	return c.entry.text()
}

// unsent is the prompt with all that was pasted, to go on with after a restart.
func (c *Conversation) unsent() string {
	if c.entry.empty() {
		return ""
	}
	return c.entry.ed.Full(c.prompt())
}

// setPrompt puts a text in the prompt, without suggestions for it.
func (c *Conversation) setPrompt(text string, atEnd bool) {
	command, shell := strings.CutPrefix(text, "!")
	c.setShell(shell)
	if shell {
		text = strings.TrimLeft(command, " ")
	}
	c.suggest.quiet = true
	c.entry.set(text, atEnd)
	c.suggest.quiet = false
}

// offerCommand puts a ! command from Claude's text into the prompt; what was typed there is put
// aside, as with Ctrl+S.
func (c *Conversation) offerCommand(cmd string) {
	// One put there by a link before is not kept.
	if now := c.prompt(); strings.TrimSpace(c.entry.text()) != "" && now != cmd && now != c.offered {
		if c.stash != "" {
			now += "\n" + c.stash
		}
		c.stash = now
		c.hint("What you typed is put aside, back after the next prompt", 3000)
	}
	c.setPrompt(cmd, true)
	c.offered = cmd
	c.Focus()
}

// conversationOf is the conversation that a widget is in.
func conversationOf(w gtk.Widgetter) *Conversation {
	win := windowOf(w)
	if win == nil {
		return nil
	}
	for _, t := range win.tabs() {
		if c, ok := t.(*Conversation); ok && gtk.BaseWidget(w).IsAncestor(c) {
			return c
		}
	}
	return nil
}

func (c *Conversation) unstash() {
	if c.stash != "" {
		c.setPrompt(c.stash, true)
		c.stash = ""
	}
}

func (c *Conversation) clearInput() {
	c.setPrompt("", true)
	c.images = nil
	c.showImages()
	c.histI = -1
	c.showPosition()
}

// recall shows the previous (1) or the next (-1) prompt; past the newest, the draft.
func (c *Conversation) recall(step int) bool {
	if c.histI == -1 {
		if step < 0 {
			return false
		}
		c.history = c.earlierPrompts()
		c.draft = c.prompt()
	}
	i := c.histI + step
	if i >= len(c.history) {
		return true // the oldest: stay
	}
	c.histI = i
	text := c.draft
	if i >= 0 {
		text = c.history[i]
	}
	// Going back the cursor is at the start, so that Up goes on; forward at the end.
	c.setPrompt(text, step < 0)
	c.showPosition()
	return true
}

func (c *Conversation) showPosition() {
	c.hintID++
	c.hintBox.SetVisible(c.histI >= 0)
	c.hintBox.SetText(fmt.Sprintf("%d/%d", c.histI+1, len(c.history)))
}

// hint is a short note at the prompt's right end.
func (c *Conversation) hint(text string, ms uint) {
	c.hintID++
	id := c.hintID
	c.hintBox.SetText(text)
	c.hintBox.SetVisible(true)
	after(ms, func() bool {
		if c.hintID == id {
			c.showPosition()
		}
		return false
	})
}

// Commands that Claude Code has in the terminal only.
func (c *Conversation) submit() {
	if !c.shell && strings.HasPrefix(c.entry.text(), "!") {
		c.setPrompt(c.entry.text(), true) // pasted with its "!"
	}
	shell, text := c.shell, strings.TrimSpace(c.entry.ed.Full(c.entry.text()))
	if !shell && c.ownCommand(text) {
		return
	}
	switch {
	case text == "" && (shell || len(c.images) == 0):
		return
	case c.far != nil && !c.loading: // the server starts claude if it doesn't run
	case c.S.Out == nil && c.loading && !shell:
		c.first = c.entry.text() // it goes once Claude runs
		return
	case c.S.Out == nil:
		c.hint("Claude is not running", 2000)
		return
	}
	if shell && c.running != nil {
		c.hint("Another command is running", 2000)
		return
	}
	if shell {
		c.remember("! " + text)
	} else if text != "" {
		c.remember(text)
	}
	c.setPrompt("", true)
	c.histI = -1
	c.showPosition()
	c.unstash()
	if shell {
		c.runShell(text)
	} else {
		c.send(text)
	}
}

func (c *Conversation) send(text string) {
	images := c.images
	c.images = nil
	c.showImages()
	var data []string
	for _, i := range images {
		data = append(data, i.Data)
	}
	c.stick = true
	if c.far == nil { // else it comes back from the server
		c.turnFrom = len(c.answers)
		c.addPrompt(text, data)
	}
	c.S.Prompt(text, images)
}

// --- pictures --------------------------------------------------------------------------

func (c *Conversation) addImage(mime string, data []byte) {
	c.images = append(c.images, claude.Image{MediaType: mime, Data: base64.StdEncoding.EncodeToString(data)})
	c.showImages()
}

func (c *Conversation) dropped(files *gdk.FileList) {
	for _, f := range files.Files() {
		path := f.Path()
		if path == "" {
			continue
		}
		_, kind := gio.ContentTypeGuess(path, nil)
		mime := gio.ContentTypeGetMIMEType(kind)
		if st, err := os.Stat(path); err == nil && slices.Contains(imageTypes, mime) && st.Size() < maxImage {
			if data, err := os.ReadFile(path); err == nil {
				c.addImage(mime, data)
				continue
			}
		}
		if c.notThere() { // the file is here
			continue
		}
		c.entry.insert(claude.ShellQuote(path) + " ")
	}
	c.Focus()
}

func (c *Conversation) showImages() {
	takeApart(c.attach)
	for i, img := range c.images {
		p := picture(img.Data, 80)
		if p == nil {
			continue
		}
		remove := gtk.NewButtonFromIconName("window-close-symbolic")
		remove.SetCSSClasses([]string{"circular", "osd"})
		remove.SetTooltipText("Remove")
		remove.SetVAlign(gtk.AlignStart)
		remove.SetHAlign(gtk.AlignEnd)
		remove.ConnectClicked(func() {
			c.images = slices.Delete(c.images, i, i+1)
			c.showImages()
		})
		over := gtk.NewOverlay()
		over.SetChild(p)
		over.AddOverlay(remove)
		c.attach.Append(over)
	}
	c.attach.SetVisible(len(c.images) > 0)
	if c.pane != nil {
		c.pane.win.app.Save()
	}
}
