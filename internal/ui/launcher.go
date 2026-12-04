package ui

import (
	"context"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/claude"
)

const (
	indexed = 3000 // sessions looked at
	listed  = 150  // and shown at once
)

// matchScore says how well a session fits the words searched for; 0 if one is nowhere in it.
// A whole word counts more than the start of one, and that more than its middle.
func matchScore(i *claude.SessionInfo, query string) int {
	query = strings.ToLower(strings.TrimSpace(query))
	title := strings.ToLower(i.DisplayTitle())
	fields := []struct {
		text   string
		weight int
	}{{title, 10}, {strings.ToLower(claude.Base(i.Cwd)), 6}, {strings.ToLower(i.Cwd), 3}, {strings.ToLower(i.Prompt), 2}, {i.ID, 1}}
	total := 0
	terms := strings.Fields(query)
	for _, t := range terms {
		best := 0
		for _, f := range fields {
			best = max(best, f.weight*wordMatch(f.text, t))
		}
		if best == 0 {
			return 0
		}
		total += best
	}
	if len(terms) > 1 && strings.Contains(title, query) {
		total += 15
	}
	return total
}

func wordMatch(text, term string) int {
	best := 0
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	for at := 0; ; {
		i := strings.Index(text[at:], term)
		if i < 0 {
			return best
		}
		i += at
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		after, _ := utf8.DecodeRuneInString(text[i+len(term):])
		switch {
		case word(before):
			best = max(best, 1)
		case word(after):
			best = max(best, 2)
		default:
			return 3
		}
		_, n := utf8.DecodeRuneInString(text[i:])
		at = i + n
	}
}

// accountDropDown chooses a Claude account; nil if there is only one.
func accountDropDown(account string, chosen func(name string)) *gtk.DropDown {
	names := append([]string{""}, claude.Accounts()...)
	if len(names) == 1 {
		return nil
	}
	var labels []string
	for _, n := range names {
		labels = append(labels, claude.AccountLabel(n))
	}
	drop := gtk.NewDropDownFromStrings(labels)
	drop.SetTooltipText("The Claude account to use")
	drop.SetSelected(uint(max(0, slices.Index(names, account))))
	drop.NotifyProperty("selected", func() { chosen(names[drop.Selected()]) })
	return drop
}

