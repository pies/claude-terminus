package ui

import (
	"fmt"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/server"
)

// Joining a main server (internal/server/join.go): this computer's server looks for others on the
// network, and the user chooses one or none. Then they type the code of each computer on the other
// one: here, both the side that joins and the one that is joined.

// askMain is for the start of the app: it asks once, if there is a server to connect to.
func (a *App) askMain() {
	r, err := a.link.ask(server.Call{Do: "find-main"})
	if err != nil || len(r.Found) == 0 { // an older server, or this one needs none
		return
	}
	idle(func() {
		if w := a.active(); w != nil {
			a.offerMain(w, r.Found, func() {})
		}
	})
}

const maxOffered = 4

// offerMain has the user choose between the servers that were found and none. then is called when
// something has changed.
func (a *App) offerMain(over gtk.Widgetter, found []server.Found, then func()) {
	title, which := "Connect to “"+found[0].Name+"”?", "“"+found[0].Name+"” is"
	if len(found) > 1 {
		title, which = "Connect to a Main Server?", "Other Claude Terminus servers are"
	}
	d := adw.NewAlertDialog(title, which+" on your network.\n\n"+
		"Connected, Claude's sessions here can be used, and commands run, from there and from every device paired with it. Whether this computer also gets its To Do list, AWS Vault and skills is chosen there.\n\n"+
		"On its own, this computer keeps its own list, and you can add others to it. You can change this in Preferences > Server.")
	d.SetPreferWideLayout(true)
	d.AddResponse("own", "Run as Its Own Main Server")
	for i, f := range found[:min(len(found), maxOffered)] {
		id := fmt.Sprint(i)
		text := "Connect to “" + f.Name + "”"
		if f.Computers > 0 {
			text += fmt.Sprintf(" (has %s)", computersCount(f.Computers))
		}
		d.AddResponse(id, text)
		if i == 0 {
			d.SetResponseAppearance(id, adw.ResponseSuggested)
		}
	}
	d.SetCloseResponse("later")
	d.ConnectResponse(func(r string) {
		if r == "own" {
			go func() {
				a.link.ask(server.Call{Do: "own-main", Now: true})
				idle(then)
			}()
			return
		}
		for i, f := range found {
			if r == fmt.Sprint(i) {
				a.joinMain(over, f, then)
			}
		}
	})
	d.Present(over)
}

func computersCount(n int) string {
	if n == 1 {
		return "1 computer"
	}
	return fmt.Sprintf("%d computers", n)
}

func sayOver(over gtk.Widgetter, title, text string) {
	d := adw.NewAlertDialog(title, text)
	d.AddResponse("ok", "OK")
	d.Present(over)
}

func codeLabel(code string) *gtk.Label {
	l := gtk.NewLabel(code)
	l.AddCSSClass("title-1")
	l.AddCSSClass("numeric")
	l.SetSelectable(true)
	l.SetCanFocus(false) // else it is all selected
	return l
}

func (a *App) joinMain(over gtk.Widgetter, f server.Found, then func()) {
	failed := func(err error) { sayOver(over, "Not Connected", err.Error()+".") }
	go func() {
		r, err := a.link.ask(server.Call{Do: "join", Text: f.ID})
		idle(func() {
			if err != nil {
				failed(err)
				return
			}
			d := adw.NewAlertDialog("Allow It on “"+f.Name+"”", "On “"+f.Name+"”, click the notification “"+server.HostName()+" wants to join” and type this code there. Without the app: terminus-server allow.")
			d.SetExtraChild(codeLabel(r.Text))
			d.AddResponse("cancel", "Cancel")
			d.SetCloseResponse("cancel")
			waiting := true
			d.ConnectResponse(func(string) {
				if waiting {
					waiting = false
					go a.link.ask(server.Call{Do: "join-stop"})
				}
			})
			d.Present(over)
			go func() {
				_, err := a.link.ask(server.Call{Do: "join-wait"})
				idle(func() {
					if !waiting {
						return
					}
					waiting = false
					d.ForceClose()
					if err != nil {
						failed(err)
						return
					}
					a.finishJoin(over, f, "", then)
				})
			}()
		})
	}()
}

