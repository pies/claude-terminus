package ui

import (
	"fmt"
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
	v       *todoView
	items   *gtk.Box
	count   *gtk.Label
	status  *gtk.Label
	spinner *adw.Spinner
	clear   *gtk.Button
	shown   string
}

func (v *todoView) newFeed() *feedView {
	f := &feedView{Box: vbox(0, "todo-feed"), v: v, items: vbox(0, "todo-feed-items"), count: label("", "todo-feed-count"),
		status: label("", "todo-quiet", "todo-feed-status"), spinner: adw.NewSpinner()}
	head := hbox(8, "todo-feed-head")
	title := label("New", "todo-feed-title")
	head.Append(title)
	head.Append(f.count)
	f.status.SetEllipsize(pango.EllipsizeEnd)
	f.status.SetHExpand(true)
	f.status.SetXAlign(1)
	head.Append(f.status)
	head.Append(f.spinner)
	refresh := iconButton("view-refresh-symbolic", "Look for new things now (mail, chat, Jira and the like)", func() {
		v.later(v.list.LookAtFeed)
	})
	refresh.AddCSSClass("flat")
	head.Append(refresh)
	f.clear = iconButton("edit-clear-all-symbolic", "Archive all but the starred", func() { v.later(func() { v.list.DismissFeed("") }) })
	f.clear.AddCSSClass("flat")
	head.Append(f.clear)
	settings := gtk.NewMenuButton()
	settings.SetIconName("emblem-system-symbolic")
	settings.SetTooltipText("What to show")
	settings.AddCSSClass("flat")
	settings.SetCreatePopupFunc(func(b *gtk.MenuButton) { b.SetPopover(f.optionsPopover()) })
	head.Append(settings)
	f.Append(head)
	scroll := gtk.NewScrolledWindow()
	scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	scroll.SetVExpand(true)
	scroll.SetChild(f.items)
	f.Append(scroll)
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
	case failed != "":
		status = "Failed: " + failed
	case !at.IsZero():
		status = "Looked at " + at.Format("15:04")
	default:
		status = "Not looked yet"
	}
	f.status.SetText(status)
	tip := failed
	if len(sources) > 0 {
		tip = strings.TrimSpace("Reads " + strings.Join(sources, ", ") + " every 15 minutes, only reading.\n" + failed)
	}
	f.status.SetTooltipText(cmpOr(tip, "Every 15 minutes, a session (Haiku) reads the mail, chat and Jira connectors of the account, only reading."))
	if failed != "" {
		f.status.AddCSSClass("error")
	} else {
		f.status.RemoveCSSClass("error")
	}
	f.count.SetText("")
	if len(items) > 0 {
		f.count.SetText(fmt.Sprint(len(items)))
	}
	f.clear.SetVisible(len(items) > 0)

	shown := fmt.Sprint(items)
	if shown == f.shown {
		return
	}
	f.shown = shown
	for c := f.items.FirstChild(); c != nil; c = f.items.FirstChild() {
		f.items.Remove(c)
		takeApart(c)
	}
	if len(items) == 0 {
		l := label("Nothing new", "dim-label")
		l.SetMarginTop(12)
		l.SetMarginBottom(12)
		f.items.Append(l)
		return
	}
	for _, it := range items {
		f.items.Append(f.row(it))
	}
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
	star := iconButton(starIcon, starTip, func() { v.later(func() { v.list.StarFeed(it.Key, !it.Star) }) })
	star.AddCSSClass("flat")
	star.AddCSSClass("todo-feed-star")
	star.SetVAlign(gtk.AlignStart)
	row.Append(star)
	add := iconButton("ct-add-symbolic", "Add it to the list as a task", func() { v.later(func() { v.list.AddFeed(it) }) })
	add.AddCSSClass("flat")
	add.SetVAlign(gtk.AlignStart)
	row.Append(add)
	dismiss := iconButton("ct-archive-symbolic", "Archive: it goes from the list (nothing changes in its source)", func() { v.later(func() { v.list.DismissFeed(it.Key) }) })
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

// optionsPopover says what the feed looks for. A change counts from the next look (↻: now).
func (f *feedView) optionsPopover() *gtk.Popover {
	v := f.v
	o := v.list.FeedOptions()
	pop, box := gtk.NewPopover(), vbox(4, "todo-feed-options")
	box.SetMarginTop(6)
	box.SetMarginBottom(6)
	box.SetMarginStart(6)
	box.SetMarginEnd(6)
	heading := label("Show what is new in", "heading")
	heading.SetXAlign(0)
	box.Append(heading)
	save := func() { v.later(func() { v.list.SetFeedOptions(o) }) }
	check := func(text, tip string, on *bool) {
		b := gtk.NewCheckButtonWithLabel(text)
		b.SetActive(*on)
		b.SetTooltipText(tip)
		b.ConnectToggled(func() { *on = b.Active(); save() })
		box.Append(b)
	}
	check("Mail", "Mail from people, or that needs you; not newsletters or automatic notices", &o.Mail)
	check("Slack: direct messages", "Direct and group messages to you", &o.SlackDMs)
	check("Slack: mentions and thread replies", "Messages in channels that mention you, and replies in your threads", &o.SlackMentions)
	check("Jira: issues given to me", "", &o.JiraAssigned)
	check("Jira: comments and changes on my issues", "Also where you are mentioned", &o.JiraChanges)
	check("Calendar: invitations and changes", "", &o.Calendar)
	check("Other sources", "Any other connected source (Sentry, Linear, …), the same way", &o.Other)
	extra := label("Also (in your words)", "dim-label")
	extra.SetXAlign(0)
	extra.SetMarginTop(6)
	box.Append(extra)
	e := gtk.NewEntry()
	e.SetText(o.Extra)
	e.SetPlaceholderText("e.g. leave out bots; include #releases")
	e.SetWidthChars(34)
	keep := func() {
		if t := strings.TrimSpace(e.Text()); t != o.Extra {
			o.Extra = t
			save()
		}
	}
	e.ConnectActivate(func() { keep(); pop.Popdown() })
	pop.ConnectClosed(keep)
	box.Append(e)
	note := label("Changes count from the next look; ↻ looks now.", "dim-label", "caption")
	note.SetXAlign(0)
	note.SetMarginTop(4)
	box.Append(note)
	pop.SetChild(box)
	return pop
}
