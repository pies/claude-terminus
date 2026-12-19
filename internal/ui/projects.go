package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/project"
	"claude-terminus/internal/todo"
)

// A project is a window with a name. Closing it keeps its tabs, to open it again later.

func (a *App) projectWindow(name string) *Window {
	for _, w := range a.windows {
		if w.project != nil && w.project.Name == name {
			return w
		}
	}
	return nil
}

func (a *App) nameTaken(name string, by *Window) bool {
	other := a.projectWindow(name)
	return other != nil && other != by ||
		slices.ContainsFunc(a.closed, func(st windowState) bool { return st.Project.Name == name })
}

// park keeps a project whose window closes.
func (a *App) park(st windowState) {
	st.Closed = time.Now().Unix()
	a.closed = append([]windowState{st}, a.closed...)
}

// openProject brings a project's window to the front, or opens it again.
func (a *App) openProject(name string) {
	w := a.projectWindow(name)
	if w == nil {
		i := slices.IndexFunc(a.closed, func(st windowState) bool { return st.Project.Name == name })
		if i < 0 {
			return
		}
		st := a.closed[i]
		a.closed = slices.Delete(a.closed, i, i+1)
		w = a.newWindow()
		w.restore(st)
		a.Save()
	}
	w.Present()
	if w.active != nil {
		w.active.focus()
	}
}

func (a *App) newProject() {
	w := a.newWindow()
	w.Present()
	w.projectSettings(func() {
		if w.layout == nil && !w.closing {
			w.launchTab()
		}
	})
}

// Account is the one for new sessions: the project's, or the one chosen last.
func (w *Window) Account() string {
	if w.project != nil {
		return w.project.Account
	}
	return w.app.account
}

// projectFolder is the folder for new sessions, "" without one.
func (w *Window) projectFolder() string {
	if w.project != nil && claude.IsDir(w.project.Folder) {
		return w.project.Folder
	}
	return ""
}

// setAccount changes the project's account. Its tabs on the old one follow once Claude is idle.
func (w *Window) setAccount(name string) {
	old := w.project.Account
	if old == name {
		return
	}
	w.project.Account = name
	for _, c := range w.conversations() {
		if c.Account == old {
			c.SetAccount(name)
		}
	}
	w.app.Save()
}

// --- the button in the header ----------------------------------------------------------

func projectIcon(icon string) gtk.Widgetter {
	switch icon {
	case "":
		return gtk.NewImageFromIconName("folder-symbolic")
	case project.Mascot:
		i := gtk.NewImageFromIconName(strings.TrimPrefix(icon, "icon:"))
		i.SetPixelSize(20)
		return i
	}
	return label(icon, "project-icon")
}

func (w *Window) newProjectButton() *gtk.MenuButton {
	b := gtk.NewMenuButton()
	b.AddCSSClass("flat")
	b.SetAlwaysShowArrow(true)
	b.SetTooltipText("Projects")
	b.SetCreatePopupFunc(func(*gtk.MenuButton) { b.SetPopover(w.projectMenu()) })
	return b
}

func (w *Window) showProject() {
	line, name, icon := hbox(6), "No project", ""
	if w.project != nil {
		name, icon = w.project.Name, w.project.Icon
	}
	line.Append(projectIcon(icon))
	line.Append(label(name))
	w.projectBtn.SetChild(line)
	if w.vaultBtn != nil {
		w.showVaultButton()
	}
	if w.todoBtn != nil {
		w.todoBtn.SetVisible(w.todoList() != nil)
		w.feedBtn.SetVisible(w.todoList() != nil)
	}
}

