package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"terminus/internal/markdown"
	"terminus/internal/todo"
)

// The feed, under the list: what is new in the user's mail, chat, Jira and the like. Each can
// become a task (with who it is from and through what), be starred, or be archived.

type feedView struct {
	*gtk.Box
	v            *todoView
	items        *gtk.Box
	count        *gtk.Label
	status       *gtk.Label
	spinner      *adw.Spinner
	clear        *gtk.Button
	shown        string
	options      *gtk.Popover // what to show, while it is open
	serversShown string       // the sources it shows
	keepExtra    func()
	head         *gtk.Box // its title and buttons: in the Inbox tool window's header
	title        *gtk.Label
	countBox     *gtk.Box
	refresh      *gtk.Button
	clearBox     *gtk.Box
	findSw       *searchSwitch // the search field, or narrow, its button
	optionsBtn   *gtk.MenuButton
	find         *gtk.SearchEntry // what to look for in it; shown with the search button
	every        time.Duration    // how often it looks now, as of everyAt
	everyAt      time.Time
	open         map[string]bool // topics and parts of them that the user opened
}

func (v *todoView) newFeed() *feedView {
	f := &feedView{open: map[string]bool{}, Box: vbox(0, "todo-feed"), v: v, items: vbox(0, "todo-feed-items"), count: label("", "todo-feed-count"),
		status: label("", "todo-quiet", "todo-feed-status"), spinner: adw.NewSpinner()}
	head := hbox(8, "todo-feed-head")
	f.title = label("Inbox", "heading", "tool-title")
	head.Append(f.title)
	f.count.SetVAlign(gtk.AlignCenter) // a small badge, not as tall as the bar
	f.count.SetTooltipText("New since you last looked. Click: mark them all seen")
	f.count.SetCursorFromName("pointer")
	seen := gtk.NewGestureClick()
	seen.ConnectReleased(func(int, float64, float64) { f.do(v.list.SeeFeed) })
	control(f.count, seen)
	f.countBox = hbox(0) // the count comes and goes; the user may hide this
	f.countBox.SetVAlign(gtk.AlignCenter)
	f.countBox.Append(f.count)
	head.Append(f.countBox)
	f.status.SetEllipsize(pango.EllipsizeEnd)
	f.status.SetXAlign(0)
	gap := gtk.NewBox(gtk.OrientationHorizontal, 0) // the buttons at the end
	gap.SetHExpand(true)
	head.Append(gap)
	head.Append(f.spinner)
	refresh := iconButton("view-refresh-symbolic", "Look for new things now (mail, chat, Jira and the like)", func() {
		v.later(v.list.LookAtFeed)
	})
	refresh.AddCSSClass("flat")
	head.Append(refresh)
	f.refresh = refresh
	f.clear = iconButton("edit-clear-all-symbolic", "Archive all but the starred", func() { f.do(func() { v.list.DismissFeed("") }) })
	f.clear.AddCSSClass("flat")
	f.clearBox = hbox(0) // Archive All comes and goes; the user may hide this
	f.clearBox.Append(f.clear)
	head.Append(f.clearBox)
	// The search: a field where there is room, else a button with the field in its popover (as To Do's).
	f.find = gtk.NewSearchEntry()
	const findTip = "Search in Inbox: titles, details, who and where from"
	f.findSw = newSearchSwitch(f.find, findTip, 240, gap)
	f.find.SetTooltipText(findTip)
	f.find.ConnectSearchChanged(f.update)
	f.find.ConnectStopSearch(func() { f.find.SetText(""); f.findSw.btn.Popdown() })
	head.Append(f.findSw.box)
	settings := gtk.NewMenuButton()
	settings.SetIconName("view-more-symbolic")
	settings.SetTooltipText("Options: what to show")
	settings.AddCSSClass("flat")
	settings.SetCreatePopupFunc(func(b *gtk.MenuButton) { b.SetPopover(f.optionsPopover()) })
	head.Append(settings)
	f.optionsBtn = settings
	f.head = head
	f.status.AddCSSClass("todo-feed-status-line") // under the header: there it has room
	body := vbox(0)
	body.Append(f.status)
	scroll := gtk.NewScrolledWindow()
	scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	scroll.SetVExpand(true)
	scroll.SetChild(f.items)
	body.Append(scroll)
	bin := adw.NewBreakpointBin() // for how wide it is: the search's form
	bin.SetSizeRequest(150, 90)
	bin.SetVExpand(true)
	bin.SetChild(body)
	bin.AddBreakpoint(f.findSw.breakpoint(feedSearchField))
	f.Append(bin)
	f.update()
	return f
}

