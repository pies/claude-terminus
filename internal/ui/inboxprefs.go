package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"terminus/internal/todo"
)

// The Inbox page of Preferences: which sources of which Claude account a list reads, what to look
// for in them, and the account that does the list's work.

type inboxPage struct {
	*adw.PreferencesPage
	lists  []*todo.Compiler
	list   *todo.Compiler
	groups []*adw.PreferencesGroup
	shown  string // the sources it shows
	keep   func() // keeps the words being typed
	gone   bool
}

func newInboxPage(w *Window) *inboxPage {
	p := &inboxPage{PreferencesPage: adw.NewPreferencesPage(), list: w.todoList()}
	add := func(t *todo.Compiler) {
		if t != nil && !slices.Contains(p.lists, t) {
			p.lists = append(p.lists, t)
		}
	}
	add(w.app.todoOf(nil)) // the main one first
	for _, o := range w.app.windows {
		add(o.todoList())
	}
	p.ConnectMap(func() {
		if p.groups == nil {
			p.look()
		}
	})
	return p
}

// look shows the list's sources, and finds out again which there are.
func (p *inboxPage) look() {
	if p.list != nil {
		p.list.LookAtServers()
	}
	p.fill()
}

// follow shows sources as they become known, while Preferences is open.
func (p *inboxPage) follow() {
	after(500, func() bool {
		if !p.gone && p.groups != nil && p.list != nil && p.sources() != p.shown {
			p.fill()
		}
		return !p.gone
	})
}

func (p *inboxPage) close() {
	p.gone = true
	if p.keep != nil {
		p.keep()
	}
}

func (p *inboxPage) sources() string {
	servers, looking := p.list.FeedServers()
	return fmt.Sprint(servers, looking, p.list.FeedAccounts())
}

// set changes the options as they are now: another app may have changed them too.
func (p *inboxPage) set(change func(o *todo.FeedOptions)) {
	o := p.list.FeedOptions()
	change(&o)
	p.list.SetFeedOptions(o)
}

func (p *inboxPage) group(title, description string) *adw.PreferencesGroup {
	g := adw.NewPreferencesGroup()
	g.SetTitle(escape(title))
	g.SetDescription(escape(description))
	p.groups = append(p.groups, g)
	p.Add(g)
	return g
}

func (p *inboxPage) fill() {
	if p.keep != nil {
		p.keep()
		p.keep = nil
	}
	for _, g := range p.groups {
		p.Remove(g)
	}
	p.groups = nil
	top := p.group("Inbox", "Sums up what is new for you in the sources you choose here. A small session (Haiku) reads them, and never changes anything.")
	if p.list == nil {
		return
	}
	p.shown = p.sources()
	if len(p.lists) > 1 {
		top.Add(p.listRow())
	}
	top.Add(p.whenRow())

	o := p.list.FeedOptions()
	servers, looking := p.list.FeedServers()
	accounts := p.list.FeedAccounts()
	slices.SortStableFunc(servers, func(x, y todo.FeedServer) int {
		return cmp.Or(strings.Compare(x.Account, y.Account), strings.Compare(strings.ToLower(x.Label()), strings.ToLower(y.Label())))
	})
	kinds := map[string]bool{}
	var g *adw.PreferencesGroup
	for i, s := range servers {
		if i == 0 || s.Account != servers[i-1].Account {
			title, about := "Sources", ""
			if len(accounts) > 1 {
				title, about = accountLabel(accounts, s.Account), "Read by a session of this account, and counts towards its usage."
			}
			g = p.group(title, about)
		}
		g.Add(p.sourceRow(s, o, servers))
		kinds[s.Kind] = kinds[s.Kind] || s.Connected()
	}
	if len(servers) == 0 {
		text := "None is connected. Connect mail, Slack, Jira or a calendar in claude.ai (Settings → Connectors), or with /mcp in a session."
		if looking {
			text = "Looking at the MCP servers of your accounts…"
		}
		p.group("Sources", text)
	}

	what := p.group("What to Look For", "")
	if kinds["chat"] {
		what.Add(p.switchRow("Direct messages", "Direct and group messages to you", o.SlackDMs, func(o *todo.FeedOptions, on bool) { o.SlackDMs = on }))
		what.Add(p.switchRow("Mentions and thread replies", "Messages that mention you, and replies in your threads", o.SlackMentions, func(o *todo.FeedOptions, on bool) { o.SlackMentions = on }))
	}
	if kinds["jira"] {
		what.Add(p.switchRow("Issues given to me", "", o.JiraAssigned, func(o *todo.FeedOptions, on bool) { o.JiraAssigned = on }))
		what.Add(p.switchRow("Comments and changes on my issues", "Also where you are mentioned", o.JiraChanges, func(o *todo.FeedOptions, on bool) { o.JiraChanges = on }))
	}
	what.Add(p.wordsRow(o.Extra))

	if len(accounts) > 1 {
		p.group("Account", "").Add(p.workerRow(o, accounts))
	}
	var missing []string
	for _, k := range todo.KnownSources {
		if !slices.ContainsFunc(servers, func(s todo.FeedServer) bool {
			return strings.Contains(strings.ToLower(s.Name), strings.ToLower(k.Name))
		}) {
			missing = append(missing, k.Name)
		}
	}
	if len(missing) > 0 && len(servers) > 0 {
		p.group("Not Connected", strings.Join(missing, ", ")+". Connect one in claude.ai (Settings → Connectors), or add its MCP server to Claude Code.")
	}
}

