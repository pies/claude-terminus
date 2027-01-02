package ui

import (
	"cmp"
	"slices"
	"strings"
	"terminus/internal/server"
	"terminus/internal/todo"
	"terminus/internal/vault"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
)

type shortcut struct {
	title, action string
	accels        []string
}

// shortcuts are the app's usual keys. Those of prompt.… are no actions of GTK: the prompt handles
// them itself (keys.go).
var shortcuts = []struct {
	title string
	keys  []shortcut
}{
	{"Sessions", []shortcut{
		{"New session here (in the project's folder)", "win.new-here", []string{"<Ctrl>t"}},
		{"New child session, in one group with this one", "win.new-child", nil},
		{"Open the tab closed last again", "win.reopen-tab", []string{"<Ctrl><Shift>t"}},
		{"Open a session, or go to an open tab in any window", "win.launch", []string{"<Ctrl>o"}},
		{"Reload the session: settings, MCP servers, skills (while it works: once it is done)", "win.reload-session", []string{"<Ctrl><Shift>r", "F5"}},
		{"All sessions", "win.all-sessions", []string{"<Ctrl><Shift>s"}},
		{"Projects", "win.projects", []string{"<Ctrl><Shift>p"}},
		{"To do", "win.todo", []string{"<Ctrl><Shift>k"}},
		{"New window", "app.new-window", []string{"<Ctrl><Shift>n"}},
	}},
	{"Conversation", []shortcut{
		{"New line in the prompt", "prompt.new-line", []string{"<Shift>Return", "<Alt>Return", "<Ctrl>j"}},
		{"Stop the session. Twice, with nothing typed: go back to an earlier prompt", "prompt.stop", []string{"Escape"}},
		{"Run the session's command in the background", "prompt.background", []string{"<Ctrl>b"}},
		{"Permission mode", "prompt.mode", []string{"<Shift>Tab"}},
		{"Switch model", "prompt.model", []string{"<Alt>p"}},
		{"Thinking on or off", "prompt.thinking", []string{"<Alt>t"}},
		{"Put the prompt aside, or take it back", "prompt.stash", []string{"<Ctrl>s"}},
		{"Search earlier prompts", "prompt.search", []string{"<Ctrl>r"}},
		{"Paste all of a long text, not a [Pasted text] in its place", "prompt.paste-all", []string{"<Ctrl><Shift>v"}},
		{"Search in a conversation, a file or the to-do list", "win.search", []string{"<Ctrl>f", "<Ctrl><Shift>f"}},
	}},
	{"Editing the Prompt", []shortcut{
		{"Earlier prompt, or up a line", "prompt.earlier", []string{"<Ctrl>p"}},
		{"Later prompt, or down a line", "prompt.later", []string{"<Ctrl>n"}},
		{"Start of the line", "prompt.line-start", []string{"<Ctrl>a"}},
		{"End of the line", "prompt.line-end", []string{"<Ctrl>e"}},
		{"Back a word", "prompt.word-back", []string{"<Alt>b"}},
		{"Forward a word", "prompt.word-forward", []string{"<Alt>f"}},
		{"Delete the character before", "prompt.delete-back", []string{"<Ctrl>h"}},
		{"Delete the character after", "prompt.delete", []string{"<Ctrl>d"}},
		{"Cut the word before", "prompt.cut-word-back", []string{"<Alt>BackSpace"}},
		{"Cut the word after", "prompt.cut-word", []string{"<Alt>d"}},
		{"Cut to the start of the line", "prompt.cut-to-start", []string{"<Ctrl>u"}},
		{"Cut to the end of the line", "prompt.cut-to-end", []string{"<Ctrl>k"}},
		{"Put back what was cut", "prompt.put-back", []string{"<Ctrl>y"}},
		{"Then: what was cut before that", "prompt.put-back-earlier", []string{"<Alt>y"}},
		{"Clear the prompt", "prompt.clear", []string{"<Ctrl>l"}},
	}},
	{"Tabs", []shortcut{
		{"Close", "win.close-tab", []string{"<Ctrl>w", "<Ctrl><Shift>w"}},
		{"Next", "win.next-tab", []string{"<Ctrl>Page_Down"}},
		{"Previous", "win.prev-tab", []string{"<Ctrl>Page_Up"}},
		{"Go to tab 1", "win.tab-1", []string{"<Alt>1"}},
		{"Go to tab 2", "win.tab-2", []string{"<Alt>2"}},
		{"Go to tab 3", "win.tab-3", []string{"<Alt>3"}},
		{"Go to tab 4", "win.tab-4", []string{"<Alt>4"}},
		{"Go to tab 5", "win.tab-5", []string{"<Alt>5"}},
		{"Go to tab 6", "win.tab-6", []string{"<Alt>6"}},
		{"Go to tab 7", "win.tab-7", []string{"<Alt>7"}},
		{"Go to tab 8", "win.tab-8", []string{"<Alt>8"}},
		{"Go to tab 9", "win.tab-9", []string{"<Alt>9"}},
		{"Move left", "win.tab-left", []string{"<Ctrl><Shift>Page_Up"}},
		{"Move right", "win.tab-right", []string{"<Ctrl><Shift>Page_Down"}},
		{"Fold or unfold the group", "win.fold-group", nil},
		{"Move to the other pane", "win.tab-to-other", []string{"<Ctrl><Shift>m"}},
		{"Send to the pane on the left or above", "win.send-tab-prev", []string{"<Ctrl><Alt>Page_Up"}},
		{"Send to the pane on the right or below", "win.send-tab-next", []string{"<Ctrl><Alt>Page_Down"}},
	}},
	{"Panes", []shortcut{
		{"Split left", "win.split-left", []string{"<Ctrl><Shift>l"}},
		{"Split right", "win.split-right", []string{"<Ctrl>backslash"}},
		{"Split down", "win.split-down", []string{"<Ctrl><Shift>d"}},
		{"Remove (its tabs go to the next one)", "win.remove-pane", []string{"<Ctrl><Shift>g"}},
		{"Go left", "win.focus-left", []string{"<Alt>Left"}},
		{"Go right", "win.focus-right", []string{"<Alt>Right"}},
		{"Go up", "win.focus-up", []string{"<Alt>Up"}},
		{"Go down", "win.focus-down", []string{"<Alt>Down"}},
		{"Swap left", "win.swap-left", []string{"<Alt><Shift>Left"}},
		{"Swap right", "win.swap-right", []string{"<Alt><Shift>Right"}},
		{"Swap up", "win.swap-up", []string{"<Alt><Shift>Up"}},
		{"Swap down", "win.swap-down", []string{"<Alt><Shift>Down"}},
	}},
	{"App", []shortcut{
		{"Larger text", "app.zoom-in", []string{"<Ctrl>plus", "<Ctrl>equal", "<Ctrl>KP_Add"}},
		{"Smaller text", "app.zoom-out", []string{"<Ctrl>minus", "<Ctrl>KP_Subtract"}},
		{"Normal text", "app.zoom-reset", []string{"<Ctrl>0", "<Ctrl>KP_0"}},
		{"Preferences", "app.preferences", []string{"<Ctrl>comma"}},
		{"Keyboard shortcuts", "app.shortcuts", []string{"<Ctrl>question"}},
		{"Quit (the tabs come back next time)", "app.quit", []string{"<Ctrl><Shift>q"}},
	}},
}