// launch asks for a new session's folder or an earlier session, and opens it in its place.
func (w *Window) launch(title string, place placer) {
	d := adw.NewDialog()
	d.SetTitle(title)
	d.SetContentWidth(1000)
	d.SetContentHeight(640)
	search := gtk.NewSearchEntry()
	search.SetPlaceholderText("Search sessions")
	search.SetHExpand(true)
	search.SetKeyCaptureWidget(d)
	list := gtk.NewListBox()
	list.SetSelectionMode(gtk.SelectionBrowse)
	list.AddCSSClass("launcher-list")

	// The account: the project's, the current tab's, or the one chosen last.
	account := w.Account()
	if c := w.current(); c != nil && w.project == nil {
		account = c.Account
	}
	bar := hbox(6)
	bar.SetMarginStart(12)
	bar.SetMarginEnd(12)
	bar.SetMarginBottom(6)
	bar.Append(search)
	if drop := accountDropDown(account, func(name string) {
		account = name
		if w.project == nil {
			w.app.account = account
			w.app.Save()
		}
	}); drop != nil {
		bar.Append(drop)
	}

	var runs []func() // by row
	add := func(child gtk.Widgetter, run func()) {
		r := gtk.NewListBoxRow()
		r.SetChild(child)
		list.Append(r)
		runs = append(runs, run)
	}
	heading := func(text string) {
		r := row(label(text, "heading", "launcher-heading"))
		list.Append(r)
		runs = append(runs, nil)
	}
	column := func(text string, width int, mode pango.EllipsizeMode) *gtk.Label {
		l := label(text, "dim-label")
		l.SetEllipsize(mode)
		l.SetSizeRequest(width, -1)
		l.SetTooltipText(text)
		return l
	}
	line := func(icon, name, folder, when string) *gtk.Box {
		b := hbox(16)
		b.SetMarginTop(8)
		b.SetMarginBottom(8)
		b.SetMarginStart(12)
		b.SetMarginEnd(12)
		if icon != "" {
			b.Append(gtk.NewImageFromIconName(icon))
		}
		n := label(name)
		n.SetEllipsize(pango.EllipsizeEnd)
		n.SetHExpand(true)
		n.SetTooltipText(name)
		b.Append(n)
		b.Append(column(folder, 320, pango.EllipsizeStart))
		t := column(when, 90, pango.EllipsizeNone)
		t.SetXAlign(1)
		b.Append(t)
		return b
	}

	var sessions []*claude.SessionInfo
	loading := true
	fill := func() {
		list.RemoveAll()
		runs = nil
		query := strings.TrimSpace(search.Text())
		if query == "" {
			heading("Start a new session")
			in := func(cwd, name string) {
				add(line("tab-new-symbolic", name, claude.ShortPath(cwd), ""), func() { w.openNew(cwd, account, "", place) })
			}
			from := w.projectFolder()
			if from != "" {
				in(from, "In the project folder")
			}
			if c := w.current(); c != nil && c.S.Cwd != from && claude.IsDir(c.S.Cwd) {
				from = c.S.Cwd
				in(from, "In this tab's folder")
			}
			if from == "" {
				from = claude.Home
				in(from, "In the home folder")
			}
			add(line("folder-open-symbolic", "In another folder…", "", ""), func() {
				w.pickFolder("Start a Claude session in…", from, func(path string) { w.openNew(path, account, "", place) })
			})
		}
		type hit struct {
			i     *claude.SessionInfo
			score int
		}
		var hits []hit
		for _, i := range sessions {
			// A project lists its own sessions. The others are found by searching, after its own
			// among equals.
			score, own := 1, w.project.Has(i.ID, i.Cwd)
			if query != "" {
				score = 2 * matchScore(i, query)
				if own && score > 0 {
					score++
				}
			} else if !own {
				continue
			}
			if score > 0 {
				hits = append(hits, hit{i, score})
			}
		}
		slices.SortStableFunc(hits, func(a, b hit) int { return b.score - a.score })
		switch {
		case loading:
			heading("Looking for sessions…")
		case len(hits) == 0:
			if query == "" && len(sessions) > 0 {
				heading("No earlier sessions in this project. Search to find the others.")
			} else {
				heading("No sessions found")
			}
		default:
			heading("Open an earlier session")
		}
		for _, h := range hits[:min(listed, len(hits))] {
			add(line("", h.i.DisplayTitle(), claude.ShortPath(h.i.Cwd), claude.Ago(h.i.Time)),
				func() { w.openSession(h.i, account, "", place) })
		}
		for i, run := range runs {
			if run != nil {
				list.SelectRow(list.RowAtIndex(i))
				break
			}
		}
	}
	activate := func(r *gtk.ListBoxRow) {
		if r == nil || r.Index() >= len(runs) || runs[r.Index()] == nil {
			return
		}
		run := runs[r.Index()]
		d.Close()
		run()
	}
	list.ConnectRowActivated(activate)
	search.ConnectSearchChanged(fill)
	search.ConnectActivate(func() { activate(list.SelectedRow()) })
	search.ConnectStopSearch(func() { d.Close() })
	keys := gtk.NewEventControllerKey()
	keys.SetPropagationPhase(gtk.PhaseCapture)
	keys.ConnectKeyPressed(func(key, _ uint, _ gdk.ModifierType) bool {
		step := map[uint]int{gdk.KEY_Down: 1, gdk.KEY_Up: -1}[key]
		if r := list.SelectedRow(); step != 0 && r != nil {
			for i := r.Index() + step; i >= 0 && i < len(runs); i += step {
				if runs[i] != nil {
					next := list.RowAtIndex(i)
					list.SelectRow(next)
					next.GrabFocus() // scrolls to it
					search.GrabFocus()
					search.SetPosition(-1)
					break
				}
			}
			return true
		}
		return false
	})
	search.AddController(keys)

	clamp := adw.NewClamp()
	clamp.SetMaximumSize(1100)
	clamp.SetChild(list)
	clamp.SetMarginStart(12)
	clamp.SetMarginEnd(12)
	clamp.SetMarginBottom(12)
	scroll := gtk.NewScrolledWindow()
	scroll.SetChild(clamp)
	scroll.SetVExpand(true)
	scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	content := adw.NewToolbarView()
	content.AddTopBar(adw.NewHeaderBar())
	content.AddTopBar(bar)
	content.SetContent(scroll)
	d.SetChild(content)
	d.SetFocus(search)
	fill()
	d.Present(w)

	open := w.app.openIDs()
	go func() {
		all := claude.SessionIndex(indexed)
		all = slices.DeleteFunc(all, func(i *claude.SessionInfo) bool { return slices.Contains(open, i.ID) })
		glib.IdleAdd(func() { sessions, loading = all, false; fill() })
	}()
}

func (w *Window) pickFolder(title, from string, picked func(path string)) {
	d := gtk.NewFileDialog()
	d.SetTitle(title)
	if from == "" {
		from = claude.Home
	}
	d.SetInitialFolder(gio.NewFileForPath(from))
	d.SelectFolder(context.Background(), &w.ApplicationWindow.Window, func(res gio.AsyncResulter) {
		if f, err := d.SelectFolderFinish(res); err == nil && f != nil && f.Path() != "" {
			picked(f.Path())
		}
	})
}
