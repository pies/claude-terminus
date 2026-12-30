package ui

import (
	"fmt"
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
	v          *todoView
	items      *gtk.Box
	count      *gtk.Label
	status     *gtk.Label
	spinner    *adw.Spinner
	clear      *gtk.Button
	shown      string
	head       *gtk.Box // its title and buttons: in the Inbox tool window's header
	title      *gtk.Label
	countBox   *gtk.Box
	refresh    *gtk.Button
	clearBox   *gtk.Box
	findSw     *searchSwitch // the search field, or narrow, its button
	optionsBtn *gtk.Button
	find       *gtk.SearchEntry // what to look for in it; shown with the search button
	every      time.Duration    // how often it looks now, as of everyAt
	everyAt    time.Time
	open       map[string]bool // topics and parts of them that the user opened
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
	settings := iconButton("emblem-system-symbolic", "Choose sources, and what to look for in them", theApp.showInboxPreferences)
	settings.AddCSSClass("flat")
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
		l := wrapped("Nothing is chosen to read. Choose which mail, chat and other sources this Inbox reads.", "dim-label")
		l.SetMarginTop(12)
		l.SetMarginBottom(12)
		f.items.Append(l)
		b := f.chooseButton()
		b.SetMarginStart(16) // as the text
		f.items.Append(b)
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
		"To connect: in claude.ai, Settings → Connectors, or /mcp in a session. Then choose it here, and ↻.",
		"Click a topic for what is in it. Add it to your list with ＋, star it, or archive it. Its icon at the edge of the window hides it.",
	} {
		l := wrapped(t, "todo-more")
		l.SetXAlign(0)
		box.Append(l)
	}
	box.Append(f.chooseButton())
	return box
}

func (f *feedView) chooseButton() *gtk.Button {
	b := gtk.NewButtonWithLabel("Choose Sources…")
	b.SetHAlign(gtk.AlignStart)
	b.ConnectClicked(theApp.showInboxPreferences)
	return b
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
