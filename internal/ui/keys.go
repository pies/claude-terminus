package ui

import (
	"slices"
	"strings"
	"unicode"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/server"
)

// The keys of the app's actions, which the user can change in the Preferences. a.keys has only
// those they changed, by action. The server keeps them (internal/server/keys.go): the clients of all
// the paired computers have the same.

// combo is one key with its modifiers, to compare: "<Ctrl>t" and "<Control>t" are the same.
type combo struct {
	key  uint
	mods gdk.ModifierType
}

func comboOf(accel string) combo {
	key, mods, _ := gtk.AcceleratorParse(accel)
	return combo{key, mods}
}

func (k combo) label() string {
	return strings.Replace(gtk.AcceleratorGetLabel(k.key, k.mods), "Shift+Ctrl", "Ctrl+Shift", 1)
}

// pressed is the combo of a key event. The character of a key such as ? has Shift in it.
func pressed(key uint, mods gdk.ModifierType) combo {
	mods &= gtk.AcceleratorGetDefaultModMask()
	if key == gdk.KEY_ISO_Left_Tab {
		key = gdk.KEY_Tab
	}
	if key == gdk.KEY_KP_Enter {
		key = gdk.KEY_Return
	}
	key = gdk.KeyvalToLower(key)
	if r := rune(gdk.KeyvalToUnicode(key)); r > ' ' && r != 127 && !unicode.IsLetter(r) {
		mods &^= gdk.ShiftMask
	}
	return combo{key, mods}
}

// usable: a key that types something needs Ctrl, Alt or the like.
func (k combo) usable() bool {
	if !gtk.AcceleratorValid(k.key, k.mods) {
		return false
	}
	return k.mods&^gdk.ShiftMask != 0 || k.mods != 0 && (k.key == gdk.KEY_Return || k.key == gdk.KEY_Tab) || k.key >= gdk.KEY_F1 && k.key <= gdk.KEY_F35
}

// fixedUse says what a key does that can't be given to anything else; "" if it can.
func fixedUse(k combo) string {
	for a, use := range map[string]string{"<Ctrl>c": "Copy, or stop", "<Ctrl>v": "Paste", "<Ctrl>x": "Cut", "<Ctrl>z": "Undo", "<Ctrl><Shift>z": "Redo"} {
		if comboOf(a) == k || mac && comboOf(strings.Replace(a, "<Ctrl>", "<Meta>", 1)) == k {
			return use
		}
	}
	return ""
}

// --- the prompt's keys --------------------------------------------------------------------

func isPrompt(action string) bool { return strings.HasPrefix(action, "prompt.") }

// The code of the prompt knows only its usual keys. Another key that the user chose is turned into
// the usual one before it gets there, and a usual one that is not used any more does nothing.
var (
	promptUse  map[combo]string // what the keys do now
	promptFree map[combo]string // the usual ones that don't do that now
	promptAs   map[string]combo // the first usual one of each
)

func setPromptKeys(own map[string][]string) {
	promptUse, promptFree, promptAs = map[combo]string{}, map[combo]string{}, map[string]combo{}
	all := actionKeys(own)
	for _, group := range shortcuts {
		for _, s := range group.keys {
			if !isPrompt(s.action) {
				continue
			}
			promptAs[s.action] = comboOf(s.accels[0])
			for _, a := range s.accels {
				promptFree[comboOf(a)] = s.action
			}
			for _, a := range all[s.action] {
				promptUse[comboOf(a)] = s.action
			}
		}
	}
	for k := range promptUse {
		delete(promptFree, k)
	}
}

// promptKey turns a key into the usual one for what it does, and says what that is: "other" for a
// key that is none of these, and "" for one that is to do nothing.
func promptKey(key uint, mods gdk.ModifierType) (uint, gdk.ModifierType, string) {
	if promptUse == nil {
		setPromptKeys(nil)
	}
	k := pressed(key, mods)
	if does := promptUse[k]; does != "" {
		as := promptAs[does]
		return as.key, as.mods, does
	}
	if was := promptFree[k]; was != "" && was != "prompt.background" { // (Ctrl+B then only goes back a character)
		return key, mods, ""
	}
	return key, mods, "other"
}

// isKey is whether a key is for something of the prompt now.
func isKey(action string, key uint, mods gdk.ModifierType) bool {
	_, _, does := promptKey(key, mods)
	return does == action
}

// actionKeys are the keys of each action: the user's, and the usual ones of the others, unless the
// user gave those to another action.
func actionKeys(own map[string][]string) map[string][]string {
	taken := map[combo]bool{}
	for _, group := range shortcuts {
		for _, s := range group.keys {
			for _, a := range own[s.action] {
				taken[comboOf(a)] = true
			}
		}
	}
	out := map[string][]string{}
	for _, group := range shortcuts {
		for _, s := range group.keys {
			keys, mine := own[s.action]
			if !mine {
				keys = slices.DeleteFunc(slices.Clone(keysOf(s)), func(a string) bool { return taken[comboOf(a)] })
			}
			out[s.action] = keys
		}
	}
	return out
}

