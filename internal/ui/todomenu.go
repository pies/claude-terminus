package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/graphene"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"terminus/internal/server"
	"terminus/internal/todo"
)

// A task's right-click menu, and the dialogs it opens.

func (v *todoView) taskMenu(row *gtk.Box, x, y float64, it *todo.Item, theme string, compose func()) {
	pop, box := gtk.NewPopover(), vbox(0, "split-menu")
	pop.SetHasArrow(false)
	item := func(text string, f func()) { menuRow(pop, box, text, f) }
	box.Append(v.priorityRow(it, pop.Popdown))
	if it.ID != "" && !it.Done {
		box.Append(v.kindRow(it, pop.Popdown))
	}
	box.Append(separator())
	item("Edit…", func() { v.askEdit(it, theme) })
	if it.ID != "" {
		item("Add Subtask…", func() { v.askSub(it) })
	}
	item("History…", func() { v.showHistory(it, nil, false) })
	item("Copy", func() { copyText(v, it.Text) })
	item("Start a Session for This", compose)
	e, waits := v.list.Events()[it.ID]
	item("Wait For…", func() { v.askEvent(it, e) })
	if waits && e.ToCheck() && !it.Done {
		item("Check If It Happened", func() { v.list.RunCheck(v.list.EventCheck(it, e)) })
	}
	if waits {
		item("Stop Waiting", func() { v.list.ClearEvent(it.ID) })
	}
	if todo.CanResolve(it) {
		// What the app does by itself for a task once its MRs are merged, now. It runs hidden,
		// with its card in the list; the task is ticked, or says why it is not done.
		item("Check If It's Done", func() { v.list.RunCheck(v.list.ResolveNow(it, time.Now())) })
	}
	first := true
	for _, w := range v.app.windows {
		for _, c := range w.conversations() {
			if c.S.Out == nil {
				continue // it was not opened yet
			}
			if first {
				first = false
				box.Append(separator())
				box.Append(label("Send to", "dim-label", "caption-heading", "menu-heading"))
			}
			name := c.Label()
			if w.project != nil {
				name += " · " + w.project.Label()
			}
			item(name, func() {
				if c.S.Out != nil && !c.closed {
					c.send(v.list.Brief(it, theme))
					v.app.focus(c)
				}
			})
		}
	}
	pop.SetChild(box)
	pop.SetParent(v)
	if p, ok := row.ComputePoint(v, graphene.NewPointAlloc().Init(float32(x), float32(y))); ok {
		at := gdk.NewRectangle(int(p.X()), int(p.Y()), 1, 1)
		pop.SetPointingTo(&at)
	}
	pop.ConnectClosed(func() { idle(pop.Unparent) })
	pop.Popup()
}

// askEvent asks what a task waits for: a time, something to check, or both.
func (v *todoView) askEvent(it *todo.Item, e todo.Event) {
	title, _ := todo.Split(it.Text)
	when, what := gtk.NewEntry(), gtk.NewEntry()
	when.SetPlaceholderText("A time: 2026-12-16 09:00, 16.12, 09:00")
	what.SetPlaceholderText("Or something to check: odyssey-go 1.10.0 on prod")
	if !e.At.IsZero() {
		when.SetText(e.At.Format("2006-01-02 15:04"))
	}
	what.SetText(e.What)
	email := gtk.NewEntry()
	email.SetPlaceholderText("Or a reply to an email: its subject, who, when, or its link")
	email.SetText(e.Email)
	for _, f := range []*gtk.Entry{when, what, email} {
		f.SetActivatesDefault(true)
	}
	fail := wrapped("", "error")
	fail.SetVisible(false)
	// Or another task, to be done first: the open ones, by their titles.
	ids, names := []string{""}, []string{"No other task first"}
	var walk func(items []*todo.Item, theme string)
	walk = func(items []*todo.Item, theme string) {
		for _, o := range items {
			if !o.Done && o.ID != "" && o.ID != it.ID && len(o.Children) == 0 {
				t, _ := todo.Split(o.Text)
				if theme != "" {
					t = theme + ": " + t
				}
				ids, names = append(ids, o.ID), append(names, "After: "+todo.Bare(t))
			}
			name := theme
			if o.Depth == 0 && len(o.Children) > 0 {
				name = o.Name()
			} else if o.Group() {
				name += ": " + o.Name()
			}
			walk(o.Children, name)
		}
	}
	walk(todo.Parse(v.list.Text()), "")
	after := gtk.NewDropDownFromStrings(names)
	if i := slices.Index(ids, e.After); i > 0 {
		after.SetSelected(uint(i))
	}
	after.SetTooltipText("A task to be done first: you are told when it is ticked")
	box := vbox(8)
	box.Append(when)
	box.Append(what)
	box.Append(email)
	box.Append(after)
	box.Append(fail)
	d := adw.NewAlertDialog("Wait For…", title+"\n\nYou are told when it happens. A time is watched by the app, and so is a task to be done first; something to check, or a reply to an email, is looked into every half hour, from then on.")
	d.SetExtraChild(box)
	d.AddResponse("cancel", "Cancel")
	d.AddResponse("ok", "Wait")
	d.SetResponseAppearance("ok", adw.ResponseSuggested)
	d.SetDefaultResponse("ok")
	d.SetCloseResponse("cancel")
	d.SetResponseEnabled("ok", true)
	d.ConnectResponse(func(r string) {
		defer v.Focus()
		if r != "ok" {
			return
		}
		var at time.Time
		if text := strings.TrimSpace(when.Text()); text != "" {
			t, err := todo.ParseWhen(text, time.Now())
			if err != nil {
				if v.win != nil {
					v.win.say("Not a time", err.Error())
				}
				return
			}
			at = t
		}
		v.list.SetEvent(it.ID, at, what.Text(), ids[after.Selected()], email.Text())
	})
	d.Present(v)
	when.GrabFocus()
}

