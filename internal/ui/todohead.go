package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
)

// The To Do list's header: its buttons, in the To Do tool window's header; and the tick that
// keeps the list up to date.

// addButton adds a task: a button with its field in a popover below it.
func (v *todoView) addButton() *gtk.MenuButton {
	v.entry.SetPlaceholderText("Add a task")
	v.entry.AddCSSClass("todo-add")
	v.entry.SetWidthChars(34)
	v.entry.SetTooltipText("Enter adds it; Claude then puts it where it belongs")
	pop := gtk.NewPopover()
	pop.SetChild(v.entry)
	pop.SetHAlign(gtk.AlignStart) // it is near the left edge: it opens to the right
	v.entry.ConnectActivate(func() {
		text := strings.TrimSpace(v.entry.Text())
		v.entry.SetText("")
		if text != "" {
			v.list.Add(text)
		}
		pop.Popdown()
	})
	b := gtk.NewMenuButton()
	b.SetIconName("ct-add-symbolic")
	b.SetTooltipText("Add a task")
	b.SetPopover(pop)
	b.AddCSSClass("todo-add-button")
	b.SetVAlign(gtk.AlignCenter)
	return b
}

// themesButton makes v.themesBtn: a click shows the themes' list at the left of the list, or
// hides it (the caller connects that); pointing at it a second, while that list is hidden, shows
// the themes in a popover. stop ends a pointing that is under way.
func (v *todoView) themesButton() (pop *gtk.Popover, stop func()) {
	v.themesBtn = gtk.NewButtonFromIconName("view-list-symbolic")
	v.themesBtn.AddCSSClass("flat")
	// No tooltip: it would come before the popover, and cover it.
	v.themesBtn.SetVAlign(gtk.AlignCenter)
	pop, list := gtk.NewPopover(), vbox(0, "todo-nav")
	pop.SetChild(list)
	pop.SetHAlign(gtk.AlignStart)
	pop.SetAutohide(false) // it shows on pointing: it must not take the pointer
	pop.SetParent(v.themesBtn)
	v.ConnectDestroy(pop.Unparent)
	hovering, inPop := 0, false // hovering: which pointing it is, 0 for none
	closeSoon := func() {
		after(400, func() bool {
			if hovering == 0 && !inPop {
				pop.Popdown()
			}
			return false
		})
	}
	hover := gtk.NewEventControllerMotion()
	hover.ConnectEnter(func(float64, float64) {
		hovering++
		n := hovering
		after(1000, func() bool {
			if hovering == n && !v.list.State.ShowNav {
				pop.Popup()
			}
			return false
		})
	})
	hover.ConnectLeave(func() { hovering = 0; closeSoon() })
	control(v.themesBtn, hover)
	inside := gtk.NewEventControllerMotion()
	inside.ConnectEnter(func(float64, float64) { inPop = true })
	inside.ConnectLeave(func() { inPop = false; closeSoon() })
	control(pop, inside)
	pop.ConnectShow(func() { v.fillThemes(pop, list) })
	return pop, func() { hovering = 0 }
}

// fillThemes lists the themes in the popover, as the side list has them: a click goes there.
func (v *todoView) fillThemes(pop *gtk.Popover, list *gtk.Box) {
	for c := list.FirstChild(); c != nil; c = list.FirstChild() {
		list.Remove(c)
	}
	for i, name := range v.navNames {
		line := hbox(12)
		l := label(name)
		l.SetHExpand(true)
		l.SetEllipsize(pango.EllipsizeEnd)
		l.SetMaxWidthChars(30)
		line.Append(l)
		line.Append(label(fmt.Sprint(v.navCounts[i]), "numeric", "todo-nav-count"))
		b := gtk.NewButton()
		b.AddCSSClass("flat")
		b.SetChild(line)
		if i < len(v.here) && v.here[i].HasCSSClass("here") {
			b.AddCSSClass("here")
		}
		b.ConnectClicked(func() {
			pop.Popdown()
			if i < len(v.navGo) {
				v.navGo[i]() // as a click in the side list
			}
		})
		list.Append(b)
	}
}

// optionsButton is the ⋮ with the list's own options.
func (v *todoView) optionsButton() *gtk.MenuButton {
	more := gtk.NewMenuButton()
	more.SetIconName("view-more-symbolic")
	more.SetTooltipText("Options")
	more.AddCSSClass("flat")
	more.SetVAlign(gtk.AlignCenter)
	more.SetCreatePopupFunc(func(b *gtk.MenuButton) {
		pop, items := gtk.NewPopover(), vbox(0, "split-menu")
		done := gtk.NewCheckButtonWithLabel("Show Done Tasks")
		done.SetTooltipText("Done tasks too, and those closed in the last 7 days")
		done.SetActive(!v.list.State.HideDone)
		done.ConnectToggled(func() {
			if hide := !done.Active(); hide != v.list.State.HideDone {
				v.list.State.HideDone = hide
				idle(v.list.SaveView)
			}
		})
		done.AddCSSClass("todo-menu-check")
		items.Append(done)
		items.Append(separator())
		list := v.list
		refresh := menuRow(pop, items, "Update Now", list.Refresh)
		refresh.SetTooltipText("Read Jira, the notes and the sessions again")
		refresh.SetSensitive(!list.Paused() && !list.Busy())
		if v.app.listComputer(list) == nil && list.Source != "" {
			menuRow(pop, items, "Open My Notes", func() { openPath(list.Source, 0, v) })
		}
		menuRow(pop, items, "Undo Last Update", list.Undo).SetSensitive(list.CanUndo())
		v.listRows(pop, items)
		pop.SetChild(items)
		b.SetPopover(pop)
	})
	return more
}

// tick, each second while the view is in a window, shows the list again when it changed, and
// the feed; each half minute, it looks for changes in the sources, and starts the checks and
// events that are due.
func (v *todoView) tick() {
	list := v.list
	open, seen, ticks := true, -1, 0
	v.ConnectDestroy(func() { open = false })
	after(1000, func() bool {
		if !open || v.win == nil && ticks > 5 {
			return false // it is no longer in a window
		}
		if now := list.Version(); now != seen {
			seen = now
			v.render()
			v.app.showTaskBars(list)
		}
		v.feed.update()
		if ticks++; ticks%30 == 3 && list.IsCopy() { // its server does the rest
			v.showStatus()
			if v.byNext() {
				v.render()
			}
		} else if ticks%30 == 3 {
			list.Look()
			v.showStatus()
			if v.byNext() {
				v.render() // what was put back returns in the morning
			}
			if q, ok := list.NextResolve(time.Now()); ok {
				v.startCheck(q) // a task that may be done: a session checks it
			}
			for _, e := range list.DueEvents(time.Now()) { // a time came
				v.app.eventHappened(list, e)
			}
			if q, ok := list.NextEventCheck(time.Now()); ok {
				v.startCheck(q) // has what a task waits for happened?
			}
		}
		return true
	})
}
