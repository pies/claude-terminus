package ui

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"claude-terminus/internal/server"
	"claude-terminus/internal/shared"
)

// The part of the Preferences that has skills, CLAUDE.md, hooks and settings be the same on other
// computers (internal/server/sharing.go).

const sharingText = "CLAUDE.md, skills, hooks, agents, commands, plugins, MCP servers, the settings of Claude Code and its memory of your projects are the same here and there: what you change here goes to all, and what you change there waits for your OK, unless you trust that computer. Logins, keys and environment variables stay each computer's own."

type sharingGroup struct {
	*adw.PreferencesGroup
	a       *App
	over    gtk.Widgetter
	rows    map[string]*adw.SwitchRow // by computer
	choices map[string]*adw.ActionRow // by computer and item
	setting bool                      // the switches are changed by us
	busy    map[string]bool
	waiting map[string][]shared.Change // by computer: what came from there
	gone    bool
}

func newSharingGroup(a *App) *sharingGroup {
	g := &sharingGroup{PreferencesGroup: adw.NewPreferencesGroup(), a: a, rows: map[string]*adw.SwitchRow{}, choices: map[string]*adw.ActionRow{}, busy: map[string]bool{}, waiting: map[string][]shared.Change{}}
	g.SetTitle("The Same on All Computers")
	g.SetDescription(sharingText)
	g.SetVisible(false)
	return g
}

func (g *sharingGroup) follow() {
	tick := func() bool {
		if !g.gone && len(g.a.computers) > 0 {
			g.read()
		}
		return !g.gone
	}
	tick()
	after(2000, tick)
}

func (g *sharingGroup) read() {
	go func() {
		r, err := g.a.link.ask(server.Call{Do: "sharing"})
		if err != nil {
			return // an older server doesn't know it
		}
		idle(func() {
			if !g.gone {
				g.show(r.Sharing)
			}
		})
	}()
}

func (g *sharingGroup) show(all []server.Sharing) {
	g.SetVisible(len(all) > 0)
	have := map[string]bool{}
	for _, s := range all {
		have[s.ID] = true
		r := g.rows[s.ID]
		if r == nil {
			r = adw.NewSwitchRow()
			r.SetTitle(escape(s.Name))
			onProperty(r, "active", func() {
				if g.setting {
					return
				}
				if r.Active() {
					g.preview(s)
				} else {
					g.do(server.ShareCall{ID: s.ID, Do: "off"}, nil)
				}
			})
			r.AddPrefix(iconButton("dialog-information-symbolic", "What stays each computer's own", func() { g.own(s) }))
			g.rows[s.ID] = r
			g.Add(r)
		}
		if !g.busy[s.ID] {
			g.setting = true
			r.SetActive(s.On)
			g.setting = false
			r.SetSensitive(s.There || s.On)
		}
		if text := escape(sharingState(s)); r.Subtitle() != text {
			r.SetSubtitle(text)
		}
		var waiting []shared.Change
		for _, c := range s.Differ {
			key := s.ID + " " + c.Name
			have[key] = true
			if c.ToHere {
				waiting = append(waiting, c)
			}
			if g.choices[key] == nil {
				row := adw.NewActionRow()
				row.SetTitle(escape(capital(itemText(c.Name))))
				row.SetSubtitle(escape(differText(c, s.Name)))
				row.SetActivatable(true)
				row.AddSuffix(label("Choose…", "dim-label"))
				row.AddSuffix(gtk.NewImageFromIconName("go-next-symbolic"))
				row.ConnectActivated(func() { g.choose(s, c) })
				g.choices[key] = row
				g.Add(row)
			}
		}
		if key := s.ID + " all"; len(waiting) > 1 {
			have[key] = true
			g.waiting[s.ID] = waiting
			if g.choices[key] == nil {
				row := adw.NewActionRow()
				row.SetTitle("Take all changes from " + escape(s.Name) + "…")
				row.SetActivatable(true)
				row.AddSuffix(gtk.NewImageFromIconName("go-next-symbolic"))
				row.ConnectActivated(func() { g.takeAll(s, g.waiting[s.ID]) })
				g.choices[key] = row
				g.Add(row)
			}
		}
	}
	for id, r := range g.rows {
		if !have[id] {
			g.Remove(r)
			takeApart(r)
			delete(g.rows, id)
		}
	}
	for key, r := range g.choices {
		if !have[key] {
			g.Remove(r)
			takeApart(r)
			delete(g.choices, key)
		}
	}
}

