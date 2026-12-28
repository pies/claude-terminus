package ui

import (
	"errors"
	"fmt"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	glibv2 "github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/skip2/go-qrcode"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/server"
)

// Other devices on the local network can use this computer's sessions (internal/server/network.go):
// the part of the Preferences that turns that on, pairs them and removes them.

type devicesGroup struct {
	*adw.PreferencesGroup
	w       *Window
	over    gtk.Widgetter // dialogs go over it
	on      *adw.SwitchRow
	pair    *adw.ActionRow
	rows    map[string]*adw.ActionRow // by device
	setting bool                      // the switch is changed by us
	gone    bool
	count   int // of paired devices, for the pairing dialog; -1: not known
	paired  func()
}

const devicesText = "Phones and computers that you pair, on your local network. They can do what you can: use Claude, and run commands, here."

func newDevicesGroup(w *Window) *devicesGroup {
	g := &devicesGroup{PreferencesGroup: adw.NewPreferencesGroup(), w: w, on: adw.NewSwitchRow(), pair: adw.NewActionRow(),
		rows: map[string]*adw.ActionRow{}, count: -1}
	g.SetTitle("Other Devices")
	g.SetDescription(devicesText)
	g.on.SetTitle("Let other devices connect")
	g.on.NotifyProperty("active", func() {
		if g.setting {
			return
		}
		text := "off"
		if g.on.Active() {
			text = "on"
		}
		g.call(server.Call{Do: "network", Text: text})
	})
	g.Add(g.on)
	g.pair.SetTitle("Pair a Device…")
	g.pair.SetActivatable(true)
	g.pair.AddSuffix(gtk.NewImageFromIconName("go-next-symbolic"))
	g.pair.ConnectActivated(g.showLink)
	g.pair.SetVisible(false)
	g.Add(g.pair)
	g.keepChanged()
	return g
}

// follow reads the state each second, until the Preferences close.
func (g *devicesGroup) follow() {
	tick := func() bool {
		if !g.gone && (keepRunning || g.on.Active()) {
			g.call(server.Call{Do: "network"})
		}
		return !g.gone
	}
	tick()
	after(1000, tick)
}

// keepChanged: without a server there is nothing to connect to.
func (g *devicesGroup) keepChanged() {
	g.on.SetSensitive(keepRunning || g.on.Active())
	if !keepRunning && !g.on.Active() {
		g.on.SetSubtitle("Needs “Keep sessions running”")
	} else {
		g.on.SetSubtitle("")
	}
}

// call asks the server, and shows what it says.
func (g *devicesGroup) call(call server.Call) {
	go func() {
		n, err := theApp.link.network(call)
		if err == nil && call.Text != "" {
			matchBoot()
		}
		idle(func() {
			if !g.gone {
				g.show(n, err)
			}
		})
	}()
}

func (g *devicesGroup) show(n *server.Network, err error) {
	if err != nil { // the switch says what is known to be so
		g.setting = true
		g.on.SetActive(server.SavedNetwork().On)
		g.setting = false
		g.on.SetSubtitle(escape(err.Error()))
		return
	}
	g.setting = true
	g.on.SetActive(n.On)
	g.setting = false
	g.keepChanged()
	if n.On && n.Error != "" {
		g.on.SetSubtitle(escape(n.Error))
	} else if n.On {
		g.on.SetSubtitle(fmt.Sprintf("On port %d. A firewall has to let it in", n.Port))
	}
	g.pair.SetVisible(n.On && n.Error == "")
	have := map[string]bool{}
	for _, d := range n.Devices {
		have[d.ID] = true
		r := g.rows[d.ID]
		if r == nil {
			r = adw.NewActionRow()
			r.SetTitle(escape(d.Name))
			r.AddSuffix(iconButton("user-trash-symbolic", "Remove this device", func() { g.remove(d) }))
			g.rows[d.ID] = r
			g.Add(r)
		}
		if text := deviceText(d); r.Subtitle() != text {
			r.SetSubtitle(text)
		}
	}
	for id, r := range g.rows {
		if !have[id] {
			g.Remove(r)
			takeApart(r)
			delete(g.rows, id)
		}
	}
	more := g.count >= 0 && len(n.Devices) > g.count
	g.count = len(n.Devices)
	if more && g.paired != nil {
		g.paired()
	}
}