func (w *Window) projectMenu() *gtk.Popover {
	box, pop := vbox(0, "split-menu"), gtk.NewPopover()
	pop.SetHAlign(gtk.AlignStart) // under the button, not out of the window to its left
	run := func() {}
	pop.ConnectClosed(func() {
		// Later, when this window has the focus again: the shell gives it to a new one only then.
		// This window gets its focus back in any case, also when the choice went to another
		// one: when it is used again, the focus is where it was, not on this button.
		after(100, func() bool { run(); w.refocus(); return false })
	})
	item := func(child gtk.Widgetter, f func()) {
		b := gtk.NewButton()
		b.AddCSSClass("flat")
		b.SetChild(child)
		b.ConnectClicked(func() { run = f; pop.Popdown() })
		box.Append(b)
	}
	entry := func(p *project.Project) {
		line := hbox(8)
		tick := gtk.NewImageFromIconName("object-select-symbolic")
		if p != w.project {
			tick.SetOpacity(0)
		}
		line.Append(tick)
		line.Append(projectIcon(p.Icon))
		line.Append(label(p.Name))
		item(line, func() { w.app.openProject(p.Name) })
	}
	var open []*project.Project
	for _, o := range w.app.windows {
		if o.project != nil {
			open = append(open, o.project)
		}
	}
	slices.SortFunc(open, func(a, b *project.Project) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	for _, p := range open {
		entry(p)
	}
	if len(w.app.closed) > 0 {
		box.Append(label("Closed", "dim-label", "caption-heading", "menu-heading"))
		for _, st := range w.app.closed {
			entry(st.Project)
		}
	}
	if box.FirstChild() != nil {
		box.Append(separator())
	}
	settings := "Make This a Project…"
	if w.project != nil {
		settings = "Project Settings…"
	}
	item(label("New Project…"), w.app.newProject)
	item(label(settings), func() { w.projectSettings(nil) })
	item(label("Manage Projects…"), w.manageProjects)
	pop.SetChild(box)
	return pop
}

// --- dialogs ---------------------------------------------------------------------------

func iconButton(icon, tip string, f func()) *gtk.Button {
	b := gtk.NewButtonFromIconName(icon)
	b.AddCSSClass("flat")
	b.SetVAlign(gtk.AlignCenter)
	b.SetTooltipText(tip)
	b.ConnectClicked(f)
	return b
}

// chooseIcon is a row to choose an icon with: an emoji, the mascot or none.
func chooseIcon(now string, set func(icon string)) *adw.ActionRow {
	b := gtk.NewMenuButton()
	b.AddCSSClass("flat")
	b.SetVAlign(gtk.AlignCenter)
	b.SetTooltipText("Choose an icon")
	var none, mascot *gtk.Button
	show := func(icon string) {
		b.SetChild(projectIcon(icon))
		none.SetVisible(icon != "")
		mascot.SetVisible(icon != project.Mascot)
	}
	pick := func(icon string) { show(icon); set(icon) }
	none = iconButton("edit-clear-symbolic", "No icon", func() { pick("") })
	mascot = iconButton("", "The Ninozaur", func() { pick(project.Mascot) })
	mascot.SetChild(projectIcon(project.Mascot))
	emoji := gtk.NewEmojiChooser()
	emoji.ConnectEmojiPicked(pick)
	b.SetPopover(&emoji.Popover)
	row := adw.NewActionRow()
	row.SetTitle("Icon")
	row.AddSuffix(none)
	row.AddSuffix(mascot)
	row.AddSuffix(b)
	row.SetActivatableWidget(b)
	show(now)
	return row
}

// projectSettings names the window, and sets what its new sessions start with.
func (w *Window) projectSettings(then func()) {
	d := adw.NewPreferencesDialog()
	d.SetTitle("Project Settings")
	d.SetSearchEnabled(false)
	d.SetContentHeight(560)

	// Without a name there is no project, but what is set here is kept for when it gets one.
	p := w.project
	if p == nil {
		p = &project.Project{Account: w.app.account}
		if c := w.current(); c != nil {
			p.Account = c.Account
		}
	}
	changed := func() { w.showProject(); w.showTitle(); w.app.Save() }

	name := adw.NewEntryRow()
	name.SetTitle("Name")
	name.SetText(p.Name)
	iconRow := chooseIcon(p.Icon, func(icon string) { p.Icon = icon; changed() })
	names := adw.NewPreferencesGroup()
	names.SetDescription("A window with a name is a project. When you close it, its tabs are kept, and you can open it again from the button at the top left.")
	names.Add(name)
	names.Add(iconRow)

	folder := adw.NewActionRow()
	folder.SetTitle("Folder")
	folder.SetUseMarkup(false)
	var noFolder *gtk.Button
	setFolder := func(path string) {
		p.Folder = path
		if path == "" {
			folder.SetSubtitle("New sessions start in the current tab's folder")
		} else {
			folder.SetSubtitle(claude.ShortPath(path))
		}
		noFolder.SetVisible(path != "")
		changed()
	}
	noFolder = iconButton("edit-clear-symbolic", "No folder", func() { setFolder("") })
	choose := iconButton("folder-open-symbolic", "Choose a folder", func() {
		from := p.Folder
		if c := w.current(); from == "" && c != nil {
			from = c.S.Cwd
		}
		w.pickFolder("The Project's Folder", from, setFolder)
	})
	folder.AddSuffix(noFolder)
	folder.AddSuffix(choose)
	folder.SetActivatableWidget(choose)
	sessions := adw.NewPreferencesGroup()
	sessions.SetTitle("New Sessions")
	sessions.SetDescription("A project lists the earlier sessions in its folder, and those that were opened in it. A search finds the others too.")
	sessions.Add(folder)

	accounts := w.app.accountDropDown(p.Account, func(name string) {
		if w.project == p {
			w.setAccount(name)
		} else {
			p.Account = name
		}
	})
	accounts.SetVAlign(gtk.AlignCenter)
	account := adw.NewActionRow()
	account.SetTitle("Claude account")
	account.SetSubtitle("Open tabs change to it once Claude is idle")
	account.AddSuffix(accounts)
	account.SetActivatableWidget(accounts)
	sessions.Add(account)

	// AWS Vault, where the app has a command for it or this project has one.
	on := adw.NewSwitchRow()
	on.SetTitle("AWS Vault")
	on.SetSubtitle("Claude's sessions here can ask for access to AWS")
	on.SetActive(w.app.vault.On)
	if p.Vault != nil {
		on.SetActive(*p.Vault)
	}
	on.NotifyProperty("active", func() {
		yes := on.Active()
		p.Vault = &yes
		w.app.vaultChanged()
	})
	command := w.app.vaultCommandRow(p.VaultCommand, "Command (empty: the one in Preferences)", func(text string) { p.VaultCommand = text })
	aws := adw.NewPreferencesGroup()
	aws.SetTitle("AWS")
	aws.Add(on)
	aws.Add(command)

	list := adw.NewPreferencesGroup()
	list.SetTitle("To Do")
	list.SetDescription("With a file of its own, the project has a list of its own. Claude makes it from that file, which is only read, and the project's sessions.")
	list.Add(w.todoFileRow("To-do file", "The one in Preferences", func() (source, target string) {
		if p.Todo != "" {
			source, target = todo.Files(p.Todo)
		}
		return
	}, func(path string) {
		p.Todo = path
		w.app.todoChanged()
	}))

	setFolder(p.Folder)
	name.ConnectChanged(func() {
		text := strings.TrimSpace(name.Text())
		if w.app.nameTaken(text, w) {
			name.AddCSSClass("error")
			name.SetTooltipText("Another project has this name")
			return
		}
		name.RemoveCSSClass("error")
		name.SetTooltipText("")
		p.Name = text
		w.project = p
		if text == "" {
			w.project = nil
		}
		changed()
	})
	page := adw.NewPreferencesPage()
	page.Add(names)
	page.Add(sessions)
	page.Add(list)
	links := adw.NewPreferencesGroup()
	links.SetTitle("Links")
	links.Add(browserRow("The one in Preferences", p.Browser, func(id string) { p.Browser = id; changed() }))
	page.Add(links)
	page.Add(aws)
	widen(page)
	d.Add(page)
	d.ConnectClosed(func() {
		if then != nil {
			then()
		} else {
			w.refocus()
		}
	})
	d.Present(w)
	name.GrabFocus()
}

// manageProjects lists the projects, to open, make and forget them.
func (w *Window) manageProjects() {
	d := adw.NewDialog()
	d.SetTitle("Projects")
	d.SetContentWidth(560)
	d.SetContentHeight(560)
	page := adw.NewPreferencesPage()
	var group *adw.PreferencesGroup
	var fill func()
	add := func(st windowState, state string) *adw.ActionRow {
		r := adw.NewActionRow()
		r.SetUseMarkup(false)
		r.SetTitle(st.Project.Name)
		tabs, folders := st.Layout.tabs(), st.Layout.folders()
		text := fmt.Sprintf("%s · %d tab", state, tabs)
		if tabs != 1 {
			text += "s"
		}
		if len(folders) > 3 {
			folders = append(folders[:3], "…")
		}
		if len(folders) > 0 {
			text += " · " + strings.Join(folders, ", ")
		}
		r.SetSubtitle(text)
		r.SetSubtitleLines(2)
		r.AddPrefix(projectIcon(st.Project.Icon))
		r.SetActivatable(true)
		r.ConnectActivated(func() { d.Close(); w.app.openProject(st.Project.Name) })
		group.Add(r)
		return r
	}
	fill = func() {
		if group != nil {
			page.Remove(group)
		}
		group = adw.NewPreferencesGroup()
		group.SetDescription("A project is a window with a name. When you close it, its tabs and splits are kept here until you open it again.")
		page.Add(group)
		none := true
		for _, o := range w.app.windows {
			if o.project != nil {
				add(o.state(), "Open").AddSuffix(gtk.NewImageFromIconName("go-next-symbolic"))
				none = false
			}
		}
		for _, st := range w.app.closed {
			r := add(st, "Closed "+claude.Ago(time.Unix(st.Closed, 0)))
			r.AddSuffix(iconButton("user-trash-symbolic", "Forget this project", func() { w.forget(st.Project.Name, d, fill) }))
			r.AddSuffix(gtk.NewImageFromIconName("go-next-symbolic"))
			none = false
		}
		if none {
			r := adw.NewActionRow()
			r.SetTitle("No projects yet")
			group.Add(r)
		}
	}
	fill()
	header := adw.NewHeaderBar()
	header.PackStart(iconButton("ct-add-symbolic", "New project", func() { d.Close(); w.app.newProject() }))
	content := adw.NewToolbarView()
	content.AddTopBar(header)
	content.SetContent(page)
	d.SetChild(content)
	d.ConnectClosed(w.refocus)
	d.Present(w)
}

func (w *Window) forget(name string, over gtk.Widgetter, done func()) {
	d := adw.NewAlertDialog(fmt.Sprintf("Forget “%s”?", name),
		"Its tabs and layout are removed from this list. The sessions stay, and you can open them again.")
	d.AddResponse("cancel", "Cancel")
	d.AddResponse("forget", "Forget")
	d.SetResponseAppearance("forget", adw.ResponseDestructive)
	d.SetDefaultResponse("cancel")
	d.SetCloseResponse("cancel")
	d.ConnectResponse(func(r string) {
		if r == "forget" {
			w.app.closed = slices.DeleteFunc(w.app.closed, func(st windowState) bool { return st.Project.Name == name })
			w.app.Save()
			done()
		}
	})
	d.Present(over)
}
