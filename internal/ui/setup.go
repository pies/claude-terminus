package ui

import (
	"fmt"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/claude"
)

// checkSetup looks for the programs the app runs. What it needs is asked for at every start;
// what it only uses, at the first start and when asked (always).
func (a *App) checkSetup(always bool) {
	go func() {
		tools := claude.Tools()
		idle(func() {
			var needed, missing []claude.Tool
			for _, t := range tools {
				switch {
				case t.Path != "":
				case t.Needed:
					needed = append(needed, t)
				default:
					missing = append(missing, t)
				}
			}
			first := !a.checked
			a.checked = true
			a.Save()
			if len(needed) == 0 && (len(missing) == 0 || !first && !always) {
				if always {
					a.showSetup(tools, nil, nil)
				}
				return
			}
			a.showSetup(tools, needed, missing)
		})
	}()
}

func (a *App) showSetup(tools, needed, missing []claude.Tool) {
	w := a.active()
	if w == nil {
		return
	}
	list := gtk.NewBox(gtk.OrientationVertical, 12)
	list.SetSizeRequest(440, -1)
	line := func(markup string) {
		l := gtk.NewLabel("")
		l.SetMarkup(markup)
		l.SetXAlign(0)
		l.SetWrap(true)
		l.SetSelectable(true)
		l.SetFocusable(false)
		list.Append(l)
	}
	item := func(t claude.Tool) {
		how := "Install " + glib.MarkupEscapeText(t.Install) + " of your distribution."
		if strings.Contains(t.Install, " ") && !strings.HasPrefix(t.Install, "the ") {
			how = "<tt>" + glib.MarkupEscapeText(t.Install) + "</tt>"
		}
		line(fmt.Sprintf("<b>%s</b>  %s\n%s", t.Name, glib.MarkupEscapeText(t.For), how))
	}
	title, body := "All Is There", ""
	switch {
	case len(needed) > 0:
		title = "Claude Code Is Missing"
		body = "The app runs Claude Code, but your login shell does not find the claude command. Install it, log in once with claude in a terminal, and check again."
		for _, t := range needed {
			item(t)
		}
		if len(missing) > 0 {
			line("The app also uses these, but works without them:")
		}
	case len(missing) > 0:
		title = "Some Programs Are Missing"
		body = "The app works without them, but some things need them."
	default:
		body = "The app has the programs it runs."
		for _, t := range tools {
			v := ""
			if t.Name == "claude" && t.Version != "" {
				v = "  " + glib.MarkupEscapeText(t.Version)
			}
			line(fmt.Sprintf("<b>%s</b>  <tt>%s</tt>%s", t.Name, glib.MarkupEscapeText(t.Path), v))
		}
	}
	for _, t := range missing {
		item(t)
	}
	d := adw.NewAlertDialog(title, body)
	d.SetPreferWideLayout(true)
	d.SetExtraChild(list)
	if len(needed)+len(missing) > 0 {
		d.AddResponse("again", "Check Again")
	}
	d.AddResponse("ok", "OK")
	d.SetDefaultResponse("ok")
	d.SetCloseResponse("ok")
	d.ConnectResponse(func(r string) {
		if r == "again" {
			a.checkSetup(true)
		}
	})
	d.Present(w)
}