func (a *App) showShortcuts() {
	w := a.active()
	if w == nil {
		return
	}
	d := adw.NewShortcutsDialog()
	all := actionKeys(a.keys)
	for _, group := range shortcuts {
		s := adw.NewShortcutsSection(group.title)
		for _, k := range group.keys {
			if keys := all[k.action]; len(keys) > 0 {
				s.Add(adw.NewShortcutsItem(k.title, keys[0]))
			}
		}
		d.Add(s)
	}
	d.ConnectClosed(w.refocus)
	d.Present(w)
}

func (a *App) showPreferences() { a.preferences() }

func (a *App) preferences() (*adw.PreferencesDialog, *keysPage) {
	w := a.active()
	if w == nil {
		return nil, nil
	}
	s := a.style
	changed := func() { s.Apply(); a.Save() }

	dialog := gtk.NewFontDialog()
	dialog.SetTitle("Font")
	mono := gtk.NewCustomFilter(func(item *glib.Object) bool {
		switch f := item.Cast().(type) {
		case *pango.FontFamily:
			return f.IsMonospace()
		case *pango.FontFace:
			return pango.BaseFontFamily(f.Family()).IsMonospace()
		}
		return true
	})
	dialog.SetFilter(&mono.Filter)
	font := gtk.NewFontDialogButton(dialog)
	font.SetLevel(gtk.FontLevelFamily)
	font.SetUseFont(true)
	font.SetVAlign(gtk.AlignCenter)
	fontRow := adw.NewActionRow()
	fontRow.SetTitle("Font")
	var system *gtk.Button
	show := func() {
		desc := pango.NewFontDescription()
		desc.SetFamily(s.family())
		font.SetFontDesc(desc)
		system.SetVisible(s.Family != "")
		fontRow.SetSubtitle("GNOME's monospace font")
		if s.Family != "" {
			fontRow.SetSubtitle("")
		}
	}
	system = iconButton("edit-clear-symbolic", "Use GNOME's monospace font", func() {
		s.Family = ""
		show()
		changed()
	})
	show()
	onProperty(font, "font-desc", func() {
		if d := font.FontDesc(); d != nil && d.Family() != "" && d.Family() != s.family() {
			s.Family = d.Family()
			show()
			changed()
		}
	})
	fontRow.AddSuffix(system)
	fontRow.AddSuffix(font)
	fontRow.SetActivatableWidget(font)

	size := adw.NewSpinRowWithRange(6, 40, 0.5)
	size.SetTitle("Size")
	size.SetDigits(1)
	size.SetValue(s.Size)
	onProperty(size, "value", func() {
		s.Size = size.Value()
		changed()
	})
	text := adw.NewPreferencesGroup()
	text.SetTitle("Text")
	text.SetDescription(a.keyLabel("app.zoom-in") + " and " + a.keyLabel("app.zoom-out") + " zoom on top of this.")
	text.Add(fontRow)
	text.Add(size)

	page := adw.NewPreferencesPage()
	page.Add(text)
	on := adw.NewSwitchRow()
	on.SetTitle("AWS Vault")
	on.SetSubtitle("For all sessions, unless their project's settings say otherwise")
	on.SetActive(a.vault.On)
	onProperty(on, "active", func() { a.vault.On = on.Active(); a.vaultChanged() })
	aws := adw.NewPreferencesGroup()
	aws.SetTitle("AWS")
	aws.SetDescription("Sessions get access to AWS through aws-vault. It asks for your YubiKey or passphrase when a session needs it and you are there.")
	addVaultRows(aws, on, a.vaultCommandRow(a.vault.Command, "Command, such as aws-vault exec --prompt ykman work", func(text string) { a.vault.Command = text }))
	list := adw.NewPreferencesGroup()
	list.SetTitle("To Do")
	list.SetDescription("A list that Terminus keeps up to date from your sessions. With a file of your own notes, it reads those too, and never changes them. A project can have another list.")
	list.Add(w.todoFileRow("Your own notes", "None", func() (string, string) { c := todo.LoadConfig(); return c.Source, c.Target }, func(path string) {
		if err := todo.SetFile(path); err != nil {
			w.say("The File Was Not Changed", err.Error())
		}
		a.todoChanged()
	}))
	sessions := adw.NewPreferencesGroup()
	sessions.SetTitle("Sessions")
	sessions.SetDescription(cmp.Or(a.keyLabel("prompt.mode"), "A click on it") + " changes the mode in a tab, and tabs that are opened again keep theirs.")
	sessions.Add(modeRow())
	icons := adw.NewSwitchRow()
	icons.SetTitle("Icons for tabs")
	icons.SetSubtitle("Terminus picks an emoji from the title of each tab that has no icon")
	icons.SetActive(autoTabIcons)
	onProperty(icons, "active", func() {
		autoTabIcons = icons.Active()
		a.Save()
		a.checkIcons()
	})
	sessions.Add(icons)
	devices := newDevicesGroup(w)
	page.Add(sessions)
	computers := newComputersGroup(a)
	sharing := newSharingGroup(a)
	serving := adw.NewPreferencesPage()
	kept := adw.NewPreferencesGroup()
	kept.SetTitle("Server")
	kept.SetDescription("Sessions, To Do and Inbox run in a server on this computer.")
	if row := a.installRow(); row != nil {
		kept.Add(row)
	}
	var d *adw.PreferencesDialog
	mainServer, showMain := a.mainRow(func() gtk.Widgetter {
		if devices.gone {
			return nil
		}
		return d
	})
	kept.Add(mainServer)
	serving.Add(kept)
	serving.Add(devices.PreferencesGroup)
	serving.Add(computers.PreferencesGroup)
	serving.Add(sharing.PreferencesGroup)
	keys := newKeysPage(a)
	inbox := newInboxPage(w)
	a.onKeys = keys.show
	page.Add(list)
	links := adw.NewPreferencesGroup()
	links.SetTitle("Links")
	links.SetDescription("A project can use another browser.")
	links.Add(browserRow("Default browser", a.browser, func(id string) { a.browser = id; a.Save() }))
	page.Add(links)
	page.Add(aws)
	d = adw.NewPreferencesDialog()
	d.SetTitle("Preferences")
	d.SetSearchEnabled(false)
	for _, p := range []struct {
		page        *adw.PreferencesPage
		title, icon string
	}{{page, "App", "preferences-system-symbolic"}, {serving, "Server", "network-server-symbolic"}, {inbox.PreferencesPage, "Inbox", "ct-inbox-symbolic"}, {keys.PreferencesPage, "Shortcuts", "input-keyboard-symbolic"}} {
		p.page.SetTitle(p.title)
		p.page.SetName(p.title)
		p.page.SetIconName(p.icon)
		widen(p.page)
		d.Add(p.page)
	}
	d.SetContentHeight(840)
	devices.over, computers.over, sharing.over, keys.over = d, d, d, d
	built := false
	keys.ConnectMap(func() {
		if !built {
			built = true
			keys.build()
		}
	})
	d.ConnectClosed(func() {
		devices.gone, computers.gone, sharing.gone, keys.gone = true, true, true, true
		inbox.close()
		a.onKeys = nil
		w.refocus()
		after(1000, func() bool { letGo(d); return false }) // it is still seen to close
	})
	d.Present(w)
	devices.follow()
	computers.follow()
	sharing.follow()
	inbox.follow()
	after(2000, func() bool {
		if !devices.gone {
			showMain()
		}
		return !devices.gone
	})
	return d, keys
}