func deviceText(d server.Device) string {
	if d.Here {
		return "Connected"
	}
	return "Last connected " + claude.Ago(d.Seen)
}

func (g *devicesGroup) remove(d server.Device) {
	a := adw.NewAlertDialog("Remove “"+d.Name+"”?", "It can't connect any more, until you pair it again.")
	a.AddResponse("cancel", "Cancel")
	a.AddResponse("remove", "Remove")
	a.SetResponseAppearance("remove", adw.ResponseDestructive)
	a.SetCloseResponse("cancel")
	a.ConnectResponse(func(r string) {
		if r == "remove" {
			g.call(server.Call{Do: "unpair", Text: d.ID})
		}
	})
	a.Present(g.over)
}

// showLink shows a new pairing link, as a QR code, until a device used it.
func (g *devicesGroup) showLink() {
	go func() {
		link, err := theApp.link.pairingLink()
		var png []byte
		if err == nil {
			png, err = qrcode.Encode(link, qrcode.Medium, 640)
		}
		idle(func() {
			if g.gone {
				return
			}
			if err != nil {
				g.on.SetSubtitle(escape(err.Error()))
				return
			}
			g.showCode(link, png)
		})
	}()
}

func (g *devicesGroup) showCode(link string, png []byte) {
	t, err := gdk.NewTextureFromBytes(glibv2.NewBytesWithGo(png))
	if err != nil {
		g.on.SetSubtitle(escape(err.Error()))
		return
	}
	pic := gtk.NewPictureForPaintable(t)
	pic.SetSizeRequest(320, 320)
	pic.SetCanShrink(true)
	pic.SetHAlign(gtk.AlignCenter)
	pic.AddCSSClass("pairing-code")
	box := vbox(12)
	box.Append(pic)
	copyIt := gtk.NewButtonWithLabel("Copy the Link Instead")
	copyIt.SetHAlign(gtk.AlignCenter)
	copyIt.AddCSSClass("flat")
	copyIt.ConnectClicked(func() {
		copyIt.Clipboard().SetText(link)
		copyIt.SetLabel("Copied")
	})
	box.Append(copyIt)
	d := adw.NewAlertDialog("Pair a Device", "Scan this with Claude Terminus on the other device. It works once, for 10 minutes. Don't share it: who has it can use this computer.")
	d.SetExtraChild(box)
	d.AddResponse("close", "Close")
	open := true
	d.ConnectResponse(func(string) { open, g.paired = false, nil })
	g.paired = func() {
		d.SetHeading("Paired")
		d.SetBody("The device can use the sessions here now.")
		box.SetVisible(false)
		g.paired = nil
	}
	after(10*60*1000, func() bool {
		if open && g.paired != nil {
			d.SetBody("This code is too old. Close this and make a new one.")
			box.SetVisible(false)
		}
		return false
	})
	d.Present(g.over)
}

// escape is for the texts of Adwaita's rows, which are markup.
func escape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// errOldServer: the sessions still run in a server that doesn't know of other devices.
var errOldServer = errors.New("Starts once no session is working: they still run in the version before the update")

// --- the calls -------------------------------------------------------------------------

func (l *link) ask(call server.Call) (*server.Reply, error) {
	k, err := l.to()
	if err != nil {
		return nil, err
	}
	r, err := k.Call(call)
	if err != nil && server.Older(k.Build, appBuild) && strings.Contains(err.Error(), "session is not open") {
		return nil, errOldServer
	}
	return r, err
}

func (l *link) network(call server.Call) (*server.Network, error) {
	r, err := l.ask(call)
	if errors.Is(err, errOldServer) { // it is kept for the next one
		if call.Text != "" && call.Do == "network" {
			if err := server.TurnLater(call.Text == "on"); err != nil {
				return nil, err
			}
		}
		n := server.SavedNetwork()
		if n.On {
			n.Error = errOldServer.Error()
		}
		return n, nil
	}
	if err != nil {
		return nil, err
	}
	if r.Network == nil {
		return nil, errors.New("The server did not say")
	}
	return r.Network, nil
}

func (l *link) pairingLink() (string, error) {
	r, err := l.ask(server.Call{Do: "pair"})
	if err != nil {
		return "", err
	}
	return r.Link, nil
}