// priorityRow sets an item's priority: P1 to P5, or none (–), the one it has marked.
func (v *todoView) priorityRow(it *todo.Item, done func()) *gtk.Box {
	row := hbox(2, "todo-prio-row")
	now := v.list.Priorities()[it.ID]
	for p := 1; p <= 6; p++ {
		text, set := fmt.Sprintf("P%d", p), p
		if p == 6 {
			text, set = "–", 0
		}
		b := gtk.NewButtonWithLabel(text)
		b.AddCSSClass("flat")
		if set == now {
			b.AddCSSClass("todo-prio-now")
		}
		if set == 0 {
			b.SetTooltipText("No priority")
		} else {
			b.SetTooltipText(fmt.Sprintf("Priority %d of 5 (P1 is the most urgent)", set))
		}
		b.ConnectClicked(func() {
			done()
			v.later(func() { v.list.SetPriority(it.ID, set) })
		})
		row.Append(b)
	}
	return row
}

// showHistory shows what happened to a task, and who did it, the newest first.
func (v *todoView) showHistory(it *todo.Item, h []todo.Change, asked bool) {
	title, _ := todo.Split(it.Text)
	if f := v.app.farList(v.list); f != nil && !asked {
		go func() {
			r, err := f.link.ask(server.Call{Do: "list-history", Key: f.id, Text: it.ID})
			idle(func() {
				if err != nil {
					r = &server.Reply{}
				}
				v.showHistory(it, r.History, true)
			})
		}()
		return
	}
	if !asked {
		h = v.list.History(it.ID)
	}
	box := vbox(6)
	if len(h) == 0 {
		box.Append(wrapped("Nothing yet: the history starts with the next change.", "dim-label"))
	}
	for i := len(h) - 1; i >= 0; i-- {
		c := h[i]
		line := vbox(0)
		head := label(c.At.Format("Mon 2 Jan 15:04")+" · "+v.who(c.Who), "caption", "dim-label")
		head.SetXAlign(0)
		line.Append(head)
		line.Append(wrapped(capital(c.What)))
		box.Append(line)
	}
	scroll := gtk.NewScrolledWindow()
	scroll.SetChild(box)
	scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	scroll.SetMaxContentHeight(420)
	scroll.SetPropagateNaturalHeight(true)
	d := adw.NewAlertDialog("History", title)
	d.SetExtraChild(scroll)
	d.AddResponse("close", "Close")
	d.SetCloseResponse("close")
	d.ConnectResponse(func(string) { v.Focus() })
	d.Present(v)
}

// who names who changed a task, for its history.
func (v *todoView) who(who string) string {
	if id, ok := strings.CutPrefix(who, "session:"); ok {
		for c := range v.app.conversations() {
			if c.S.ID == id {
				return "session “" + c.Label() + "”"
			}
		}
		return "a session"
	}
	switch who {
	case "you":
		return "you"
	case "update":
		return "the list's update"
	case "check":
		return "a check"
	case "app":
		return "the app"
	}
	return who
}

