package ui

import (
	"cmp"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/todo"
)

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
	if c := v.app.checkSession(k.Session); c != nil {
		v.app.focus(c)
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
		if k.Asks {
			button("Allow", "todo-run", func() { v.list.AllowCheck(k.Session) })
		}
	case "done":
		result := markdownBox(k.Result, cmp.Or(v.list.Folder, claude.Home))
		result.AddCSSClass("todo-result")
		line.Append(result)
	default:
		line.Append(wrapped(k.Result, "error"))
		button("Run Again", "todo-run", func() { v.list.RunCheck(k.Question) })
	}
	box.Append(line)
	button("Show Session", "todo-option", func() { v.showCheck(k) })
	box.Append(buttons)
	return box
}
