package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	glibv2 "github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/server"
	"claude-terminus/internal/todo"
	"claude-terminus/internal/vault"
)

const endsSoon = 30 * time.Minute

// --- which sessions use it -------------------------------------------------------------

// vaultSettings are the app's; a project may have others.
type vaultSettings = server.VaultSettings

// oldVaultSettings are Claude Terminal's.
func oldVaultSettings() *vaultSettings {
	var old struct {
		Command string `json:"aws_vault_command"`
		On      bool   `json:"launch_in_vault"`
	}
	claude.ReadJSON(filepath.Join(claude.ConfigHome(), "claude-terminal", "config.json"), &old)
	return &vaultSettings{Command: old.Command, On: old.On && old.Command != ""}
}

// setUpVaults runs once, at the start.
func (a *App) setUpVaults(s *vaultSettings) {
	if s == nil {
		s = oldVaultSettings()
	}
	a.vault = s
	after(30_000, func() bool { a.showVaults(); return true })
}

// usedVault is the one that new sessions of this window use, or nil.
func (w *Window) usedVault() vaulter { return w.vault(keepRunning) }

func (w *Window) vault(inServer bool) vaulter {
	if w.app.vault == nil {
		return nil
	}
	if inServer {
		if v, ok := w.lentVault(); ok {
			return v
		}
	}
	on, command := w.app.vault.On, w.app.vault.Command
	if p := w.project; p != nil {
		if p.Vault != nil {
			on = *p.Vault
		}
		if p.VaultCommand != "" {
			command = p.VaultCommand
		}
	}
	if !on {
		return nil
	}
	return w.app.vaultFor(command, inServer)
}

// vaultChanged: sessions that use another one now start again once Claude is idle.
func (a *App) vaultChanged() {
	for c := range a.conversations() {
		if c.pane != nil && c.proc != nil && c.computer == nil && c.vault != c.pane.win.vault(c.far != nil) {
			c.relogin()
		}
	}
	a.showVaults()
	a.Save()
}

// env is for what runs in the conversation.
func (c *Conversation) env() []string {
	env := claude.AccountEnv(c.Account)
	return append(env, c.vaultEnv()...)
}

// vaultEnv is for a session whose vault is the app's own.
func (c *Conversation) vaultEnv() []string {
	if v, ok := c.vault.(*vault.Vault); ok {
		return theApp.vaults.Env(v)
	}
	return nil
}

// vaultCommand is for a session whose vault is the server's.
func (c *Conversation) vaultCommand() string {
	if v, ok := c.vault.(*farVault); ok {
		return v.command
	}
	return ""
}

// terminusMCP is the Terminus MCP of the session: the To Do list of its project, and its task.
func (c *Conversation) terminusMCP() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	project := ""
	if c.pane != nil && c.pane.win.project != nil {
		project = c.pane.win.project.Name
	}
	if c.todoList == "" { // a task's session, after a restart: its list says so
		if t := c.taskList(); t != nil {
			c.todoList = t.Target
		}
	}
	return todo.MCPConfig(exe, c.todoList, project, c.S.ID)
}

// --- the user --------------------------------------------------------------------------

// present tells whether the user is at the app: aws-vault asks for the YubiKey only then, as
// it soon gives up.
func (a *App) present() {
	after(200, func() bool { // after the next window has become active
		a.sayPresent(slices.ContainsFunc(a.windows, func(w *Window) bool { return w.IsActive() }))
		return false
	})
}

// showVaults updates the windows and the notifications.
func (a *App) showVaults() {
	if a.frozen || a.vault == nil {
		return
	}
	here := slices.ContainsFunc(a.windows, func(w *Window) bool { return w.IsActive() })
	asks := false
	seen := map[vaulter]bool{}
	for _, w := range a.windows {
		w.vaultBar.show()
		w.showVaultButton()
		lent, isLent := w.lentVault()
		for _, c := range w.conversations() {
			if isLent && c.far != nil && c.computer == nil { // the server sees to the session
				c.vault = lent
			}
			v := c.vault
			if v == nil || c.proc == nil || seen[v] {
				continue
			}
			seen[v] = true
			st := v.Status()
			asks = asks || needsUser(st)
			a.warnVault(w, v, st)
		}
	}
	for _, v := range a.askedFromAway() {
		asks = asks || needsUser(v.Status())
	}
	if asks && !here && !a.vaultAsked {
		n := gio.NewNotification("AWS Vault needs you")
		n.SetBody("Claude needs access to AWS. It asks for your YubiKey or passphrase when you come to the window.")
		n.SetPriority(gio.NotificationPriorityHigh)
		a.SendNotification("aws-vault", n)
	} else if a.vaultAsked && (!asks || here) {
		a.WithdrawNotification("aws-vault")
	}
	a.vaultAsked = asks && !here
	a.publish()
}

