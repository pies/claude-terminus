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

// showWhatsNew shows the notes of the versions after since (all of them if since is "").
func (a *App) showWhatsNew(since string) {
	w := a.active()
	if w == nil {
		return
	}
	box := vbox(12)
	box.SetMarginTop(6)
	box.SetMarginBottom(24)
	box.SetMarginStart(24)
	box.SetMarginEnd(24)
	for i, r := range releases() {
		if since != "" && !newer(r.version, since) && i > 0 {
			break
		}
		head := label(r.version, "title-2")
		head.SetXAlign(0)
		if i > 0 {
			head.SetMarginTop(12)
		}
		box.Append(head)
		box.Append(markdownBox(r.notes, ""))
	}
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
	d.ConnectClosed(w.refocus)
	d.Present(w)
	scroll.SetFocusable(true) // or the first notes get the focus, which selects them all
	d.SetFocus(scroll)
}