// update shows the feed as it is now; it is cheap when nothing changed.
func (f *feedView) update() {
	list := f.v.list
	at, looking, failed, sources := list.FeedStatus()
	items := list.Feed()
	f.spinner.SetVisible(looking)
	status := feedStatus(at, looking, failed)
	if place := f.v.troubleText(); place != "" {
		status = place + " · " + status
	}
	f.status.SetText(status)
	why := failed
	if failed == todo.FeedNoSources || failed == todo.FeedAllOff {
		failed = "" // not a failure: says so below
	}
	if time.Since(f.everyAt) > time.Minute {
		f.every, _ = list.FeedRhythm()
		f.everyAt = time.Now()
	}
	every := f.every
	tip := failed
	if len(sources) > 0 {
		tip = strings.TrimSpace("Reads " + strings.Join(sources, ", ") + fmt.Sprintf(" every %d minutes now (more often at busy hours), only reading.\n", int(every.Minutes())) + failed)
	}
	f.status.SetTooltipText(cmpOr(tip, "Every 15 minutes or more often, a session (Haiku) reads the mail, chat and Jira connectors you chose, only reading, and sorts what is new into topics."))
	if failed != "" {
		f.status.AddCSSClass("error")
	} else {
		f.status.RemoveCSSClass("error")
	}
	seenAt := list.FeedSeen()
	unseen := unseenCount(items, seenAt)
	f.count.SetText(fmt.Sprint(unseen))
	f.count.SetVisible(unseen > 0)
	f.clear.SetVisible(len(items) > 0)

	if f.options != nil {
		if servers, looking := list.FeedServers(); fmt.Sprint(servers, looking) != f.serversShown {
			f.fillOptions()
		}
	}
	all := len(items)
	items = findFeed(items, strings.Fields(strings.ToLower(f.find.Text())))
	topics := list.FeedTopics()
	shown := fmt.Sprint(items, topics, f.open, status, seenAt, all, f.find.Text() != "")
	if shown == f.shown {
		return
	}
	f.shown = shown
	for c := f.items.FirstChild(); c != nil; c = f.items.FirstChild() {
		f.items.Remove(c)
		takeApart(c)
	}
	if len(items) == 0 && why == todo.FeedNoSources {
		f.items.Append(f.welcome())
		return
	}
	if len(items) == 0 && why == todo.FeedAllOff {
		l := wrapped("Nothing is chosen to read. Choose in ⋮ which mail, chat and other sources this Inbox reads.", "dim-label")
		l.SetMarginTop(12)
		l.SetMarginBottom(12)
		f.items.Append(l)
		return
	}
	if len(items) == 0 {
		l := label("Nothing new", "dim-label")
		if all > 0 {
			l.SetText("Nothing matches")
		}
		l.SetMarginTop(12)
		l.SetMarginBottom(12)
		f.items.Append(l)
		return
	}
	f.fillTopics(items, topics)
}

// feedStatus is the line under Inbox's header: what it does, or did last.
func feedStatus(at time.Time, looking bool, failed string) string {
	switch {
	case looking:
		return "Looking…"
	case failed == todo.FeedNoSources:
		return "No sources yet"
	case failed == todo.FeedAllOff:
		return "No source chosen"
	case failed != "":
		return "Failed: " + failed
	case !at.IsZero():
		return "Looked at " + at.Format("15:04")
	}
	return "Not looked yet"
}

// unseenCount is how many came after the user last looked.
func unseenCount(items []todo.FeedItem, seen time.Time) (n int) {
	for _, it := range items {
		if it.Got.After(seen) {
			n++
		}
	}
	return n
}

