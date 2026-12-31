package ui

import (
	"log/slog"
	"slices"

	"github.com/diamondburned/gotk4/pkg/gio/v2"
	glibv2 "github.com/diamondburned/gotk4/pkg/glib/v2"

	"terminus/internal/server"
)

// Notifications: the servers say what the user should know (internal/server/notices.go), and the app
// shows it unless it is in sight.

// getNotices has a new connection's server tell them, and from then on what changes.
func (l *link) getNotices() {
	l.mu.Lock()
	k := l.client
	l.mu.Unlock()
	if k == nil || !k.Notices {
		return
	}
	if _, err := k.Call(server.Call{Do: "notices"}); err != nil {
		slog.Warn("no notices from the server", "error", err)
	}
}

// takeNotices takes in all that a server has to say now.
func (a *App) takeNotices(l *link, all []server.Notice) {
	if a.frozen || l.gone {
		return
	}
	for id, was := range l.told {
		if !slices.ContainsFunc(all, func(n server.Notice) bool { return n.ID == id }) {
			a.WithdrawNotification(was)
			delete(l.told, id)
			delete(l.toldAt, id)
		}
	}
	if l.way == nil {
		a.takeJoins(all)
		if l.notices == nil {
			a.clearLeftovers(all)
		}
	}
	l.notices = append([]server.Notice{}, all...)
	a.showBells()
	if l.told == nil {
		l.told, l.toldAt = map[string]string{}, map[string]int64{}
	}
	for _, n := range all {
		if n.Computer != "" || l.toldAt[n.ID] == n.At.UnixNano() { // another computer says it itself, to its tabs
			continue
		}
		l.toldAt[n.ID] = n.At.UnixNano()
		if !a.concerns(l, &n) {
			continue
		}
		name := n.ID
		if n.Session != "" {
			name = n.Session
		}
		l.told[n.ID] = name
		if n.Shown { // before a restart: it is still there, and is to go once it no longer holds
			continue
		}
		a.showNotice(name, &n)
		if l.way == nil {
			go l.ask(server.Call{Do: "notice-shown", Text: n.ID})
		}
	}
}

// concerns is whether to show a notice here: of a session, one with a tab here that isn't in the
// window in use (its tab is marked there), or in a closed project.
func (a *App) concerns(l *link, n *server.Notice) bool {
	if n.Session == "" {
		return l.way == nil
	}
	if n.Focus != "" && n.Focus != server.ThisDevice() {
		return false
	}
	for c := range a.conversations() {
		if c.S.ID == n.Session && c.pane != nil && (c.computer == nil) == (l.way == nil) {
			return !c.pane.win.IsActive()
		}
	}
	return l.way == nil && a.closedWith(n.Session) != ""
}

// closedWith is the closed project that has a tab with this session.
func (a *App) closedWith(session string) string {
	for _, st := range a.closed {
		if slices.ContainsFunc(st.Layout.all(), func(t tabState) bool { return t.ID == session && t.Computer == "" }) {
			return st.Project.Name
		}
	}
	return ""
}

func (a *App) showNotice(name string, n *server.Notice) {
	g := gio.NewNotification(n.Title)
	g.SetBody(n.Body)
	if n.Urgent {
		g.SetPriority(gio.NotificationPriorityHigh)
	}
	switch {
	case n.Session != "":
		target := glibv2.NewVariantString(n.Session)
		if n.Request != "" {
			g.AddButtonWithTarget("Allow", "app.allow", glibv2.NewVariantString(n.Session+" "+n.Request+" "+n.Key))
		}
		g.SetDefaultActionAndTarget("app.focus-session", target)
		g.AddButtonWithTarget("Open", "app.focus-session", target)
	case n.Task != "":
		g.SetDefaultActionAndTarget("app.show-task", glibv2.NewVariantString(n.List+"/"+n.Task))
	case n.Vault != "":
		g.AddButtonWithTarget("Renew", "app.renew-vault", glibv2.NewVariantString(n.Vault))
	case n.Kind == "join":
		target := glibv2.NewVariantString(n.Request)
		g.SetDefaultActionAndTarget("app.ask-join", target)
		g.AddButtonWithTarget("Type the Code…", "app.ask-join", target)
	case n.Kind == "foreign":
		g.SetDefaultActionAndTarget("app.show-task", glibv2.NewVariantString(n.Key+"/"+n.Request))
		g.AddButtonWithTarget("Allow", "app.allow-check", glibv2.NewVariantString(n.Key+" "+n.Request))
	case n.Kind == "differ":
		g.SetDefaultAction("app.server-preferences")
	}
	a.SendNotification(name, g)
}

// GoTo goes to a session's tab, also one of a closed project. It is false if none has it.
func (a *App) GoTo(session string) bool {
	if name := a.closedWith(session); name != "" && a.session(session) == nil {
		a.openProject(name)
	}
	if c := a.session(session); c != nil {
		a.focus(c)
		return true
	}
	return false
}