// finishJoin asks for the code that the main server shows; problem is what was wrong with the last.
func (a *App) finishJoin(over gtk.Widgetter, f server.Found, problem string, then func()) {
	text := "“" + f.Name + "” shows a code now. Type it here. If it shows none, something else on the network has answered in its place: cancel."
	if problem != "" {
		text = problem + "."
	}
	askCode(over, "Type the Code of “"+f.Name+"”", text, nil, "cancel", "Cancel", "Connect", func(answer, code string) {
		if answer != "yes" {
			go a.link.ask(server.Call{Do: "join-stop"})
			return
		}
		go func() {
			_, err := a.link.ask(server.Call{Do: "join-done", Code: code})
			idle(func() {
				switch {
				case err == nil:
					sayOver(over, "Connected to “"+f.Name+"”", "This computer's sessions can be used from there now.")
					then()
				case server.WrongCode(err):
					a.finishJoin(over, f, err.Error(), then)
				default:
					sayOver(over, "Not Connected", err.Error()+".")
				}
			})
		}()
	})
}

// askCode asks for a code. f gets "yes" and the code, the ID of the other button, or "close".
func askCode(over gtk.Widgetter, title, text string, more gtk.Widgetter, noID, no, yes string, f func(answer, code string)) *adw.AlertDialog {
	entry := gtk.NewEntry()
	entry.SetPlaceholderText("000 000")
	entry.SetMaxLength(12)
	entry.SetAlignment(0.5)
	entry.SetActivatesDefault(true)
	entry.AddCSSClass("numeric")
	d := adw.NewAlertDialog(title, text)
	box := vbox(12)
	box.Append(entry)
	if more != nil {
		box.Append(more)
	}
	d.SetExtraChild(box)
	d.AddResponse(noID, no)
	d.AddResponse("yes", yes)
	d.SetResponseAppearance("yes", adw.ResponseSuggested)
	d.SetResponseEnabled("yes", false)
	d.SetDefaultResponse("yes")
	d.SetCloseResponse("close")
	entry.ConnectChanged(func() {
		digits := 0
		for _, r := range entry.Text() {
			if strings.ContainsRune("0123456789", r) {
				digits++
			}
		}
		d.SetResponseEnabled("yes", digits == 6)
	})
	d.ConnectResponse(func(r string) { f(r, entry.Text()) })
	d.Present(over)
	entry.GrabFocus()
	return d
}

// --- on the main server ---------------------------------------------------------------------

// joinAsk is a computer that wants to join this one.
type joinAsk struct {
	n server.Notice
	d *adw.AlertDialog // nil: it isn't open

	work bool // as the user chose with a wrong code
}

// takeJoins: all are the notices there are now. Each shows as a notification, and a click on it opens the dialog;
// a click on one that the server showed has started this app.
func (a *App) takeJoins(all []server.Notice) {
	now := map[string]bool{}
	for _, n := range all {
		if n.Kind != "join" || n.Computer != "" {
			continue
		}
		now[n.Request] = true
		if a.joins[n.Request] != nil {
			continue
		}
		if a.joins == nil {
			a.joins = map[string]*joinAsk{}
		}
		a.joins[n.Request] = &joinAsk{n: n}
		if n.Shown {
			a.askJoin(n.Request, "")
		}
	}
	for id, j := range a.joins {
		if !now[id] {
			delete(a.joins, id)
			if j.d != nil {
				j.d.ForceClose()
			}
		}
	}
}

func (a *App) askJoin(id, problem string) {
	j, w := a.joins[id], a.active()
	if j == nil || j.d != nil || w == nil {
		return
	}
	w.Present()
	text := j.n.Body
	if problem != "" {
		text = problem + "."
	}
	kind := newKindChoice(server.Known{Work: j.work})
	j.d = askCode(w, j.n.Title, text, kind, "no", "Don't Allow", "Allow", func(answer, code string) {
		j.d = nil
		if a.joins[id] != j { // it is over
			return
		}
		if answer != "yes" && answer != "no" { // it can be opened again
			a.showNotice(j.n.ID, &j.n)
			return
		}
		work := kind.work.Active()
		j.work = work
		go func() {
			r, err := a.link.ask(server.Call{Do: "join-allow", Text: id, Code: code, Now: answer == "yes", Work: work})
			idle(func() {
				switch {
				case server.WrongCode(err):
					a.askJoin(id, err.Error())
				case err != nil:
					w.say("Not Connected", err.Error()+".")
				case answer == "yes":
					d := adw.NewAlertDialog("Now Type This on the Other Computer", "Then the two are connected. It shows up in Preferences > Server.")
					d.SetExtraChild(codeLabel(r.Text))
					d.AddResponse("ok", "Done")
					d.Present(w)
				}
			})
		}()
	})
}

// --- what a computer is for --------------------------------------------------------------------

// kindChoice is Remote.Work, for the user to choose.
type kindChoice struct {
	*gtk.Box
	work *gtk.CheckButton
}