// findFeed are the items with all the terms in their title, details, who or source.
func findFeed(items []todo.FeedItem, terms []string) []todo.FeedItem {
	if len(terms) == 0 {
		return items
	}
	var found []todo.FeedItem
	for _, it := range items {
		if matches(strings.Join([]string{it.Title, it.Detail, it.Who, it.Source, it.Topic, it.Part}, " "), terms) {
			found = append(found, it)
		}
	}
	return found
}

// welcome says what the feed is for, to someone with no source connected yet.
func (f *feedView) welcome() *gtk.Box {
	box := vbox(6, "todo-feed-welcome")
	box.SetMarginTop(10)
	box.SetMarginBottom(10)
	box.SetMarginStart(4)
	box.SetMarginEnd(4)
	title := wrapped("What is new for you, in one place", "heading")
	title.SetXAlign(0)
	box.Append(title)
	for _, t := range []string{
		"Connect your mail, Slack, Jira or calendar to Claude, and every 15 minutes (more often at your busy hours) a small session (Haiku) looks at them and sums up here what is new, by topic, what needs you first. It only reads.",
		"To connect: in claude.ai, Settings → Connectors, or /mcp in a session. Then choose it in ⋮, and ↻.",
		"Click a topic for what is in it. Add it to your list with ＋, star it, or archive it. Its icon at the edge of the window hides it.",
	} {
		l := wrapped(t, "todo-more")
		l.SetXAlign(0)
		box.Append(l)
	}
	return box
}

// feedSearchField: up to this width Inbox's search is a button, not a field.
const feedSearchField = 380

// headParts are what of its header the user may hide.
func (f *feedView) headParts() []toolPart {
	return []toolPart{{"name", "Name", f.title}, {"count", "Count", f.countBox}, {"refresh", "Look Now", f.refresh},
		{"clear", "Archive All", f.clearBox}, {"search", "Search", f.findSw.box}, {"options", "Options", f.optionsBtn}}
}

// do changes the feed, then shows it as it is now, not at the next tick.
func (f *feedView) do(change func()) {
	f.v.later(func() {
		change()
		f.update()
	})
}

// itemRow is one thing's row, bold if it is new.
func (f *feedView) itemRow(it todo.FeedItem) *gtk.Box {
	row := vbox(2, "todo-feed-row")
	setClass(row, "todo-feed-unseen", it.Got.After(f.v.list.FeedSeen()))
	setClass(row, "todo-feed-starred", it.Star)
	top := hbox(6)
	icon := gtk.NewImageFromIconName(feedIcon(it.Source))
	icon.SetVAlign(gtk.AlignStart)
	icon.SetTooltipText(it.Source)
	icon.AddCSSClass("todo-feed-icon")
	top.Append(icon)
	title := wrapped(it.Title, "todo-feed-item")
	title.SetHExpand(true)
	if it.Link != "" {
		title.SetMarkup(`<a href="` + markdown.Escape(it.Link) + `">` + markdown.Escape(it.Title) + `</a>`)
		title.ConnectActivateLink(func(uri string) bool { openLink(uri, f.v); return true })
		title.SetTooltipText(it.Link)
	}
	top.Append(title)
	row.Append(top)
	if it.Detail != "" {
		row.Append(wrapped(it.Detail, "todo-feed-summary", "todo-feed-detail"))
	}
	row.Append(f.foot(row, []todo.FeedItem{it}, it.Title, it.Detail, "it"))
	return row
}

func feedIcon(source string) string {
	s := strings.ToLower(source)
	switch {
	case strings.Contains(s, "mail"):
		return "mail-unread-symbolic"
	case strings.Contains(s, "slack"), strings.Contains(s, "chat"), strings.Contains(s, "teams"), strings.Contains(s, "discord"):
		return "chat-message-new-symbolic"
	case strings.Contains(s, "jira"), strings.Contains(s, "linear"), strings.Contains(s, "github"), strings.Contains(s, "gitlab"):
		return "task-due-symbolic"
	case strings.Contains(s, "calendar"), strings.Contains(s, "meet"):
		return "x-office-calendar-symbolic"
	}
	return "dialog-information-symbolic"
}

