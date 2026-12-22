package ui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/todo"
)

// New as something to catch up from: a card for each topic says what happened in it. A click
// opens it: its parts, where things that say the same are one line, which opens too.

type feedCard struct {
	todo.FeedTopic
	items []todo.FeedItem
	parts []feedPart
}

type feedPart struct {
	title string // "" for a thing on its own
	items []todo.FeedItem
}

// feedCards are the topics of these things, in their order (the starred, then the newest
// first), and the things that aren't sorted.
func feedCards(items []todo.FeedItem, topics map[string]todo.FeedTopic) (cards []*feedCard, loose []todo.FeedItem) {
	by := map[string]*feedCard{}
	for _, it := range items {
		tp, ok := topics[it.Topic]
		if !ok {
			loose = append(loose, it)
			continue
		}
		c := by[it.Topic]
		if c == nil {
			c = &feedCard{FeedTopic: tp}
			by[it.Topic] = c
			cards = append(cards, c)
		}
		c.items = append(c.items, it)
		i := -1
		if it.Part != "" {
			i = slices.IndexFunc(c.parts, func(p feedPart) bool { return p.title == it.Part })
		}
		if i < 0 {
			c.parts = append(c.parts, feedPart{title: it.Part})
			i = len(c.parts) - 1
		}
		c.parts[i].items = append(c.parts[i].items, it)
	}
	return cards, loose
}

// feedMeta is who and where things are from, and when the newest came.
func feedMeta(items []todo.FeedItem) string {
	var who, from []string
	newest := items[0].At
	for _, it := range items {
		if it.Who != "" && !slices.Contains(who, it.Who) {
			who = append(who, it.Who)
		}
		if it.Source != "" && !slices.Contains(from, it.Source) {
			from = append(from, it.Source)
		}
		if it.At.After(newest) {
			newest = it.At
		}
	}
	if len(who) > 2 {
		who = append(who[:2], "…")
	}
	var out []string
	for _, s := range []string{strings.Join(who, ", "), strings.Join(from, ", "), when(newest)} {
		if s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, " · ")
}

// fillTopics shows the cards, what needs the user first.
func (f *feedView) fillTopics(items []todo.FeedItem, topics map[string]todo.FeedTopic) {
	cards, loose := feedCards(items, topics)
	section := func(title string) {
		if len(cards) > 0 { // else it is a plain list: nothing was sorted yet
			f.items.Append(label(title, "todo-feed-section"))
		}
	}
	if len(loose) > 0 {
		section("Just in")
		for _, it := range loose {
			f.items.Append(f.itemRow(it))
		}
	}
	for _, needs := range []bool{true, false} {
		first := true
		for _, c := range cards {
			if c.Needs != needs {
				continue
			}
			if first {
				section(map[bool]string{true: "Needs you", false: "Good to know"}[needs])
				first = false
			}
			f.items.Append(f.card(c))
		}
	}
}

func (f *feedView) isOpen(key string) bool { return f.open[key] || f.find.Text() != "" }

// fold is an arrow that opens and closes something.
func (f *feedView) fold(key string) *gtk.Image {
	icon := "pan-end-symbolic"
	if f.isOpen(key) {
		icon = "pan-down-symbolic"
	}
	arrow := gtk.NewImageFromIconName(icon)
	arrow.SetVAlign(gtk.AlignStart)
	arrow.AddCSSClass("todo-feed-arrow")
	return arrow
}

// opens makes a click on a widget open or close something.
func (f *feedView) opens(w *gtk.Box, key string) {
	w.SetCursorFromName("pointer")
	click := gtk.NewGestureClick()
	click.ConnectReleased(func(int, float64, float64) {
		f.v.later(func() {
			f.open[key] = !f.open[key]
			f.update()
		})
	})
	w.AddController(click)
}