func newKindChoice(now server.Known) *kindChoice {
	c := &kindChoice{Box: vbox(6), work: gtk.NewCheckButton()}
	runs := gtk.NewCheckButton()
	c.work.SetGroup(runs)
	add := func(b *gtk.CheckButton, title, text string) {
		about := vbox(0)
		about.Append(wrapped(title))
		about.Append(wrapped(text, "dim-label", "caption"))
		b.SetChild(about)
		c.Append(b)
	}
	add(runs, "Only runs Claude", "It gets nothing from this computer: no To Do, AWS, skills or shortcuts. It has its own Claude login.")
	add(c.work, "Work computer", "It uses this computer's To Do list and AWS Vault, and you can share skills and settings with it.")
	runs.SetActive(!now.Work)
	c.work.SetActive(now.Work)
	return c
}

// showKind changes what a computer is for.
func (g *computersGroup) showKind(c *computer) {
	kind := newKindChoice(c.Known)
	trust := gtk.NewCheckButton()
	about := vbox(0)
	about.Append(wrapped("Trust what comes from it"))
	about.Append(wrapped("Its changes to skills, hooks and settings come here without asking, and Claude checks its tasks by itself. Who takes over that computer can then run programs here.", "dim-label", "caption"))
	trust.SetChild(about)
	trust.SetActive(c.Trust)
	trust.SetMarginTop(12)
	trust.SetSensitive(c.Work)
	kind.work.ConnectToggled(func() { trust.SetSensitive(kind.work.Active()) })
	kind.Append(trust)
	d := adw.NewAlertDialog("What “"+c.Name+"” Is For", "")
	d.SetExtraChild(kind)
	d.AddResponse("cancel", "Cancel")
	d.AddResponse("ok", "Save")
	d.SetResponseAppearance("ok", adw.ResponseSuggested)
	d.SetCloseResponse("cancel")
	d.ConnectResponse(func(r string) {
		if r != "ok" || g.gone {
			return
		}
		work := kind.work.Active()
		g.a.askComputers(server.Call{Do: "computer-kind", Text: c.id(), Work: work, Trust: work && trust.Active()}, true, func(err error) {
			if g.gone {
				return
			}
			if err != nil {
				sayOver(g.over, "Not Changed", err.Error()+".")
			}
			g.fill()
		})
	})
	d.Present(g.over)
}

func useText(k server.Known) string {
	switch {
	case k.Trust:
		return "Work computer, trusted"
	case k.Work:
		return "Work computer"
	}
	return "Only runs Claude"
}

// --- in the Preferences ------------------------------------------------------------------------

// mainRow says which server is the main one, and connects to one. show is for when that may have changed.
func (a *App) mainRow(over func() gtk.Widgetter) (row *adw.ActionRow, show func()) {
	row = adw.NewActionRow()
	row.SetTitle("Main server")
	arrow := gtk.NewImageFromIconName("go-next-symbolic")
	row.AddSuffix(arrow)
	looking := false
	show = func() {
		if looking {
			return
		}
		direct := 0
		for _, c := range a.computers {
			if c.Via == "" {
				direct++
			}
		}
		text, can := "This computer is on its own. Click to look for a main one on the network", true
		if name := server.ListKeeper(); name != "" {
			text, can = name+". To leave it, remove it below", false
		} else if name := server.OnlyRunsFor(); name != "" {
			text, can = "This computer only runs Claude for "+name+". To end that, remove it below", false
		} else if direct > 0 {
			text, can = "This one, with "+computersCount(direct)+" added to it", false
		}
		if text = escape(text); row.Subtitle() != text {
			row.SetSubtitle(text)
		}
		row.SetActivatable(can)
		arrow.SetVisible(can)
	}
	row.ConnectActivated(func() {
		if looking {
			return
		}
		looking = true
		row.SetSubtitle("Looking for other servers…")
		go func() {
			r, err := a.link.ask(server.Call{Do: "find-main", Now: true})
			idle(func() {
				looking = false
				show()
				switch o := over(); {
				case o == nil:
				case err != nil:
					sayOver(o, "Can't Look for Servers", err.Error()+".")
				case len(r.Found) == 0:
					sayOver(o, "No Other Server Was Found", "On the main server, turn on “Let other devices connect” in Preferences > Server. If a firewall runs there, it has to let the port in for TCP and UDP. With ufw: sudo ufw allow 47821.\n\nIf the two can't find each other, add this computer there with “Add a Computer…”.")
				default:
					a.offerMain(o, r.Found, show)
				}
			})
		}()
	})
	show()
	return row, show
}