func sharingState(s server.Sharing) string {
	switch {
	case !s.On && !s.There:
		return "Not connected"
	case !s.On:
		return "Each has its own"
	case len(s.Differ) == 1:
		return "All the same but one: choose which to keep"
	case len(s.Differ) > 1:
		return fmt.Sprintf("All the same but %d: choose which to keep", len(s.Differ))
	case !s.There:
		return "Not connected: changes go over once it is"
	case s.Doing != "":
		return "Bringing over " + itemText(s.Doing) + "…"
	case s.Problem != "":
		return capital(s.Problem)
	case s.Same.IsZero():
		return "Comparing…"
	}
	return "The same"
}

// itemText is "the skill tea".
func itemText(name string) string {
	kind, rest, ok := strings.Cut(name, "/")
	if !ok {
		return name
	}
	switch kind {
	case "settings":
		return "the setting “" + rest + "”"
	case "memory":
		project, note, _ := strings.Cut(rest, "/")
		return "the memory “" + strings.TrimSuffix(note, ".md") + "” of " + strings.TrimLeft(project, "~-")
	case "mcp":
		return "the MCP server “" + rest + "”"
	case "plugins":
		rest, _, _ = strings.Cut(rest, "@")
	}
	return "the " + strings.TrimSuffix(strings.ReplaceAll(kind, "-", " "), "s") + " “" + rest + "”"
}

func differText(c shared.Change, there string) string {
	switch {
	case c.ToHere && c.Here == "":
		return "New on " + there + ", and waits for your OK"
	case c.ToHere && c.There == "":
		return "Removed on " + there + ". That waits for your OK"
	case c.ToHere:
		return "Changed on " + there + ", and waits for your OK"
	case c.Here == "":
		return "Removed here, and still on " + there
	case c.There == "":
		return "Removed on " + there + ", and still here"
	}
	return "Not the same here and on " + there
}

// do asks the server. done is called in the main loop when it went well.
func (g *sharingGroup) do(c server.ShareCall, done func(*server.SharePreview)) {
	g.busy[c.ID] = true
	go func() {
		r, err := g.a.link.ask(server.Call{Do: "share", Share: &c})
		idle(func() {
			if g.gone {
				return
			}
			delete(g.busy, c.ID)
			if err != nil {
				g.say("That Didn't Work", err.Error()+".")
			} else if done != nil {
				done(r.Preview)
			}
			g.read()
		})
	}()
}

func (g *sharingGroup) say(title, text string) {
	d := adw.NewAlertDialog(title, text)
	d.AddResponse("ok", "OK")
	d.Present(g.over)
}

// preview shows what would change before it does for the first time.
func (g *sharingGroup) preview(s server.Sharing) {
	g.do(server.ShareCall{ID: s.ID, Do: "preview"}, func(p *server.SharePreview) {
		if p == nil {
			return
		}
		g.busy[s.ID] = true // the switch stays as the user left it
		d := adw.NewAlertDialog("Share With “"+s.Name+"”?", "Hooks, skills and plugins can run programs. What is replaced is kept in a folder on that computer.")
		d.SetExtraChild(changesView(p.Changes, s.Name))
		d.AddResponse("cancel", "Cancel")
		d.AddResponse("on", "Share")
		d.SetResponseAppearance("on", adw.ResponseSuggested)
		d.SetDefaultResponse("on")
		d.SetCloseResponse("cancel")
		d.ConnectResponse(func(r string) {
			delete(g.busy, s.ID)
			if g.gone {
				return
			}
			if r == "on" {
				g.do(server.ShareCall{ID: s.ID, Do: "on"}, nil)
			} else {
				g.read()
			}
		})
		d.Present(g.over)
	})
}

// changesView lists what goes where.
func changesView(all []shared.Change, there string) gtk.Widgetter {
	to, from, differ := []string{}, []string{}, []string{}
	notes := map[bool]int{} // of Claude's memory: too many to name
	for _, c := range all {
		name := itemText(c.Name)
		if strings.HasPrefix(c.Name, "memory/") && !c.Differ {
			notes[c.ToHere]++
			continue
		}
		switch {
		case c.Differ:
			differ = append(differ, name)
		case c.ToHere:
			from = append(from, name)
		default:
			to = append(to, name)
		}
	}
	box := vbox(6)
	add := func(title string, names []string) {
		if len(names) == 0 {
			return
		}
		head := label(title, "heading")
		head.SetXAlign(0)
		box.Append(head)
		text := wrapped(capital(strings.Join(names, ", ")), "dim-label")
		text.SetMarginBottom(6)
		box.Append(text)
	}
	for toHere, n := range notes {
		text := "a note of Claude’s memory"
		if n > 1 {
			text = fmt.Sprintf("%d notes of Claude’s memory", n)
		}
		if toHere {
			from = append(from, text)
		} else {
			to = append(to, text)
		}
	}
	add("To "+there, to)
	add("To this computer, once you say so", from)
	add("Not the same: you choose afterwards", differ)
	if len(all) == 0 {
		box.Append(wrapped("Nothing changes now: both have the same.", "dim-label"))
	}
	return scrolling(box)
}

