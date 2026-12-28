package ui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/server"
)

// Move Session to Computer…: the session goes on there, in this tab. The servers do it
// (internal/server/move.go); here the user says where, and sees what doesn't go along.

// mover is the dialog.
type mover struct {
	*adw.AlertDialog
	w     *Window
	c     *Conversation
	to    []*computer // nil: this one
	drop  *gtk.DropDown
	path  *gtk.Entry
	about *gtk.Label
	from  *server.Folder // the session's folder, once it is known
	asked int            // the folder there: only the last answer counts
	typed bool           // the user chose the folder
	set   bool           // the text is being set here
}

func wayTo(on *computer) []string {
	if on == nil {
		return nil
	}
	return on.Way
}

func nameOf(on *computer) string {
	if on == nil {
		return "this computer"
	}
	return on.Name
}

func (w *Window) moveAway(c *Conversation) {
	switch {
	case len(w.app.computers) == 0:
		w.say("There Is No Other Computer", "Add one in Preferences > Server first. Its sessions can then be used from here, and moved.")
		return
	case c.far == nil:
		w.say("The Server Doesn't Have This Session", "Turn on “Keep sessions running” in the Preferences and open the session again: the server moves it.")
		return
	case c.Working() || len(c.S.Pending)+len(c.S.Background)+len(c.S.Agents) > 0:
		c.hint("Claude is still working: wait until it is done, or stop it", 3000)
		return
	}
	m := &mover{AlertDialog: adw.NewAlertDialog("Move Session to Another Computer", ""), w: w, c: c, path: gtk.NewEntry(), about: wrapped("", "dim-label")}
	var names []string
	for _, on := range append([]*computer{nil}, w.app.computers...) {
		if on != c.computer {
			m.to = append(m.to, on)
			names = append(names, strings.ToUpper(nameOf(on)[:1])+nameOf(on)[1:])
		}
	}
	m.drop = gtk.NewDropDownFromStrings(names)
	m.path.SetActivatesDefault(true)
	box := vbox(8)
	add := func(name string, field gtk.Widgetter) {
		l := label(name, "heading")
		l.SetXAlign(0)
		box.Append(l)
		box.Append(field)
	}
	add("Computer", m.drop)
	add("Folder there", m.path)
	box.Append(m.about)
	m.SetExtraChild(box)
	m.AddResponse("cancel", "Cancel")
	m.AddResponse("move", "Move")
	m.SetResponseAppearance("move", adw.ResponseSuggested)
	m.SetResponseEnabled("move", false)
	m.SetDefaultResponse("move")
	m.SetCloseResponse("cancel")
	onProperty(m.drop, "selected", func() { m.typed = false; m.suggest() })
	m.path.ConnectChanged(func() {
		if !m.set {
			m.typed = true
			m.check()
		}
	})
	m.ConnectResponse(func(r string) {
		if r == "move" && !c.closed {
			m.move()
		} else {
			c.Focus()
		}
	})
	m.Present(w)
	m.folder(c.computer, c.S.Cwd, func(f *server.Folder, err error) {
		m.from = f
		m.check()
	})
	m.suggest()
}

func (m *mover) target() *computer { return m.to[min(int(m.drop.Selected()), len(m.to)-1)] }

// ask asks a computer's server something, and calls done in the main loop.
func askServer(on *computer, call server.Call, done func(*server.Reply, error)) {
	go func() {
		l := &theApp.link
		if on != nil {
			l = &on.link
		}
		k, err := l.to()
		var r *server.Reply
		switch {
		case err != nil:
		case !k.Moves && on == nil:
			err = errOldServer
		case !k.Moves:
			err = fmt.Errorf("Update Claude Terminus on %s first", nameOf(on))
		default:
			r, err = k.Call(call)
		}
		if err == nil && on != nil {
			_, err = on.itself() // its home folder, for the paths
		}
		idle(func() { done(r, err) })
	}()
}

func (m *mover) folder(on *computer, path string, done func(*server.Folder, error)) {
	askServer(on, server.Call{Do: "folder", Text: path}, func(r *server.Reply, err error) {
		if err != nil {
			done(nil, err)
			return
		}
		done(r.Folder, nil)
	})
}

func shortOn(on *computer, path string) string {
	if on != nil {
		return on.shortPath(path)
	}
	return claude.ShortPath(path)
}

func fullOn(on *computer, path string) string {
	path = strings.TrimSpace(path)
	if on != nil {
		return on.fullPath(path)
	}
	if path == "" {
		return ""
	}
	return pathFrom(claude.Home, path)
}