// newModes are the permission modes a new tab can start in.
var newModes = []string{"", "default", "acceptEdits", "plan", "auto", "dontAsk"}

// modeRow chooses the permission mode of new tabs.
func modeRow() *adw.ComboRow {
	names := make([]string, len(newModes))
	for i, m := range newModes {
		names[i] = cmp.Or(modeNames[m], "As in Claude Code")
	}
	row := adw.NewComboRow()
	row.SetTitle("Default permission mode")
	row.SetModel(gtk.NewStringList(names))
	row.SetSelected(uint(max(0, slices.Index(newModes, newMode))))
	onProperty(row, "selected", func() {
		if i := int(row.Selected()); i < len(newModes) {
			newMode = newModes[i]
			theApp.Save()
		}
	})
	return row
}

// addVaultRows adds the settings of AWS Vault, or says where they are: the main server's are for all.
func addVaultRows(g *adw.PreferencesGroup, rows ...gtk.Widgetter) {
	if keeper, _ := server.LentVault(""); keeper != "" {
		g.SetDescription("Sessions here use the AWS Vault of " + keeper + ", the main server, with its settings. One login there is for all computers.")
		return
	}
	for _, r := range rows {
		g.Add(r)
	}
}

func (a *App) vaultCommandRow(now, title string, set func(string)) *adw.EntryRow {
	row := adw.NewEntryRow()
	row.SetTitle(title)
	row.SetText(now)
	row.SetShowApplyButton(true)
	row.ConnectChanged(func() {
		row.RemoveCSSClass("error")
		if _, ok := vault.Parse(row.Text()); !ok && strings.TrimSpace(row.Text()) != "" {
			row.AddCSSClass("error")
		}
	})
	row.ConnectApply(func() { set(strings.TrimSpace(row.Text())); a.vaultChanged() })
	return row
}

// widen gives a settings page more of its dialog: half of libadwaita's room at the sides.
func widen(page *adw.PreferencesPage) {
	page.AddCSSClass("wide-page")
	if c := find(page, "AdwClamp"); c != nil {
		gtk.BaseWidget(c).SetObjectProperty("maximum-size", 10000)
		gtk.BaseWidget(c).SetObjectProperty("tightening-threshold", 10000)
	}
}

// find is the first widget of a type in w.
func find(w gtk.Widgetter, name string) gtk.Widgetter {
	for c := gtk.BaseWidget(w).FirstChild(); c != nil; c = gtk.BaseWidget(c).NextSibling() {
		if gtk.BaseWidget(c).TypeFromInstance().Name() == name {
			return c
		}
		if f := find(c, name); f != nil {
			return f
		}
	}
	return nil
}