func (f *feedView) card(c *feedCard) *gtk.Box {
	card := vbox(0, "todo-feed-card")
	head := vbox(2, "todo-feed-card-head")
	what := hbox(6)
	what.Append(f.fold(c.Name))
	texts := vbox(2)
	texts.SetHExpand(true)
	top := hbox(6)
	title := wrapped(c.Name, "todo-feed-item")
	title.SetHExpand(true)
	top.Append(title)
	if n := unseenCount(c.items, f.v.list.FeedSeen()); n > 0 {
		head.AddCSSClass("todo-feed-unseen")
		badge := label(fmt.Sprint(n), "todo-feed-count")
		badge.SetVAlign(gtk.AlignStart)
		badge.SetTooltipText(plural(n, "new thing"))
		top.Append(badge)
	}
	texts.Append(top)
	if c.Summary != "" {
		texts.Append(wrapped(c.Summary, "todo-feed-summary"))
	}
	what.Append(texts)
	f.opens(what, c.Name)
	head.Append(what)
	head.Append(f.foot(card, c.items, c.Name, c.Summary, "this topic"))
	card.Append(head)
	if f.isOpen(c.Name) {
		in := vbox(0, "todo-feed-parts")
		for _, p := range c.parts {
			if len(p.items) == 1 {
				in.Append(f.itemRow(p.items[0]))
			} else {
				in.Append(f.part(c, p))
			}
		}
		card.Append(in)
	}
	return card
}

// part is a line for things that say the same.
func (f *feedView) part(c *feedCard, p feedPart) *gtk.Box {
	key := c.Name + "\x00" + p.title
	part := vbox(0, "todo-feed-part")
	head := vbox(2)
	what := hbox(6)
	what.Append(f.fold(key))
	title := wrapped(p.title, "todo-feed-item")
	title.SetHExpand(true)
	what.Append(title)
	times := label(fmt.Sprintf("×%d", len(p.items)), "todo-quiet")
	times.SetVAlign(gtk.AlignStart)
	what.Append(times)
	f.opens(what, key)
	head.Append(what)
	head.Append(f.foot(part, p.items, p.title, p.items[0].Detail, "these"))
	setClass(head, "todo-feed-unseen", unseenCount(p.items, f.v.list.FeedSeen()) > 0)
	part.Append(head)
	if f.isOpen(key) {
		in := vbox(0, "todo-feed-parts")
		for _, it := range p.items {
			in.Append(f.itemRow(it))
		}
		part.Append(in)
	}
	return part
}

// foot is the line under a topic or a part: from whom and when, and what can be done with all
// of it. whole is what goes from the list when that is done.
func (f *feedView) foot(whole *gtk.Box, items []todo.FeedItem, title, detail, these string) *gtk.Box {
	v := f.v
	foot := hbox(2, "todo-feed-foot")
	meta := label(feedMeta(items), "todo-quiet")
	meta.SetEllipsize(pango.EllipsizeEnd)
	meta.SetHExpand(true)
	meta.SetTooltipText(meta.Text())
	foot.Append(meta)
	var keys, links []string
	starred := false
	for _, it := range items {
		keys = append(keys, it.Key)
		starred = starred || it.Star
		if !slices.Contains(links, it.Link) {
			links = append(links, it.Link)
		}
	}
	button := func(icon, tip, css string, do func()) {
		b := iconButton(icon, tip, do)
		b.AddCSSClass("todo-feed-act")
		b.AddCSSClass(css)
		foot.Append(b)
	}
	if len(links) == 1 && links[0] != "" { // the same for all of them
		button("adw-external-link-symbolic", links[0], "todo-feed-open", func() { openLink(links[0], v) })
	}
	icon, tip := "non-starred-symbolic", "Star "+these+": on top, and Archive All leaves it"
	if starred {
		icon, tip = "starred-symbolic", "Unstar "+these
		foot.AddCSSClass("todo-feed-starred-foot")
	}
	button(icon, tip, "todo-feed-star", func() { f.do(func() { v.list.StarFeed(!starred, keys...) }) })
	button("ct-add-symbolic", "Add "+these+" to the list as one task", "todo-feed-add", func() {
		whole.SetVisible(false)
		f.do(func() { v.list.AddFeedAll(title, detail, items) })
	})
	button("ct-archive-symbolic", "Archive "+these+" (nothing changes in the sources)", "todo-feed-archive", func() {
		whole.SetVisible(false)
		f.do(func() { v.list.DismissFeed(keys...) })
	})
	return foot
}
