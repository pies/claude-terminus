package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/markdown"
	"claude-terminus/internal/todo"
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
	head         *gtk.Box // its title and buttons: in the New tool window's header
	title        *gtk.Label
	countBox     *gtk.Box
	refresh      *gtk.Button
	clearBox     *gtk.Box
	findBtn      *gtk.MenuButton
	findBox      *gtk.Box // the search field, or narrow, its button
	optionsBtn   *gtk.MenuButton
	find         *gtk.SearchEntry // what to look for in it; shown with the search button
	every        time.Duration    // how often it looks now, as of everyAt
	everyAt      time.Time
}

func (v *todoView) newFeed() *feedView {
	f := &feedView{Box: vbox(0, "todo-feed"), v: v, items: vbox(0, "todo-feed-items"), count: label("", "todo-feed-count"),
		status: label("", "todo-quiet", "todo-feed-status"), spinner: adw.NewSpinner()}
	head := hbox(8, "todo-feed-head")
	f.title = label("New", "heading", "tool-title")
	head.Append(f.title)
	f.count.SetVAlign(gtk.AlignCenter) // a small badge, not as tall as the bar
	f.count.SetTooltipText("New since you last looked. Click: mark them all seen")
	f.count.SetCursorFromName("pointer")
	seen := gtk.NewGestureClick()
	seen.ConnectReleased(func(int, float64, float64) { f.do(v.list.SeeFeed) })
	f.count.AddController(seen)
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
	f.find.SetPlaceholderText("Search")
	f.find.SetTooltipText("Search in New: titles, details, who and where from")
	f.find.SetObjectProperty("width-chars", 6)
	f.find.SetHExpand(true)
	f.find.SetVAlign(gtk.AlignCenter)
	f.findBox = hbox(0)
	f.findBox.SetHExpand(true)
	f.findBox.Append(f.find)
	findBtn := gtk.NewMenuButton()
	f.findBtn = findBtn
	findBtn.SetIconName("system-search-symbolic")
	findBtn.SetTooltipText("Search in New: titles, details, who and where from")
	findBtn.AddCSSClass("flat")
	findBtn.SetVAlign(gtk.AlignCenter)
	findBtn.SetVisible(false)
	findPop, popBox := gtk.NewPopover(), hbox(0)
	popBox.SetSizeRequest(240, -1)
	findPop.SetChild(popBox)
	findPop.ConnectShow(func() { idle(func() { f.find.GrabFocus() }) })
	findBtn.SetPopover(findPop)
	f.findBox.Append(findBtn)
	f.find.ConnectSearchChanged(func() {
		setClass(findBtn, "todo-shown", strings.TrimSpace(f.find.Text()) != "")
		f.update()
	})
	f.find.ConnectStopSearch(func() { f.find.SetText(""); findBtn.Popdown() })
	gap.SetHExpand(false) // the field takes the room; narrow, the gap does
	head.Append(f.findBox)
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
	narrow := adw.NewBreakpoint(adw.BreakpointConditionParse(fmt.Sprintf("max-width: %dpx", feedSearchField)))
	narrow.ConnectApply(func() {
		f.findBox.Remove(f.find)
		popBox.Append(f.find)
		findBtn.SetVisible(true)
		f.findBox.SetHExpand(false)
		gap.SetHExpand(true)
	})
	narrow.ConnectUnapply(func() {
		findBtn.Popdown()
		popBox.Remove(f.find)
		f.findBox.Prepend(f.find)
		findBtn.SetVisible(false)
		f.findBox.SetHExpand(true)
		gap.SetHExpand(false)
	})
	bin.AddBreakpoint(narrow)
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
	status := ""
	switch {
	case looking:
		status = "Looking…"
	case failed == todo.FeedNoSources:
		status = "No sources yet"
	case failed == todo.FeedAllOff:
		status = "All sources off"
	case failed != "":
		status = "Failed: " + failed
	case !at.IsZero():
		status = "Looked at " + at.Format("15:04")
	default:
		status = "Not looked yet"
	}
	f.status.SetText(status)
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
	f.status.SetTooltipText(cmpOr(tip, "Every 15 minutes or more often, a session (Haiku) reads the mail, chat and Jira connectors of the account, only reading."))
	if failed != "" {
		f.status.AddCSSClass("error")
	} else {
		f.status.RemoveCSSClass("error")
	}
	seenAt := list.FeedSeen()
	unseen := 0
	for _, it := range items {
		if it.Got.After(seenAt) {
			unseen++
		}
	}
	f.count.SetText(fmt.Sprint(unseen))
	f.count.SetVisible(unseen > 0)
	f.clear.SetVisible(len(items) > 0)

	if f.options != nil {
		if servers, looking := list.FeedServers(); fmt.Sprint(servers, looking) != f.serversShown {
			f.fillOptions()
		}
	}
	all := len(items)
	if terms := strings.Fields(strings.ToLower(f.find.Text())); len(terms) > 0 {
		var found []todo.FeedItem
		for _, it := range items {
			if matches(strings.Join([]string{it.Title, it.Detail, it.Who, it.Source}, " "), terms) {
				found = append(found, it)
			}
		}
		items = found
	}
	shown := fmt.Sprint(items, status, seenAt, all)
	if shown == f.shown {
		return
	}
	f.shown = shown
	for c := f.items.FirstChild(); c != nil; c = f.items.FirstChild() {
		f.items.Remove(c)
		takeApart(c)
	}
	if len(items) == 0 && status == "No sources yet" {
		f.items.Append(f.welcome())
		return
	}
	if len(items) == 0 && status == "All sources off" {
		l := wrapped("Every source is off. Turn one on in ⚙ to see what is new in it.", "dim-label")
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
	for _, it := range items {
		row := f.row(it)
		if it.Got.After(seenAt) {
			row.AddCSSClass("todo-feed-unseen")
		}
		f.items.Append(row)
	}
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
		"Connect your mail, Slack, Jira or calendar to Claude, and every 15 minutes (more often at your busy hours) a small session (Haiku) looks at them and lists here what needs you. It only reads.",
		"To connect: in claude.ai, Settings → Connectors, or /mcp in a session. Then ↻.",
		"Add a thing to your list with ＋, star it, or archive it. Hide this part with the 🔔 button at the top.",
	} {
		l := wrapped(t, "todo-more")
		l.SetXAlign(0)
		box.Append(l)
	}
	return box
}