// own lists what isn't shared, on both.
func (g *sharingGroup) own(s server.Sharing) {
	g.do(server.ShareCall{ID: s.ID, Do: "own"}, func(p *server.SharePreview) {
		if p == nil {
			return
		}
		box := vbox(6)
		for _, on := range []struct {
			title string
			items map[string]string
		}{{"This computer", p.OwnHere}, {s.Name, p.OwnThere}} {
			head := label(on.title, "heading")
			head.SetXAlign(0)
			box.Append(head)
			if len(on.items) == 0 {
				box.Append(wrapped("Nothing", "dim-label"))
			}
			for _, name := range slices.Sorted(maps.Keys(on.items)) {
				box.Append(wrapped(capital(itemText(name))))
				why := wrapped(on.items[name], "dim-label", "caption")
				why.SetMarginBottom(4)
				box.Append(why)
			}
		}
		d := adw.NewAlertDialog("Not Shared", "Besides logins and keys. An MCP server or plugin that needs a login or a key gets it once on each computer.")
		d.SetExtraChild(scrolling(box))
		d.AddResponse("ok", "Close")
		d.Present(g.over)
	})
}

func scrolling(child gtk.Widgetter) *gtk.ScrolledWindow {
	s := gtk.NewScrolledWindow()
	s.SetChild(child)
	s.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	s.SetMaxContentHeight(420)
	s.SetPropagateNaturalHeight(true)
	return s
}

// takeAll takes what the user sees in the list.
func (g *sharingGroup) takeAll(s server.Sharing, all []shared.Change) {
	names := []string{}
	for _, c := range all {
		how := "changed"
		if c.Here == "" {
			how = "new"
		} else if c.There == "" {
			how = "removed"
		}
		names = append(names, capital(itemText(c.Name))+" ("+how+")")
	}
	d := adw.NewAlertDialog("Take All Changes From “"+s.Name+"”?", "Hooks, skills and plugins can run programs on this computer and on those you share with. To see what is in one, choose it by itself.")
	d.SetExtraChild(scrolling(wrapped(strings.Join(names, "\n"), "dim-label")))
	d.AddResponse("cancel", "Later")
	d.AddResponse("take", "Take All")
	d.SetCloseResponse("cancel")
	d.ConnectResponse(func(r string) {
		if r == "take" && !g.gone {
			g.do(server.ShareCall{ID: s.ID, Do: "take", All: all}, nil)
		}
	})
	d.Present(g.over)
}

// choose shows both, and keeps the one that the user wants on all computers.
func (g *sharingGroup) choose(s server.Sharing, c shared.Change) {
	g.do(server.ShareCall{ID: s.ID, Do: "show", Name: c.Name}, func(p *server.SharePreview) {
		if p == nil {
			return
		}
		d := adw.NewAlertDialog(capital(itemText(c.Name)), differText(c, s.Name)+". Red is what only this computer has, green what only "+s.Name+" has. The one you keep goes to all computers.")
		view := scrolling(diffView(shared.Diff(c.Name, p.Here, p.There), ""))
		view.SetSizeRequest(560, -1)
		d.SetExtraChild(view)
		here, there := "Keep This Computer’s", "Keep "+s.Name+"’s"
		if c.Here == "" {
			here = "Remove It There Too"
		}
		if c.There == "" {
			there = "Remove It Here Too"
		}
		d.AddResponse("cancel", "Later")
		d.AddResponse("there", there)
		d.AddResponse("here", here)
		d.SetCloseResponse("cancel")
		d.ConnectResponse(func(r string) {
			if (r == "here" || r == "there") && !g.gone {
				g.do(server.ShareCall{ID: s.ID, Do: r, Name: c.Name}, nil)
			}
		})
		d.Present(g.over)
	})
}