// listRow chooses the list that the page is about.
func (p *inboxPage) listRow() *adw.ComboRow {
	var names []string
	for _, t := range p.lists {
		names = append(names, cmp.Or(t.Project, "Main list"))
	}
	row := adw.NewComboRow()
	row.SetTitle("List")
	row.SetSubtitle("Each project with a list of its own has its own Inbox")
	row.SetModel(gtk.NewStringList(names))
	row.SetSelected(uint(max(0, slices.Index(p.lists, p.list))))
	onProperty(row, "selected", func() {
		if i := int(row.Selected()); i < len(p.lists) && p.lists[i] != p.list {
			if p.keep != nil { // into the list it was typed for
				p.keep()
				p.keep = nil
			}
			p.list = p.lists[i]
			idle(func() { // not while its row is in use
				if !p.gone {
					p.look()
				}
			})
		}
	})
	return row
}

func (p *inboxPage) whenRow() *adw.ActionRow {
	every, busy := p.list.FeedRhythm()
	when := "Every 15 minutes, and more often at the hours when new things usually come"
	if len(busy) > 0 {
		if len(busy) > 6 {
			busy = append(busy[:6], "…")
		}
		when = "Every 15 minutes, and every 5 or 10 at your busy hours: " + strings.Join(busy, ", ")
	}
	row := adw.NewActionRow()
	row.SetTitle("When it looks")
	row.SetSubtitle(when)
	row.SetTooltipText(fmt.Sprintf("Now: every %d minutes", int(every.Minutes())))
	now := gtk.NewButtonWithLabel("Look Now")
	now.SetVAlign(gtk.AlignCenter)
	now.SetTooltipText("Changes made here count from the next look")
	now.ConnectClicked(func() {
		if p.keep != nil {
			p.keep()
		}
		p.list.LookAtFeed()
	})
	row.AddSuffix(now)
	return row
}

func (p *inboxPage) sourceRow(s todo.FeedServer, o todo.FeedOptions, servers []todo.FeedServer) gtk.Widgetter {
	const login = "Needs a login: /mcp in a session, or claude.ai (Settings → Connectors)"
	on := o.On(s.Account, s.Key)
	if !s.Connected() && !(o.Chosen && on) { // a chosen one can be turned off
		row := adw.NewActionRow()
		row.SetUseMarkup(false)
		row.SetTitle(s.Label())
		row.SetSubtitle(login)
		row.AddCSSClass("dim-label")
		return row
	}
	about := kindText(s.Kind)
	if !s.Connected() {
		about = login
	}
	return p.switchRow(s.Label(), about, on, func(o *todo.FeedOptions, on bool) { o.Turn(s.Account, s.Key, on, servers) })
}

func (p *inboxPage) switchRow(title, about string, on bool, set func(o *todo.FeedOptions, on bool)) *adw.SwitchRow {
	row := adw.NewSwitchRow()
	row.SetUseMarkup(false)
	row.SetTitle(title)
	row.SetSubtitle(about)
	row.SetActive(on)
	onProperty(row, "active", func() { p.set(func(o *todo.FeedOptions) { set(o, row.Active()) }) })
	return row
}

func (p *inboxPage) wordsRow(now string) *adw.EntryRow {
	row := adw.NewEntryRow()
	row.SetTitle("Also, in your words, such as: leave out bots")
	row.SetText(now)
	row.SetShowApplyButton(true)
	list := p.list
	p.keep = func() {
		if text := strings.TrimSpace(row.Text()); text != now {
			now = text
			o := list.FeedOptions()
			o.Extra = text
			list.SetFeedOptions(o)
		}
	}
	row.ConnectApply(p.keep)
	return row
}

func (p *inboxPage) workerRow(o todo.FeedOptions, accounts []todo.FeedAccount) *adw.ComboRow {
	labels, at := []string{"Same as its sessions"}, 0
	for i, a := range accounts {
		labels = append(labels, a.Label)
		if o.Worker != nil && *o.Worker == a.Name {
			at = i + 1
		}
	}
	row := adw.NewComboRow()
	row.SetTitle("Account that does the work")
	row.SetSubtitle("Updates To Do, sorts Inbox into topics, and checks tasks")
	row.SetModel(gtk.NewStringList(labels))
	row.SetSelected(uint(at))
	onProperty(row, "selected", func() {
		p.set(func(o *todo.FeedOptions) {
			o.Worker = nil
			if i := int(row.Selected()); i > 0 && i <= len(accounts) {
				o.Worker = &accounts[i-1].Name
			}
		})
	})
	return row
}

func accountLabel(accounts []todo.FeedAccount, account string) string {
	for _, a := range accounts {
		if a.Name == account {
			return a.Label
		}
	}
	return cmp.Or(account, "Main")
}

func kindText(kind string) string {
	return map[string]string{"mail": "Mail", "chat": "Chat", "jira": "Issues", "calendar": "Calendar", "meetings": "Meeting notes and action items"}[kind]
}

// showInboxPreferences opens Preferences at Inbox.
func (a *App) showInboxPreferences() {
	if d, _ := a.preferences(); d != nil {
		d.SetVisiblePageName("Inbox")
	}
}