func needsUser(st vault.Status) bool {
	return st.State == vault.Asking || st.State == vault.Locked && st.Wanted
}

// warnVault says once that a session ends soon.
func (a *App) warnVault(w *Window, v vaulter, st vault.Status) {
	left := time.Until(st.Until)
	if soon := st.Ready && left > 0 && left < endsSoon; soon == a.vaultWarned[v] {
		return
	} else if a.vaultWarned[v] = soon; !soon {
		a.WithdrawNotification("aws-vault-ends")
		return
	}
	n := gio.NewNotification(fmt.Sprintf("AWS access ends in %d min", int(left.Minutes())))
	n.SetBody("Renew it now, or Claude asks for it when it needs it. Sessions go on.")
	n.AddButtonWithTarget("Renew", "app.renew-vault", glibv2.NewVariantString(w.id))
	a.SendNotification("aws-vault-ends", n)
}

// --- the strip under the header --------------------------------------------------------

// vaultBar asks for what aws-vault needs, without getting in the way: everything else in the
// window goes on working.
type vaultBar struct {
	*gtk.Revealer
	win     *Window
	v       vaulter // the one it shows
	text    *gtk.Label
	spinner *adw.Spinner
	icon    *gtk.Image
	entry   *gtk.PasswordEntry
	plain   *gtk.Entry
	button  *gtk.Button
	asked   string
	focus   bool // the user is at it: the field gets the focus when there is one
}

func newVaultBar(w *Window) *vaultBar {
	b := &vaultBar{Revealer: gtk.NewRevealer(), win: w, text: wrapped(""), spinner: adw.NewSpinner(),
		icon: gtk.NewImageFromIconName("dialog-password-symbolic"), entry: gtk.NewPasswordEntry(), plain: gtk.NewEntry(), button: gtk.NewButton()}
	b.text.SetHExpand(true)
	b.text.SetVAlign(gtk.AlignCenter)
	b.entry.SetObjectProperty("width-chars", 24)
	b.entry.ConnectActivate(b.act)
	b.plain.ConnectActivate(b.act)
	b.button.ConnectClicked(b.act)
	for _, x := range []gtk.Widgetter{b.entry, b.plain, b.button} {
		gtk.BaseWidget(x).SetVAlign(gtk.AlignCenter)
	}
	line := hbox(10, "vault-bar")
	for _, x := range []gtk.Widgetter{b.icon, b.spinner, b.text, b.entry, b.plain, b.button} {
		line.Append(x)
	}
	line.Append(iconButton("window-close-symbolic", "Not now: it asks again when AWS is needed", func() {
		if b.v != nil {
			b.v.Dismiss()
		}
		w.refocus()
	}))
	// What is typed after a click anywhere here must not go to Claude.
	click := gtk.NewGestureClick()
	click.ConnectPressed(func(int, float64, float64) { b.grab() })
	control(line, click)
	b.SetChild(line)
	return b
}

func (b *vaultBar) grab() {
	if b.entry.Visible() {
		b.entry.GrabFocus()
	} else if b.plain.Visible() {
		b.plain.GrabFocus()
	}
}

func (b *vaultBar) act() {
	if b.v == nil {
		return
	}
	if st := b.v.Status(); st.State == vault.Asking {
		text := b.plain.Text()
		if st.Hidden {
			text = b.entry.Text()
		}
		if text != "" {
			b.focus = true // if it was wrong
			b.v.Answer(text)
			b.win.refocus()
		}
		return
	}
	b.unlock(b.v.Unlock)
}

// unlock starts aws-vault because the user wants it.
func (b *vaultBar) unlock(f func()) {
	b.focus = true
	f()
}