// askEdit changes a task: its title and details, its theme, and who it came from.
func (v *todoView) askEdit(it *todo.Item, theme string) {
	title, details := todo.Split(it.Text)
	o := v.list.Origins()[it.ID]
	rows := gtk.NewListBox()
	rows.AddCSSClass("boxed-list")
	rows.SetSelectionMode(gtk.SelectionNone)
	field := func(name, text string) *adw.EntryRow {
		e := adw.NewEntryRow()
		e.SetTitle(name)
		e.SetText(text)
		e.SetActivatesDefault(true)
		rows.Append(e)
		return e
	}
	titleF := field("Task", title)
	detailsF := field("Details", details)
	// The themes and groups, by their names; the one it is under first chosen.
	names := []string{"No theme"}
	at := 0
	for _, name := range todo.Places(v.list.Text(), it.ID) {
		names = append(names, capital(name))
		if strings.EqualFold(name, strings.TrimSpace(theme)) {
			at = len(names) - 1
		}
	}
	prioF := adw.NewComboRow()
	prioF.SetTitle("Priority")
	prioF.SetModel(gtk.NewStringList([]string{"None", "P1 (the most urgent)", "P2", "P3", "P4", "P5"}))
	prioF.SetSelected(uint(v.list.Priorities()[it.ID]))
	themeF := adw.NewComboRow()
	themeF.SetTitle("Theme")
	themeF.SetModel(gtk.NewStringList(names))
	themeF.SetSelected(uint(at))
	rows.Append(themeF)
	rows.Append(prioF)
	whoF := field("From: who asked for it", o.Who)
	viaF := field("Via: Slack, email, a meeting", o.Via)
	linkF := field("Link: the message it came in", o.Link)
	d := adw.NewAlertDialog("Edit Task", "")
	d.SetExtraChild(rows)
	d.AddResponse("cancel", "Cancel")
	d.AddResponse("ok", "Save")
	d.SetResponseAppearance("ok", adw.ResponseSuggested)
	d.SetDefaultResponse("ok")
	d.SetCloseResponse("cancel")
	d.ConnectResponse(func(r string) {
		defer v.Focus()
		if r != "ok" {
			return
		}
		text := strings.TrimSpace(titleF.Text())
		if d := strings.TrimSpace(detailsF.Text()); d != "" {
			text += " | " + d
		}
		to := ""
		if i := themeF.Selected(); i > 0 {
			to = names[i]
		}
		was := theme
		if at == 0 {
			was = ""
		}
		err := v.list.EditItem(it.ID, text, was, to, todo.Origin{Who: whoF.Text(), Via: viaF.Text(), Link: linkF.Text()})
		if err == nil {
			err = v.list.SetPriority(it.ID, int(prioF.Selected()))
		}
		if err != nil && v.win != nil {
			v.win.say("Not saved", err.Error())
		}
	})
	d.Present(v)
	titleF.GrabFocus()
}

// askSub asks for a subtask of a task, and puts it under it.
func (v *todoView) askSub(it *todo.Item) {
	rows := gtk.NewListBox()
	rows.AddCSSClass("boxed-list")
	rows.SetSelectionMode(gtk.SelectionNone)
	field := func(name string) *adw.EntryRow {
		e := adw.NewEntryRow()
		e.SetTitle(name)
		e.SetActivatesDefault(true)
		rows.Append(e)
		return e
	}
	titleF, detailsF := field("Subtask"), field("Details")
	title, _ := todo.Split(it.Text)
	d := adw.NewAlertDialog("Add Subtask", "Under “"+capital(todo.Bare(title))+"”")
	d.SetExtraChild(rows)
	d.AddResponse("cancel", "Cancel")
	d.AddResponse("ok", "Add")
	d.SetResponseAppearance("ok", adw.ResponseSuggested)
	d.SetDefaultResponse("ok")
	d.SetCloseResponse("cancel")
	d.ConnectResponse(func(r string) {
		defer v.Focus()
		text := strings.TrimSpace(titleF.Text())
		if r != "ok" || text == "" {
			return
		}
		if d := strings.TrimSpace(detailsF.Text()); d != "" {
			text += " | " + d
		}
		// It shows under its task, unfolded.
		v.list.State.Collapsed = slices.DeleteFunc(v.list.State.Collapsed, func(k string) bool { return k == "^"+it.ID })
		if _, err := v.list.AddUnder(it, text); err != nil && v.win != nil {
			v.win.say("Not added", err.Error())
		}
	})
	d.Present(v)
	titleF.GrabFocus()
}