// feedSearchField: up to this width New's search is a button, not a field.
const feedSearchField = 380

// headParts are what of its header the user may hide.
func (f *feedView) headParts() []toolPart {
	return []toolPart{{"name", "Name", f.title}, {"count", "Count", f.countBox}, {"refresh", "Look Now", f.refresh},
		{"clear", "Archive All", f.clearBox}, {"search", "Search", f.findBox}, {"options", "Options", f.optionsBtn}}
}

// do changes the feed, then shows it as it is now, not at the next tick.
func (f *feedView) do(change func()) {
	f.v.later(func() {
		change()
		f.update()
	})
}

func (f *feedView) row(it todo.FeedItem) *gtk.Box {
	v := f.v
	row := hbox(10, "todo-feed-row")
	icon := gtk.NewImageFromIconName(feedIcon(it.Source))
	icon.SetVAlign(gtk.AlignStart)
	icon.SetTooltipText(it.Source)
	icon.AddCSSClass("todo-feed-icon")
	row.Append(icon)
	texts := vbox(2)
	texts.SetHExpand(true)
	title := label(it.Title, "todo-feed-item")
	title.SetXAlign(0)
	title.SetWrap(true)
	title.SetWrapMode(pango.WrapWordChar)
	if it.Link != "" {
		title.SetMarkup(`<a href="` + markdown.Escape(it.Link) + `">` + markdown.Escape(it.Title) + `</a>`)
		title.ConnectActivateLink(func(uri string) bool { openLink(uri, v); return true })
		title.SetTooltipText(it.Link)
	}
	texts.Append(title)
	var meta []string
	if it.Who != "" {
		meta = append(meta, it.Who)
	}
	if it.Source != "" {
		meta = append(meta, it.Source)
	}
	meta = append(meta, when(it.At))
	m := label(strings.Join(meta, " · "), "todo-quiet")
	m.SetXAlign(0)
	m.SetEllipsize(pango.EllipsizeEnd)
	texts.Append(m)
	if it.Detail != "" {
		d := wrapped(it.Detail, "todo-more")
		d.SetXAlign(0)
		texts.Append(d)
	}
	row.Append(texts)
	starIcon, starTip := "non-starred-symbolic", "Star it: important (it stays on top, and Archive All leaves it)"
	if it.Star {
		starIcon, starTip = "starred-symbolic", "Starred: important. Click to unstar"
		row.AddCSSClass("todo-feed-starred")
	}
	star := iconButton(starIcon, starTip, func() { f.do(func() { v.list.StarFeed(it.Key, !it.Star) }) })
	star.AddCSSClass("flat")
	star.AddCSSClass("todo-feed-star")
	star.SetVAlign(gtk.AlignStart)
	row.Append(star)
	add := iconButton("ct-add-symbolic", "Add it to the list as a task", func() { row.SetVisible(false); f.do(func() { v.list.AddFeed(it) }) })
	add.AddCSSClass("flat")
	add.SetVAlign(gtk.AlignStart)
	row.Append(add)
	dismiss := iconButton("ct-archive-symbolic", "Archive: it goes from the list (nothing changes in its source)", func() { row.SetVisible(false); f.do(func() { v.list.DismissFeed(it.Key) }) })
	dismiss.AddCSSClass("flat")
	dismiss.AddCSSClass("todo-feed-archive")
	dismiss.SetVAlign(gtk.AlignStart)
	row.Append(dismiss)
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

// optionsPopover says what the feed looks for: which of the account's sources, and what in
// chat and Jira. Below, the sources it could read that need a login or aren't there.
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
		return strings.Compare(strings.ToLower(x.Label()), strings.ToLower(y.Label()))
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
	kinds := map[string]bool{}
	var login []todo.FeedServer
	for _, s := range servers {
		if s.Status != "connected" {
			login = append(login, s)
			continue
		}
		kinds[s.Kind] = true
		key := s.Key
		check(s.Label(), kindText(s.Kind), !slices.Contains(o.Off, key), func(on bool) {
			o.Off = slices.DeleteFunc(o.Off, func(k string) bool { return k == key })
			if !on {
				o.Off = append(o.Off, key)
			}
		}, 0)
		switch s.Kind {
		case "chat":
			if !kinds["chat-shown"] {
				kinds["chat-shown"] = true
				check("Direct messages", "Direct and group messages to you", o.SlackDMs, func(on bool) { o.SlackDMs = on }, 24)
				check("Mentions and thread replies", "Messages that mention you, and replies in your threads", o.SlackMentions, func(on bool) { o.SlackMentions = on }, 24)
			}
		case "jira":
			if !kinds["jira-shown"] {
				kinds["jira-shown"] = true
				check("Issues given to me", "", o.JiraAssigned, func(on bool) { o.JiraAssigned = on }, 24)
				check("Comments and changes on my issues", "Also where you are mentioned", o.JiraChanges, func(on bool) { o.JiraChanges = on }, 24)
			}
		}
	}
	switch {
	case len(servers) == 0 && looking:
		box.Append(dimLine("Looking at the account's MCP servers…"))
	case len(kinds) == 0:
		box.Append(dimLine("No source is connected."))
	}
	if len(login) > 0 {
		heading("Need a login")
		var names []string
		for _, s := range login {
			names = append(names, s.Label())
		}
		slices.SortFunc(names, func(x, y string) int { return strings.Compare(strings.ToLower(x), strings.ToLower(y)) })
		l := dimLine(strings.Join(names, ", "))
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
	pop.SetChild(box)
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