// useKeys makes the keys work, or with off, none of the app's: for when the user presses new ones.
func (a *App) useKeys(off bool) {
	setPromptKeys(a.keys)
	for action, keys := range actionKeys(a.keys) {
		if isPrompt(action) {
			continue
		}
		if off {
			keys = nil
		}
		a.SetAccelsForAction(action, keys)
	}
	if !off {
		for _, w := range a.windows {
			if w.todoBtn != nil {
				text, _, _ := strings.Cut(w.todoBtn.TooltipText(), " (")
				w.todoBtn.SetTooltipText(a.withKey(text, "win.todo"))
			}
		}
	}
}

// onThisSystem are keys as they are here: a Mac has ⌘ where others have Ctrl. It works both ways.
func onThisSystem(own map[string][]string) map[string][]string {
	if !mac {
		return own
	}
	swap := strings.NewReplacer("<Control>", "<Meta>", "<Meta>", "<Control>")
	out := map[string][]string{}
	for action, keys := range own {
		out[action] = []string{}
		for _, k := range keys {
			if !isPrompt(action) { // those are as in a terminal there too
				k = swap.Replace(k)
			}
			out[action] = append(out[action], k)
		}
	}
	return out
}

// followKeys takes the keys that are kept, now and whenever they change: another client may have
// changed them.
func (a *App) followKeys() {
	kept := server.SavedKeys()
	a.keys = onThisSystem(kept.Own)
	a.useKeys(false)
	n := 0
	after(5000, func() bool {
		if now := server.SavedKeys(); !now.Changed.Equal(kept.Changed) && !a.asking {
			kept = now
			a.keys = onThisSystem(now.Own)
			a.useKeys(false)
			if a.onKeys != nil {
				a.onKeys()
			}
		}
		if n++; n%12 == 0 && keepRunning { // also one that was added in a terminal
			a.readComputers(false, nil) // the server compares them then
		}
		return true
	})
}

// keepKeys keeps the user's choice, and has the server tell the other computers.
func (a *App) keepKeys(own map[string][]string) {
	a.keys = own
	a.useKeys(false)
	kept, err := server.ChangeKeys(onThisSystem(own))
	if err != nil {
		warn("shortcuts", err)
		return
	}
	go func() {
		a.link.mu.Lock()
		k := a.link.client
		a.link.mu.Unlock()
		if k != nil {
			k.Call(server.Call{Do: "keys", Keys: &kept})
		}
	}()
}

// setKey gives an action one key, which another one may lose; nil: none.
func setKey(own map[string][]string, action string, k *combo) map[string][]string {
	if k == nil {
		own = without(own, action, nil)
		own[action] = []string{}
		return own
	}
	own = without(own, action, []combo{*k})
	own[action] = []string{gtk.AcceleratorName(k.key, k.mods)}
	return own
}

// without gives an action its usual keys again, and takes some keys from the others: one that has
// none left then gets its usual ones too.
func without(own map[string][]string, action string, lost []combo) map[string][]string {
	out := map[string][]string{}
	for other, keys := range own {
		left := slices.DeleteFunc(slices.Clone(keys), func(a string) bool { return slices.Contains(lost, comboOf(a)) })
		if other != action && (len(left) > 0 || len(keys) == 0) {
			out[other] = left
		}
	}
	return out
}

// userOf is the other action that has a key now, and its title.
func (a *App) userOf(k combo, not string) string {
	all := actionKeys(a.keys)
	for _, group := range shortcuts {
		for _, s := range group.keys {
			if s.action != not && slices.ContainsFunc(all[s.action], func(x string) bool { return comboOf(x) == k }) {
				return s.title
			}
		}
	}
	return ""
}

// keysPage is the part of the Preferences where the keys are changed.
type keysPage struct {
	*adw.PreferencesPage
	a     *App
	over  gtk.Widgetter // dialogs go over it
	reset *gtk.Button
	fill  []func(map[string][]string)
	gone  bool
}

func newKeysPage(a *App) *keysPage {
	p := &keysPage{PreferencesPage: adw.NewPreferencesPage(), a: a, reset: gtk.NewButtonWithLabel("Reset All")}
	p.reset.AddCSSClass("flat")
	p.reset.SetVAlign(gtk.AlignCenter)
	p.reset.ConnectClicked(func() { p.set(nil) })
	return p
}

// build makes the rows, once the page is looked at: a group at a time, as they take long.
func (p *keysPage) build() {
	i := 0
	after(1, func() bool {
		if p.gone || i == len(shortcuts) {
			return false
		}
		group := shortcuts[i]
		g := adw.NewPreferencesGroup()
		g.SetTitle(group.title)
		if i == 0 {
			g.SetDescription("Click one to change its keys.")
			g.SetHeaderSuffix(p.reset)
		}
		if group.title == "Conversation" || group.title == "Editing the Prompt" {
			g.SetDescription("As in Claude Code in a terminal, unless you change them.")
		}
		for _, s := range group.keys {
			g.Add(p.row(s))
		}
		p.Add(g)
		p.show()
		i++
		return true
	})
}

