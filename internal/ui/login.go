package ui

import (
	"context"
	"slices"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/claude"
)

// login logs an account in, in the browser.
func (a *App) login(account string, over gtk.Widgetter, then func(ok bool)) {
	name := account
	if name == "" {
		name = "main"
	}
	d := adw.NewDialog()
	d.SetTitle("Log In to Claude")
	d.SetContentWidth(420)
	text := wrapped("Open the login page in the browser or profile you want, and log in with the one for the “" + name + "” account. This window closes by itself when it is done.")
	link := ""
	page := hbox(8)
	page.SetHAlign(gtk.AlignCenter)
	page.SetSensitive(false)
	open := gtk.NewButtonWithLabel("Open the Page")
	open.ConnectClicked(func() { gtk.NewURILauncher(link).Launch(context.Background(), nil, nil) })
	copyLink := gtk.NewButtonWithLabel("Copy the Link")
	copyLink.ConnectClicked(func() { copyLink.Clipboard().SetText(link) })
	page.Append(open)
	page.Append(copyLink)
	code := gtk.NewEntry()
	code.SetPlaceholderText("Code, if the page shows one")
	status := wrapped("", "error")
	status.SetVisible(false)
	send := gtk.NewButtonWithLabel("Send Code")
	send.SetCSSClasses([]string{"suggested-action", "pill"})
	send.SetHAlign(gtk.AlignCenter)
	send.SetSensitive(false)
	box := vbox(12)
	box.SetMarginStart(24)
	box.SetMarginEnd(24)
	box.SetMarginBottom(24)
	for _, w := range []gtk.Widgetter{text, page, code, status, send} {
		box.Append(w)
	}
	view := adw.NewToolbarView()
	view.AddTopBar(adw.NewHeaderBar())
	view.SetContent(box)
	d.SetChild(view)
	d.SetFocus(code)

	var run *claude.Login
	ok, closed := false, false
	var start func()
	start = func() {
		var this *claude.Login
		this, err := claude.StartLogin(account,
			func(url string) {
				glib.IdleAdd(func() {
					link = url
					page.SetSensitive(true)
				})
			},
			func(err error) {
				glib.IdleAdd(func() {
					if run != this || closed {
						return
					}
					run = nil
					if err == nil {
						ok = true
						d.Close()
						return
					}
					show(status, err.Error())
					page.SetSensitive(false)
					code.SetText("")
					send.SetLabel("Try Again")
					send.SetSensitive(true)
					code.SetVisible(false)
				})
			})
		if err != nil {
			show(status, err.Error())
			return
		}
		run = this
	}
	code.ConnectChanged(func() { send.SetSensitive(strings.TrimSpace(code.Text()) != "") })
	code.ConnectActivate(func() { send.Activate() })
	send.ConnectClicked(func() {
		if run != nil {
			run.Code(code.Text())
			code.SetText("")
			return
		}
		show(status, "")
		send.SetLabel("Send Code")
		send.SetSensitive(false)
		code.SetVisible(true)
		code.GrabFocus()
		start()
	})
	d.ConnectClosed(func() {
		closed = true
		if run != nil {
			run.Cancel()
		}
		if ok {
			a.loggedIn(account)
		}
		then(ok)
	})
	start()
	d.Present(over)
}

// loggedIn starts the account's tabs again with the new login.
func (a *App) loggedIn(account string) {
	for c := range a.conversations() {
		if c.Account == account {
			c.relogin()
		}
	}
	delete(a.usage, account)
	for _, w := range a.windows {
		w.showUsage()
	}
}

// addAccount asks for a name, makes the account and logs in.
func (a *App) addAccount(over gtk.Widgetter, then func(name string)) {
	entry := gtk.NewEntry()
	entry.SetPlaceholderText("For example Private")
	entry.SetActivatesDefault(true)
	d := adw.NewAlertDialog("Add a Claude Account", "It has a login and usage limits of its own. Everything else is shared with the main account: settings, CLAUDE.md, skills, memory, sessions.")
	d.SetExtraChild(entry)
	d.AddResponse("cancel", "Cancel")
	d.AddResponse("add", "Log In…")
	d.SetResponseAppearance("add", adw.ResponseSuggested)
	d.SetResponseEnabled("add", false)
	d.SetDefaultResponse("add")
	d.SetCloseResponse("cancel")
	name := func() string { return strings.TrimSpace(entry.Text()) }
	entry.ConnectChanged(func() {
		d.SetResponseEnabled("add", claude.ValidAccount(name()) && !slices.Contains(claude.Accounts(), name()))
	})
	d.ConnectResponse(func(r string) {
		if r != "add" {
			then("")
			return
		}
		if err := claude.CreateAccount(name()); err != nil {
			e := adw.NewAlertDialog("Can't make the account", err.Error())
			e.AddResponse("ok", "OK")
			e.Present(over)
			then("")
			return
		}
		a.login(name(), over, func(bool) { then(name()) }) // without a login, its tabs ask for it
	})
	d.Present(over)
	entry.GrabFocus()
}

// accountDropDown chooses a Claude account, or adds one.
func (a *App) accountDropDown(account string, chosen func(name string)) *gtk.DropDown {
	var names []string
	list := gtk.NewStringList(nil)
	drop := gtk.NewDropDown(list, nil)
	filling := false
	fill := func() {
		filling = true
		names = append([]string{""}, claude.Accounts()...)
		var labels []string
		for _, n := range names {
			labels = append(labels, claude.AccountLabel(n))
		}
		list.Splice(0, list.NItems(), append(labels, "Add an Account…"))
		drop.SetSelected(uint(max(0, slices.Index(names, account))))
		filling = false
	}
	fill()
	drop.SetTooltipText("The Claude account to use")
	drop.NotifyProperty("selected", func() {
		i := int(drop.Selected())
		switch {
		case filling:
		case i < len(names):
			account = names[i]
			chosen(account)
		case i == len(names):
			glib.IdleAdd(func() {
				fill()
				a.addAccount(drop, func(name string) {
					if name != "" {
						account = name
						chosen(name)
					}
					fill()
				})
			})
		}
	})
	return drop
}
