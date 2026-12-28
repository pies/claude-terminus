package ui

import (
	"cmp"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/todo"
)

// --- sessions without a tab ----------------------------------------------------------------

// hidden are the sessions that run without a tab. (Not those whose tab is dragged.)
func (a *App) hidden() (out []*Conversation) {
	for c := range a.conversations() {
		if c.home != nil && c.pane == nil {
			out = append(out, c)
		}
	}
	return out
}

func (a *App) endHidden(c *Conversation) {
	delete(a.byTab, glib.InternObject(c).Native())
	a.waits = append(a.waits, c.Close())
}

// --- checks --------------------------------------------------------------------------------

// checkModel runs the sessions that check tasks: they come often, and need no more.
const checkModel = "sonnet"

func (v *todoView) startCheck(q todo.Question) {
	a, list := v.app, v.list
	if list.IsCopy() {
		list.RunCheck(q)
		return
	}
	w := a.workWindow(list)
	if w == nil {
		w = v.win
	}
	if w == nil {
		return
	}
	c := NewConversation(newID(), cmp.Or(list.Folder, w.projectFolder(), claude.Home), w.Account(), checkModel, false)
	c.home = w
	c.S.Title = firstWords(cmp.Or(q.About, q.Label))
	c.first = q.Told()
	c.allow = q.Allow
	c.entry.set(c.first, true)
	c.watch = func() { a.watchCheck(list, c) }
	a.byTab[glib.InternObject(c).Native()] = c
	list.StartCheck(q, c.S.ID)
	c.Open()
	if c.S.Out != nil {
		c.S.Rename(c.S.Title) // also for when it is opened again
	}
}

// watchCheck is called when something changed in a check's session.
func (a *App) watchCheck(list *todo.Compiler, c *Conversation) {
	id, s := c.S.ID, c.S
	mark := func() { a.markTodo(list) }
	end := func(state, result string) {
		c.watch = nil
		list.SetCheck(id, state, result)
		mark()
		if c.pane == nil && !c.closed {
			idle(func() {
				if c.pane == nil && !c.closed { // not shown meanwhile
					a.endHidden(c)
				}
			})
		}
	}
	switch {
	case c.closed:
		end("failed", "It was stopped before it was done.")
	case len(s.Pending) > 0:
		text := s.WaitingText()
		if p := s.Pending[0]; p.CanAllow() {
			text = "Claude asks for permission: " + p.Detail()
		}
		if k := list.Check(id); k != nil && k.State != "waiting" {
			mark()
		}
		list.SetCheck(id, "waiting", text)
	case c.Working():
		list.SetCheck(id, "running", "")
	case c.login != nil:
		end("failed", "This account is not logged in to Claude.")
	case s.Out == nil:
		end("failed", "Claude stopped before it was done.")
	case c.first != "": // not sent yet
	case s.Error != "":
		end("failed", s.Error)
	case s.Interrupted:
		end("failed", "You stopped it.")
	case len(s.Background)+len(s.Agents) > 0: // it goes on when they are done
		list.SetCheck(id, "running", "")
	case len(c.answers) == 0:
		end("failed", "Claude gave no answer.")
	default:
		end("done", todo.ShortResult(c.answers[len(c.answers)-1].text))
	}
}

// markTodo is for news in a list that isn't in sight.
func (a *App) markTodo(list *todo.Compiler) {
	for _, v := range a.todoViews() {
		if w := v.win; v.list == list && w != nil && !w.todoSeen() {
			w.todoBtn.AddCSSClass("todo-attention")
		}
	}
}

func (a *App) checkSession(id string) *Conversation {
	for c := range a.conversations() {
		if c.S.ID == id {
			return c
		}
	}
	return nil
}

// showCheck puts a check's session in a tab, or goes there.
func (v *todoView) showCheck(k todo.Check) {
	w := v.app.workWindow(v.list)
	if v.win != nil {
		w = v.win
	}
	if w == nil {
		return
	}
	if on := v.app.listComputer(v.list); on != nil {
		w.showCheckThere(on, v.list, k)
		return
	}
	if c := v.app.checkSession(k.Session); c != nil {
		if c.pane == nil {
			w.inTab(c)
		} else {
			v.app.focus(c)
		}
		return
	}
	if info, err := claude.ReadInfo(claude.FindTranscript(k.Session)); err == nil {
		w.OpenSession(info, w.Account(), "")
	} else {
		w.say("The session is gone", "Its conversation is no longer on this computer.")
	}
}

func (v *todoView) check(k todo.Check, framed bool) *gtk.Box {
	box, top, texts := vbox(8, "todo-ask"), hbox(8), vbox(2)
	texts.SetHExpand(true)
	if k.About != "" && !framed { // in its task's frame the task says it
		texts.Append(wrapped(k.About, "todo-about"))
	}
	texts.Append(wrapped(k.Text, "todo-quiet"))
	top.Append(texts)
	tip := "Dismiss"
	if !k.Over() {
		tip = "Stop and dismiss"
	}
	dismiss := iconButton("window-close-symbolic", tip, func() {
		v.later(func() {
			if c := v.app.checkSession(k.Session); c != nil && !k.Over() && !v.list.IsCopy() {
				c.watch = nil
				if c.pane == nil {
					v.app.endHidden(c)
				} else {
					c.S.Interrupt()
				}
			}
			v.list.DropCheck(k.Session)
		})
	})
	dismiss.AddCSSClass("todo-close")
	dismiss.SetVAlign(gtk.AlignStart)
	top.Append(dismiss)
	box.Append(top)

	line := hbox(8)
	buttons := hbox(6)
	button := func(text, css string, f func()) {
		b := gtk.NewButtonWithLabel(text)
		b.SetCSSClasses([]string{"pill", css})
		b.ConnectClicked(func() { v.later(f) })
		buttons.Append(b)
	}
	switch k.State {
	case "running":
		line.Append(adw.NewSpinner())
		line.Append(label("Claude is looking into it…", "todo-quiet"))
	case "waiting":
		line.Append(wrapped(k.Result))
		if v.list.IsCopy() {
			if k.Asks {
				button("Allow", "todo-run", func() { v.list.AllowCheck(k.Session) })
			}
		} else if c := v.app.checkSession(k.Session); c != nil && len(c.S.Pending) > 0 && c.S.Pending[0].CanAllow() {
			p := c.S.Pending[0]
			button("Allow", "todo-run", func() {
				if p.Open {
					c.S.Allow(p, false)
				}
			})
		}
	case "done":
		result := markdownBox(k.Result, cmp.Or(v.list.Folder, claude.Home))
		result.AddCSSClass("todo-result")
		line.Append(result)
	default:
		line.Append(wrapped(k.Result, "error"))
		button("Run Again", "todo-run", func() { v.startCheck(k.Question) })
	}
	box.Append(line)
	if v.list.IsCopy() || v.app.checkSession(k.Session) != nil || claude.FindTranscript(k.Session) != "" {
		button("Show Session", "todo-option", func() { v.showCheck(k) })
	}
	box.Append(buttons)
	return box
}