func (b *vaultBar) show() {
	b.v = nil
	var st vault.Status
	look := func(v vaulter) {
		if v == nil || b.v != nil {
			return
		}
		s := v.Status()
		if s.State == vault.Touch || needsUser(s) || s.State == vault.Busy && s.Wanted && b.RevealChild() {
			b.v, st = v, s
		}
	}
	look(b.win.usedVault())
	for _, c := range b.win.conversations() {
		look(c.vault)
	}
	for _, v := range b.win.app.askedFromAway() {
		look(v)
	}
	if b.v == nil {
		if b.RevealChild() {
			b.focus = false
		}
		b.SetRevealChild(false)
		if b.asked != "" {
			b.asked = ""
			b.entry.SetText("")
			b.plain.SetText("")
		}
		return
	}
	text, button, on := "", "", ""
	if place := vaultPlace(b.v); place != "" {
		on = " on " + place
	}
	switch st.State {
	case vault.Touch:
		text = "Touch your YubiKey" + on + " to give Claude access to AWS."
	case vault.Busy:
		text = "Getting access to AWS" + on + "…"
	case vault.Asking:
		text, button = strings.TrimRight(st.Prompt, ": "), "Continue"
		if strings.Contains(strings.ToLower(text), "passphrase") {
			text, button = "Your AWS Vault passphrase"+on+". It is kept in memory only, until Claude Terminus or its server ends.", "Unlock"
			if st.Message != "" {
				text = st.Message + ". Try again."
			}
		}
	default:
		text, button = "Claude needs access to AWS"+on+".", "Unlock"
		if from := vaultFrom(b.v); from != "" {
			text = "Claude needs access to AWS for a session on " + from + "."
		}
		if st.Message != "" {
			text, button = "No access to AWS"+on+". "+strings.TrimRight(st.Message, ".")+".", "Try Again"
		}
	}
	b.text.SetText(text)
	busy := st.State == vault.Busy
	b.spinner.SetVisible(busy)
	b.icon.SetVisible(!busy)
	asking := st.State == vault.Asking
	if asking && b.asked != st.Prompt {
		b.entry.SetText("")
		b.plain.SetText("")
	}
	b.asked = st.Prompt
	inside := b.entry.StateFlags()&gtk.StateFlagFocusWithin != 0 || b.plain.StateFlags()&gtk.StateFlagFocusWithin != 0
	if inside && !asking {
		b.win.refocus()
	}
	b.entry.SetVisible(asking && st.Hidden)
	b.plain.SetVisible(asking && !st.Hidden)
	b.button.SetVisible(button != "")
	b.button.SetLabel(button)
	b.button.SetCSSClasses([]string{"suggested-action"})
	b.SetRevealChild(true)
	if asking && b.focus {
		b.focus = false
		idle(b.grab)
	} else if needsUser(st) {
		b.focus = false
	}
}

// --- the button in the header ----------------------------------------------------------

func (w *Window) newVaultButton() *gtk.MenuButton {
	b := gtk.NewMenuButton()
	b.SetVisible(false)
	b.SetCreatePopupFunc(func(*gtk.MenuButton) { b.SetPopover(w.vaultPopover()) })
	return b
}

func (w *Window) showVaultButton() {
	v := w.usedVault()
	w.vaultBtn.SetVisible(v != nil)
	if v == nil {
		return
	}
	st, css := v.Status(), []string{"flat"}
	icon, text, tip := "ct-unlocked-symbolic", "", "No access to AWS yet: it is asked for when Claude needs it"
	if left := time.Until(st.Until); st.Ready {
		icon, tip = "ct-locked-symbolic", "AWS access: "+vault.Left(left)
		if left < endsSoon {
			text = fmt.Sprintf("%d min", max(0, int(left.Minutes())))
			css = append(css, "warning")
		}
	}
	line := hbox(6)
	line.Append(gtk.NewImageFromIconName(icon))
	if text != "" {
		line.Append(label(text))
	}
	w.vaultBtn.SetChild(line)
	w.vaultBtn.SetCSSClasses(css)
	w.vaultBtn.SetTooltipText(tip)
}

func (w *Window) vaultPopover() *gtk.Popover {
	pop, box := gtk.NewPopover(), vbox(8)
	pop.ConnectClosed(w.refocus)
	for _, m := range []func(int){box.SetMarginTop, box.SetMarginBottom, box.SetMarginStart, box.SetMarginEnd} {
		m(8)
	}
	pop.SetChild(box)
	v := w.usedVault()
	if v == nil {
		return pop
	}
	st := v.Status()
	box.Append(label("AWS Vault", "heading"))
	text, button, f := "No access to AWS yet. Claude's sessions can ask for it at any time.", "Unlock Now", func() { w.vaultBar.unlock(v.Unlock) }
	if st.Ready {
		text, button, f = "Sessions have access to AWS: "+vault.Left(time.Until(st.Until))+".", "Renew Now", func() { w.vaultBar.unlock(v.Renew) }
	} else if st.Message != "" {
		text = st.Message
	}
	l := wrapped(text)
	l.SetMaxWidthChars(40)
	box.Append(l)
	buttons := hbox(8)
	b := gtk.NewButtonWithLabel(button)
	b.AddCSSClass("suggested-action")
	b.ConnectClicked(func() { pop.Popdown(); f() })
	buttons.Append(b)
	log := gtk.NewButtonWithLabel("Show the Log")
	log.ConnectClicked(func() {
		pop.Popdown()
		openPath(filepath.Join(claude.StateHome(), "claude-terminus", "aws-vault.log"), 0, w)
	})
	buttons.Append(log)
	box.Append(buttons)
	return pop
}