// when is a time, short: 14:05 today, "Tue 14:05" this week, else "3 Dec".
func when(t time.Time) string {
	now := time.Now()
	switch {
	case t.IsZero():
		return ""
	case t.YearDay() == now.YearDay() && t.Year() == now.Year():
		return t.Format("15:04")
	case now.Sub(t) < 6*24*time.Hour:
		return t.Format("Mon 15:04")
	}
	return t.Format("2 Jan")
}

func cmpOr(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// optionsPopover says what the feed looks for: which sources of which Claude account, and what in
// chat and Jira, and with which account the work is done. Below, the sources it could read that need a login or aren't there.
func (f *feedView) optionsPopover() *gtk.Popover {
	pop := gtk.NewPopover()
	f.options = pop
	f.v.list.LookAtServers()
	f.fillOptions()
	pop.ConnectClosed(func() {
		if f.keepExtra != nil {
			f.keepExtra()
		}
		f.options = nil
	})
	return pop
}

// fillOptions (again, when the sources are known).
func (f *feedView) fillOptions() {
	v, pop := f.v, f.options
	o := v.list.FeedOptions()
	servers, looking := v.list.FeedServers()
	f.serversShown = fmt.Sprint(servers, looking)
	slices.SortStableFunc(servers, func(x, y todo.FeedServer) int {
		return cmp.Or(strings.Compare(x.Account, y.Account), strings.Compare(strings.ToLower(x.Label()), strings.ToLower(y.Label())))
	})
	box := vbox(3, "todo-feed-options")
	box.SetMarginTop(6)
	box.SetMarginBottom(6)
	box.SetMarginStart(6)
	box.SetMarginEnd(6)
	save := func() { v.later(func() { v.list.SetFeedOptions(o) }) }
	heading := func(text string) {
		l := label(text, "heading")
		l.SetXAlign(0)
		l.SetMarginTop(6)
		box.Append(l)
	}
	check := func(text, tip string, on bool, set func(bool), indent int) {
		b := gtk.NewCheckButtonWithLabel(text)
		b.SetActive(on)
		b.SetTooltipText(tip)
		b.SetMarginStart(indent)
		b.ConnectToggled(func() { set(b.Active()); save() })
		box.Append(b)
	}
	heading("Read new things in")
	accounts := v.list.FeedAccounts()
	kinds := map[string]bool{}
	var login []string
	for _, s := range servers {
		if !s.Connected() {
			name := s.Label()
			if len(accounts) > 1 {
				name += " (" + accountName(s.Account) + ")"
			}
			login = append(login, name)
		}
	}
	shown := ""
	for i, s := range servers {
		name := s.Label()
		if !s.Connected() {
			if !o.Chosen || !o.On(s.Account, s.Key) {
				continue
			}
			name += " (needs a login)" // chosen, so it can be turned off
		}
		if len(accounts) > 1 && (len(kinds) == 0 || s.Account != shown) {
			l := dimLine(accountLabel(accounts, s.Account))
			l.SetTooltipText("Read by a session of this account, and counts towards its usage")
			if i > 0 {
				l.SetMarginTop(4)
			}
			box.Append(l)
		}
		shown, kinds[s.Kind] = s.Account, true
		check(name, kindText(s.Kind), o.On(s.Account, s.Key), func(on bool) { o.Turn(s.Account, s.Key, on, servers) }, 0)
	}
	switch {
	case len(kinds) == 0 && looking:
		box.Append(dimLine("Looking at the MCP servers of your accounts…"))
	case len(kinds) == 0:
		box.Append(dimLine("No source is connected."))
	}
	if kinds["chat"] || kinds["jira"] {
		heading("What to look for there")
	}
	if kinds["chat"] {
		check("Direct messages", "Direct and group messages to you", o.SlackDMs, func(on bool) { o.SlackDMs = on }, 0)
		check("Mentions and thread replies", "Messages that mention you, and replies in your threads", o.SlackMentions, func(on bool) { o.SlackMentions = on }, 0)
	}
	if kinds["jira"] {
		check("Issues given to me", "", o.JiraAssigned, func(on bool) { o.JiraAssigned = on }, 0)
		check("Comments and changes on my issues", "Also where you are mentioned", o.JiraChanges, func(on bool) { o.JiraChanges = on }, 0)
	}
	if len(login) > 0 {
		heading("Need a login")
		slices.SortFunc(login, func(x, y string) int { return strings.Compare(strings.ToLower(x), strings.ToLower(y)) })
		l := dimLine(strings.Join(login, ", "))
		l.SetTooltipText("Log in with /mcp in a session, or in claude.ai's settings (Connectors)")
		box.Append(l)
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
		heading("Not connected")
		l := dimLine(strings.Join(missing, ", "))
		l.SetTooltipText("Connect one in claude.ai's settings (Connectors), or add its MCP server to Claude Code")
		box.Append(l)
	}
	if len(accounts) > 1 {
		heading("Account that does the work")
		labels, at := []string{"Same as its sessions"}, 0
		for i, a := range accounts {
			labels = append(labels, a.Label)
			if o.Worker != nil && *o.Worker == a.Name {
				at = i + 1
			}
		}
		drop := gtk.NewDropDownFromStrings(labels)
		drop.SetSelected(uint(at))
		drop.SetTooltipText("Updates To Do, sorts Inbox into topics, and checks tasks. What is in a source is read by the account it belongs to.")
		drop.NotifyProperty("selected", func() {
			o.Worker = nil
			if i := int(drop.Selected()); i > 0 && i <= len(accounts) {
				o.Worker = &accounts[i-1].Name
			}
			save()
		})
		box.Append(drop)
	}
	heading("When it looks")
	every, busy := f.v.list.FeedRhythm()
	when := "Every 15 minutes. At the hours of the week when new things usually come, every 5 or 10; it learns them as they come."
	if len(busy) > 0 {
		if len(busy) > 6 {
			busy = append(busy[:6], "…")
		}
		when = "Every 15 minutes; every 5 or 10 at the busy hours: " + strings.Join(busy, ", ") + "."
	}
	wl := dimLine(when)
	wl.SetWrap(true)
	wl.SetMaxWidthChars(40)
	wl.SetTooltipText(fmt.Sprintf("Now: every %d minutes", int(every.Minutes())))
	box.Append(wl)
	heading("Also, in your words")
	e := gtk.NewEntry()
	e.SetText(o.Extra)
	e.SetPlaceholderText("e.g. leave out bots; include #releases")
	e.SetWidthChars(34)
	f.keepExtra = func() {
		if t := strings.TrimSpace(e.Text()); t != o.Extra {
			o.Extra = t
			save()
		}
	}
	e.ConnectActivate(func() { f.keepExtra(); pop.Popdown() })
	box.Append(e)
	note := label("Changes count from the next look; ↻ looks now.", "dim-label", "caption")
	note.SetXAlign(0)
	note.SetMarginTop(4)
	box.Append(note)
	sw := gtk.NewScrolledWindow() // two accounts can have many
	sw.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	sw.SetPropagateNaturalHeight(true)
	sw.SetPropagateNaturalWidth(true)
	sw.SetMaxContentHeight(620)
	sw.SetChild(box)
	pop.SetChild(sw)
}

func accountName(account string) string { return cmp.Or(account, "Main") }

func accountLabel(accounts []todo.FeedAccount, account string) string {
	for _, a := range accounts {
		if a.Name == account {
			return a.Label
		}
	}
	return accountName(account)
}

func dimLine(text string) *gtk.Label {
	l := wrapped(text, "dim-label")
	l.SetXAlign(0)
	l.SetMaxWidthChars(40)
	return l
}

func kindText(kind string) string {
	return map[string]string{"mail": "mail", "chat": "chat", "jira": "issues", "calendar": "calendar", "meetings": "meeting notes and action items", "other": "other"}[kind]
}
