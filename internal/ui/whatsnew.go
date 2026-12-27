package ui

import (
	"strconv"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// Changelog is CHANGELOG.md, built into the app (main sets it). Its first "## 1.2.3" heading
// is this version.
var Changelog string

type release struct{ version, notes string }

// releases are the changelog's versions, newest first.
func releases() []release {
	var out []release
	for _, part := range strings.Split("\n"+Changelog, "\n## ")[1:] {
		head, body, _ := strings.Cut(part, "\n")
		if v := strings.TrimSpace(head); semver(v) != nil {
			out = append(out, release{v, strings.TrimSpace(body)})
		}
	}
	return out
}

// AppVersion is this build's version, such as 1.1.1; "" if the changelog has none.
func AppVersion() string {
	if r := releases(); len(r) > 0 {
		return r[0].version
	}
	return ""
}

func semver(v string) []int {
	var n []int
	for _, p := range strings.Split(v, ".") {
		i, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		n = append(n, i)
	}
	return n
}

// newer says whether version a comes after b.
func newer(a, b string) bool {
	x, y := semver(a), semver(b)
	for i := range max(len(x), len(y)) {
		var p, q int
		if i < len(x) {
			p = x[i]
		}
		if i < len(y) {
			q = y[i]
		}
		if p != q {
			return p > q
		}
	}
	return false
}

// offerWhatsNew says, at the first start of a new version, what it brings, with a button for
// the notes. A first start ever says nothing: everything is new then.
func (a *App) offerWhatsNew(w *Window) {
	now := AppVersion()
	if now == "" || now == a.seen {
		return
	}
	before := a.seen
	a.seen = now
	a.Save()
	if before == "" && !a.checked { // the app's very first start
		return
	}
	t := adw.NewToast("Claude Terminus " + now + " is here")
	t.SetButtonLabel("What's New")
	t.SetTimeout(15)
	t.ConnectButtonClicked(func() { a.showWhatsNew(before) })
	w.toasts.AddToast(t)
}

// note is one of a version's notes: a heading, an item with a title and more about it, or text.
type note struct{ heading, title, text string }

// notesIn reads "### Heading", "- **Title.** More about it." and plain lines.
func notesIn(text string) (out []note) {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if h, ok := strings.CutPrefix(line, "### "); ok {
			out = append(out, note{heading: h})
		} else if item, ok := strings.CutPrefix(line, "- **"); ok {
			title, more, _ := strings.Cut(item, "**")
			out = append(out, note{title: strings.TrimSuffix(title, "."), text: strings.TrimSpace(more)})
		} else if line != "" {
			out = append(out, note{text: line})
		}
	}
	return out
}

func (n note) widget() gtk.Widgetter {
	if n.heading != "" {
		h := label(n.heading, "heading", "accent")
		h.SetXAlign(0)
		h.SetMarginTop(14)
		return h
	}
	box := vbox(1)
	if n.title != "" {
		t := wrapped(n.title, "heading")
		t.SetXAlign(0)
		box.Append(t)
	}
	if n.text != "" {
		more := markdownBox(n.text, "")
		if n.title != "" {
			more.SetOpacity(0.8)
		}
		box.Append(more)
	}
	return box
}

// showWhatsNew shows the notes of the versions after since (all of them if since is "").
func (a *App) showWhatsNew(since string) {
	w := a.active()
	if w == nil {
		return
	}
	box := vbox(8)
	box.SetMarginTop(6)
	box.SetMarginBottom(24)
	box.SetMarginStart(24)
	box.SetMarginEnd(24)
	all := releases()
	for i, r := range all {
		if since != "" && !newer(r.version, since) && i > 0 {
			all = all[:i]
			break
		}
	}
	// The first notes at once, the rest below them soon after: a long text takes GTK a second.
	var parts []func() gtk.Widgetter
	for i, r := range all {
		parts = append(parts, func() gtk.Widgetter {
			head := label(r.version, "title-2")
			head.SetXAlign(0)
			if i > 0 {
				head.SetMarginTop(12)
			}
			return head
		})
		for _, n := range notesIn(r.notes) {
			parts = append(parts, n.widget)
		}
	}
	closed := false
	add := func(n int) {
		for _, p := range parts[:min(n, len(parts))] {
			box.Append(p())
		}
		parts = parts[min(n, len(parts)):]
	}
	add(14) // more than show
	after(80, func() bool {
		if !closed {
			add(8)
		}
		return !closed && len(parts) > 0
	})
	scroll := gtk.NewScrolledWindow()
	scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	scroll.SetPropagateNaturalHeight(true)
	scroll.SetChild(box)
	view := adw.NewToolbarView()
	view.AddTopBar(adw.NewHeaderBar())
	view.SetContent(scroll)
	d := adw.NewDialog()
	d.SetTitle("What's New")
	d.SetContentWidth(640)
	d.SetContentHeight(560)
	d.SetChild(view)
	d.ConnectClosed(func() { closed = true; w.refocus() })
	d.Present(w)
	scroll.SetFocusable(true) // or the first notes get the focus, which selects them all
	d.SetFocus(scroll)
}