func (p *keysPage) row(s shortcut) *adw.ActionRow {
	r := adw.NewActionRow()
	r.SetTitle(escape(s.title))
	r.SetTitleLines(0)
	line := hbox(12)
	line.SetVAlign(gtk.AlignCenter)
	back := iconButton("edit-undo-symbolic", "Reset", func() { p.usual(s) })
	r.AddSuffix(back)
	r.AddSuffix(line)
	r.SetActivatable(true)
	r.ConnectActivated(func() { p.ask(s) })
	p.fill = append(p.fill, func(all map[string][]string) {
		_, mine := p.a.keys[s.action]
		back.SetVisible(mine)
		for c := line.FirstChild(); c != nil; c = line.FirstChild() {
			line.Remove(c)
		}
		for _, a := range all[s.action] {
			line.Append(adw.NewShortcutLabel(a))
		}
		if len(all[s.action]) == 0 {
			line.Append(label("None", "dim-label"))
		}
	})
	return r
}

func (p *keysPage) show() {
	all := actionKeys(p.a.keys)
	for _, f := range p.fill {
		f(all)
	}
	p.reset.SetVisible(len(p.a.keys) > 0)
}

func (p *keysPage) set(own map[string][]string) {
	p.a.keepKeys(own)
	p.show()
}

// ask waits for the new keys. Those of the app don't work until then.
func (p *keysPage) ask(s shortcut) {
	var usual []string
	for _, k := range keysOf(s) {
		usual = append(usual, comboOf(k).label())
	}
	how := "Press the new keys. Backspace leaves it without any, Esc changes nothing.\n\nDefault: " + strings.Join(usual, ", ")
	d := adw.NewAlertDialog(s.title, how)
	d.AddResponse("cancel", "Cancel")
	d.AddResponse("reset", "Reset")
	_, mine := p.a.keys[s.action]
	d.SetResponseEnabled("reset", mine)
	d.ConnectResponse(func(r string) {
		if r == "reset" {
			p.usual(s)
		}
	})
	d.SetCloseResponse("cancel")
	keys := gtk.NewEventControllerKey()
	keys.SetPropagationPhase(gtk.PhaseCapture)
	keys.ConnectKeyPressed(func(key, _ uint, mods gdk.ModifierType) bool {
		k := pressed(key, mods)
		switch {
		case k.mods == 0 && (k.key == gdk.KEY_Tab || k.key == gdk.KEY_Return || k.key == gdk.KEY_space):
			return false // for the buttons
		case k == combo{key: gdk.KEY_Escape}:
			d.Close()
		case k == combo{key: gdk.KEY_BackSpace}:
			d.Close()
			p.set(setKey(p.a.keys, s.action, nil))
		case !gtk.AcceleratorValid(k.key, k.mods): // only Ctrl or the like so far
		case !k.usable():
			d.SetBody(k.label() + " needs Ctrl or Alt with it.\n\n" + how)
		case fixedUse(k) != "":
			d.SetBody(k.label() + " is always for “" + fixedUse(k) + "”.\n\n" + how)
		default:
			d.Close()
			if other := p.a.userOf(k, s.action); other != "" {
				p.confirm(s, k, other, func() { p.set(setKey(p.a.keys, s.action, &k)) })
				return true
			}
			p.set(setKey(p.a.keys, s.action, &k))
		}
		return true
	})
	d.AddController(keys)
	d.ConnectClosed(func() {
		p.a.asking = false
		p.a.useKeys(false)
	})
	p.a.asking = true
	p.a.useKeys(true)
	d.Present(p.over)
}

// usual gives it its usual keys again, also if another one has them now.
func (p *keysPage) usual(s shortcut) {
	var keys []combo
	for _, a := range keysOf(s) {
		keys = append(keys, comboOf(a))
	}
	do := func() { p.set(without(p.a.keys, s.action, keys)) }
	for _, k := range keys {
		if other := p.a.userOf(k, s.action); other != "" {
			p.confirm(s, k, other, do)
			return
		}
	}
	do()
}

func (p *keysPage) confirm(s shortcut, k combo, other string, do func()) {
	d := adw.NewAlertDialog("Use "+k.label()+" for This?", "Now it is for “"+other+"”, which then loses it.\n\nNew: “"+s.title+"”.")
	d.AddResponse("cancel", "Cancel")
	d.AddResponse("use", "Use It")
	d.SetResponseAppearance("use", adw.ResponseSuggested)
	d.SetDefaultResponse("use")
	d.SetCloseResponse("cancel")
	d.ConnectResponse(func(r string) {
		if r == "use" {
			do()
		}
	})
	d.Present(p.over)
}
