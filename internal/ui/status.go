package ui

import (
	"encoding/json"
	"fmt"
	"time"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
)

// The tabs' states on D-Bus, for the GNOME top bar extension (as Claude Terminal has them).
const (
	statusPath  = "/local/pies/ClaudeTerminus/Status"
	statusIface = "local.pies.ClaudeTerminus.Status"
	statusXML   = `<node><interface name="` + statusIface + `">
<method name="GetSessions"><arg type="s" name="json" direction="out"/></method>
<method name="Focus"><arg type="s" name="session_id" direction="in"/><arg type="s" name="window_title" direction="out"/></method>
<method name="Allow"><arg type="s" name="session_id" direction="in"/><arg type="b" name="done" direction="out"/></method>
<method name="ShowOverview"><arg type="s" name="window_title" direction="out"/></method>
<signal name="Changed"><arg type="s" name="json"/></signal>
</interface></node>`
)

type sessionStatus struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	State      string `json:"state"`
	Text       string `json:"text"`
	Cwd        string `json:"cwd"`
	Window     string `json:"window"`
	Waiting    string `json:"waiting"`
	Detail     string `json:"detail"`
	CanAllow   bool   `json:"can_allow"`
	Background string `json:"background"`
	Vault      bool   `json:"vault"`
}

// windowStatus says which GNOME window is which: GTK gives each this D-Bus path, so that the
// extension can put them where they were.
type windowStatus struct {
	Path string `json:"path"`
	Key  string `json:"key"`
}

func (a *App) exportStatus() {
	bus := a.DBusConnection()
	if bus == nil {
		return
	}
	info, err := gio.NewDBusNodeInfoForXML(statusXML)
	if err == nil {
		_, err = bus.RegisterObject(statusPath, info.LookupInterface(statusIface),
			func(_ *gio.DBusConnection, _, _, _, method string, args *glib.Variant, call *gio.DBusMethodInvocation) {
				id := ""
				if args != nil && args.NChildren() > 0 {
					id = args.ChildValue(0).String()
				}
				call.ReturnValue(glib.NewVariantTuple([]*glib.Variant{a.statusCall(method, id)}))
			}, func() {}, func() {}) // (there are no properties, but the bindings want functions)
	}
	if err != nil {
		fmt.Println("claude-terminus: cannot show the status on D-Bus:", err)
	}
}

func (a *App) statusCall(method, id string) *glib.Variant {
	// GNOME raises the window with the title that is returned: an app can't take the focus
	// by itself.
	title := func(w *Window) *glib.Variant {
		if w == nil {
			return glib.NewVariantString("")
		}
		w.showTitle()
		return glib.NewVariantString(w.Title())
	}
	switch method {
	case "Focus":
		if c := a.session(id); c != nil {
			a.focus(c)
			return title(c.pane.win)
		}
		return title(nil)
	case "Allow":
		return glib.NewVariantBoolean(a.allow(id))
	case "ShowOverview":
		w := a.active()
		if w != nil {
			w.Present()
			w.overview()
		}
		return title(w)
	}
	return glib.NewVariantString(a.status())
}

func (a *App) status() string {
	st := struct {
		Sessions  []sessionStatus `json:"sessions"`
		Windows   []windowStatus  `json:"windows"`
		VaultLeft *int            `json:"vault_left"` // seconds (full minutes), of the AWS session that ends first
	}{Sessions: []sessionStatus{}, Windows: []windowStatus{}}
	for _, w := range a.windows {
		if w.closing {
			continue
		}
		name := ""
		if w.project != nil {
			name = w.project.Label()
		}
		if id := w.ID(); id != 0 {
			st.Windows = append(st.Windows, windowStatus{fmt.Sprintf("%s/window/%d", a.DBusObjectPath(), id), w.key()})
		}
		for _, c := range w.conversations() {
			i, text := c.tabState()
			s := sessionStatus{ID: c.S.ID, Title: c.Label(), State: tabStates[i].name, Text: text, Cwd: c.S.Cwd,
				Window: name, Background: c.S.BackgroundText()}
			if len(c.S.Pending) > 0 {
				p := c.S.Pending[0]
				s.Waiting, s.CanAllow = c.S.WaitingText(), p.CanAllow()
				if !p.IsQuestion() {
					s.Detail = p.Detail()
				}
			}
			if s.Vault = c.vault != nil; s.Vault {
				if v := c.vault.Status(); v.Ready {
					if left := int(time.Until(v.Until).Minutes()) * 60; st.VaultLeft == nil || left < *st.VaultLeft {
						st.VaultLeft = &left
					}
				}
			}
			st.Sessions = append(st.Sessions, s)
		}
	}
	text, _ := json.Marshal(st)
	return string(text)
}

// publish tells of a change, soon.
func (a *App) publish() {
	if a.publishing || a.frozen {
		return
	}
	a.publishing = true
	coreglib.TimeoutAdd(100, func() bool {
		a.publishing = false
		if bus, text := a.DBusConnection(), a.status(); bus != nil && text != a.published {
			a.published = text
			bus.EmitSignal("", statusPath, statusIface, "Changed", glib.NewVariantTuple([]*glib.Variant{glib.NewVariantString(text)}))
		}
		return false
	})
}

// key is the window's name for where it is on the screen, the same after a restart.
func (w *Window) key() string {
	if w.project != nil {
		return "project:" + w.project.Name
	}
	return "window:" + w.id
}

func (a *App) session(id string) *Conversation {
	for c := range a.conversations() {
		if c.S.ID == id && c.pane != nil {
			return c
		}
	}
	return nil
}

// allow gives the permission that a session waits for, without going there.
func (a *App) allow(id string) bool {
	a.WithdrawNotification(id)
	c := a.session(id)
	if c == nil || len(c.S.Pending) == 0 || !c.S.Pending[0].CanAllow() {
		return false
	}
	c.S.Allow(c.S.Pending[0], false)
	return true
}