// suggest puts in the folder of the same path there, from its home folder on.
func (m *mover) suggest() {
	m.setPath(shortOn(m.c.computer, m.c.S.Cwd))
	m.check()
}

func (m *mover) setPath(path string) {
	m.set = true
	m.path.SetText(path)
	m.path.SetPosition(-1)
	m.set = false
}

// check asks about the folder there, and says what the user should know.
func (m *mover) check() {
	m.asked++
	n, on := m.asked, m.target()
	m.SetResponseEnabled("move", false)
	if strings.TrimSpace(m.path.Text()) == "" {
		m.about.SetText("")
		return
	}
	m.about.SetText("Asking " + nameOf(on) + "…")
	look := func() {
		m.folder(on, fullOn(on, m.path.Text()), func(there *server.Folder, err error) {
			if n != m.asked {
				return
			}
			if err != nil {
				m.about.SetText(err.Error())
				return
			}
			if !there.There && there.Like != "" && !m.typed {
				m.setPath(shortOn(on, there.Like))
				m.typed = true
				m.check()
				return
			}
			m.about.SetText(moveText(m.from, there, nameOf(m.c.computer), nameOf(on)))
			m.SetResponseEnabled("move", there.There)
		})
	}
	if on == nil {
		look()
		return
	}
	askServer(on, server.Call{Do: "ping"}, func(_ *server.Reply, err error) { // its home folder is known then
		switch {
		case n != m.asked:
		case err != nil:
			m.about.SetText(err.Error())
		default:
			look()
		}
	})
}

// moveText is what the user should know. from may be nil: not known.
func moveText(from, there *server.Folder, here, to string) string {
	if !there.There {
		return "There is no such folder on " + to + "."
	}
	var lines []string
	if from != nil {
		var stays []string
		if from.Changed > 0 {
			stays = append(stays, plural(from.Changed, "changed file")+" not committed")
		}
		if from.Unpushed > 0 {
			stays = append(stays, plural(from.Unpushed, "commit")+" not pushed")
		}
		if len(stays) > 0 {
			lines = append(lines, "Stays on "+here+": "+strings.Join(stays, ", ")+".")
		}
		switch {
		case from.Repo != "" && there.Repo != from.Repo:
			lines = append(lines, "The folder there is not from the same repository.")
		case from.Repo != "" && from.Branch != there.Branch:
			lines = append(lines, fmt.Sprintf("The branch is %s on %s, and %s on %s.", branchName(from.Branch), here, branchName(there.Branch), to))
		}
	}
	if there.Changed > 0 {
		lines = append(lines, "The folder there has "+plural(there.Changed, "changed file")+" of its own.")
	}
	return strings.Join(append(lines, "The conversation moves; files don't. /rewind can't bring back files from before the move."), "\n")
}

func branchName(b string) string {
	if b == "" {
		return "none"
	}
	return "“" + b + "”"
}

func (m *mover) move() {
	c, w, on := m.c, m.w, m.target()
	cwd := fullOn(on, m.path.Text())
	wait := adw.NewAlertDialog("Moving the Session…", "A long conversation takes a while.")
	spinner := adw.NewSpinner()
	spinner.SetSizeRequest(32, 32)
	wait.SetExtraChild(spinner)
	wait.SetCanClose(false)
	wait.Present(w)
	call := server.Call{Do: "move", Move: &server.Move{Session: c.S.ID, From: wayTo(c.computer), To: wayTo(on), Cwd: cwd}}
	askServer(nil, call, func(_ *server.Reply, err error) {
		wait.ForceClose()
		if err != nil {
			w.say("The Session Was Not Moved", err.Error())
			return
		}
		c.movedTo(on, cwd)
	})
}

// movedTo puts the session in a tab in this one's place, on the computer where it is now.
func (c *Conversation) movedTo(on *computer, cwd string) {
	p := c.pane
	if c.closed || p == nil {
		return
	}
	st := c.state()
	st.Computer, st.Cwd, st.Fork, st.At, st.Dirs = "", cwd, "", "", nil
	accounts := claude.Accounts()
	if on != nil {
		st.Computer, accounts = on.id(), nil
		if about := on.about.Load(); about != nil {
			accounts = about.Accounts
		}
	}
	if !slices.Contains(accounts, st.Account) {
		st.Account = "" // the main one
	}
	page := p.view.Page(c)
	c.moved, c.goesOn = true, true
	if now := p.restoreAt(st, p.view.PagePosition(page)+1); now != nil {
		p.view.SetSelectedPage(now)
	}
	p.view.ClosePage(page)
	p.win.app.Save()
}
