package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/claude"
)

const (
	indexed = 3000 // sessions looked at
	listed  = 150  // and shown at once
)

// field is a text that is searched, and how much a word found in it counts.
type field struct {
	text   string
	weight int
}

func sessionFields(i *claude.SessionInfo) []field {
	return []field{{i.DisplayTitle(), 10}, {claude.Base(i.Cwd), 6}, {i.Cwd, 3}, {i.Prompt, 2}, {i.ID, 1}}
}

// matchScore says how well a session fits the words searched for; 0 if one is nowhere in it.
func matchScore(i *claude.SessionInfo, query string) int {
	return matchFields(query, i.DisplayTitle(), sessionFields(i))
}

// matchFields adds up the best place of each word; 0 if one is in no field. A whole word counts
// more than the start of one, and that more than its middle.
func matchFields(query, title string, fields []field) int {
	query = strings.ToLower(strings.TrimSpace(query))
	total := 0
	terms := strings.Fields(query)
	for _, t := range terms {
		best := 0
		for _, f := range fields {
			best = max(best, f.weight*wordMatch(strings.ToLower(f.text), t))
		}
		if best == 0 {
			return 0
		}
		total += best
	}
	if len(terms) > 1 && strings.Contains(strings.ToLower(title), query) {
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

// launcher is the window that asks what to open: a new session, an open tab or an earlier session.
type launcher struct {
	*listDialog
	w        *Window
	place    placer // where a session opens
	account  string
	tabs     []openTab
	sessions []*claude.SessionInfo // the earlier ones, without those in tabs
	inTabs   int                   // how many were left out
	loading  bool
	infos    map[int]*claude.SessionInfo // the sessions by row

	all      bool                              // of this computer and the others
	where    map[*claude.SessionInfo]*computer // all: those of the others
	loads    int                               // all: how often they were asked
	silent   []string                          // all: the computers that gave no answer
	on       *computer                         // whose sessions these are; nil: this one's
	home     string                            // the home folder there
	problem  string                            // why they are not known
	accounts *gtk.DropDown
	theirs   *gtk.DropDown // the accounts of on, if it has more than one
}

// launch asks for a new session's folder or an earlier session, and opens it in its place.
// withTabs: it also finds the open tabs, and goes to them.
func (w *Window) launch(title string, place placer, withTabs bool) {
	hint := "Search sessions"
	if withTabs {
		hint = "Search open tabs and sessions"
	}
	l := &launcher{listDialog: newListDialog(title, hint, 1000, 640), w: w, place: place, account: w.Account(), loading: true}
	// The account: the project's, the current tab's, or the one chosen last.
	if c := w.current(); c != nil && w.project == nil {
		l.account = c.Account
	}
	l.chooseComputer()
	l.accounts = w.app.accountDropDown(l.account, func(name string) {
		l.account = name
		if w.project == nil {
			w.app.account = name
			w.app.Save()
		}
	})
	l.bar.Append(l.accounts)
	if withTabs {
		l.tabs = w.openTabs()
	}
	l.onSearch(l.fill)
	l.Present(w)

	l.loadHere()
}

// loadHere reads this computer's sessions.
func (l *launcher) loadHere() {
	open := l.w.app.openIDs()
	for _, t := range l.tabs {
		open = append(open, t.info.ID)
	}
	go func() {
		all := claude.SessionIndex(indexed)
		earlier := slices.DeleteFunc(slices.Clone(all), func(i *claude.SessionInfo) bool { return slices.Contains(open, i.ID) })
		idle(func() {
			withSessions(l.tabs, all)
			if l.on != nil {
				return
			}
			l.sessions, l.inTabs, l.loading = earlier, len(all)-len(earlier), false
			if l.all {
				l.loadAll()
			}
			l.fill()
		})
	}()
}

func (l *launcher) fill() {
	l.clear()
	l.infos = map[int]*claude.SessionInfo{}
	query := strings.TrimSpace(l.search.Text())
	if l.on != nil {
		l.fillThere(query)
		return
	}
	if query == "" {
		l.addNew()
		l.addTabs(l.tabs[:min(listedTabs, len(l.tabs))], len(l.tabs))
		l.addSessions(l.projectSessions(), query)
		l.selectFirst()
		return
	}
	tabs, bestTab := ranked(l.tabs, func(t openTab) int { return t.score(query) })
	// A project's own sessions come before the others among equals.
	sessions, best := ranked(l.sessions, func(i *claude.SessionInfo) int {
		score := 2 * matchScore(i, query)
		if score > 0 && l.ofProject(i) {
			score++
		}
		return score
	})
	if best/2 > bestTab { // what fits best is on top, where Enter takes it
		l.addSessions(sessions, query)
		l.addTabs(tabs, len(tabs))
	} else {
		l.addTabs(tabs, len(tabs))
		if len(sessions) > 0 || len(tabs) == 0 || l.loading {
			l.addSessions(sessions, query)
		}
	}
	l.selectFirst()
}

// ranked are the ones with a score, the best first, and the best score.
func ranked[T any](all []T, score func(T) int) (out []T, best int) {
	type hit struct {
		it    T
		score int
	}
	var hits []hit
	for _, it := range all {
		if n := score(it); n > 0 {
			hits = append(hits, hit{it, n})
			best = max(best, n)
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return b.score - a.score })
	for _, h := range hits {
		out = append(out, h.it)
	}
	return out, best
}

// projectSessions are what shows before a search: a project lists its own.
func (l *launcher) projectSessions() (out []*claude.SessionInfo) {
	for _, i := range l.sessions {
		if l.ofProject(i) {
			out = append(out, i)
		}
	}
	return out
}

func (l *launcher) addNew() {
	w := l.w
	l.heading("Start a new session")
	in := func(cwd, name string) {
		l.add(launchRow("tab-new-symbolic", name, "", claude.ShortPath(cwd), ""), func() { w.openNew(cwd, l.account, "", l.place) })
	}
	from := w.projectFolder()
	if from != "" {
		in(from, "In the project folder")
	}
	if t := w.tab(); t != nil && t.folder() != from && claude.IsDir(t.folder()) {
		from = t.folder()
		in(from, "In this tab's folder")
	}
	if from == "" {
		from = claude.Home
		in(from, "In the home folder")
	}
	l.add(launchRow("folder-open-symbolic", "In another folder…", "", "", ""), func() {
		w.pickFolder("Start a Claude session in…", from, func(path string) { w.openNew(path, l.account, "", l.place) })
	})
}

// addTabs lists tabs, of this many.
func (l *launcher) addTabs(tabs []openTab, of int) {
	if len(tabs) == 0 {
		return
	}
	text := "Go to an open tab"
	if of > len(tabs) {
		text += fmt.Sprintf(" (search to find all %d)", of)
	}
	l.heading(text)
	for _, t := range tabs {
		icon, folder, when := "", t.info.Cwd, ""
		if t.file != "" {
			icon, folder = "text-x-generic-symbolic", filepath.Dir(t.file)
		}
		if !t.info.Time.IsZero() {
			when = claude.Ago(t.info.Time)
		}
		l.add(launchRow(icon, t.title(), t.place, claude.ShortPath(folder), when), t.run)
	}
}

func (l *launcher) addSessions(sessions []*claude.SessionInfo, query string) {
	switch {
	case l.loading:
		l.heading("Looking for sessions…")
	case len(sessions) > 0:
		l.heading("Open an earlier session")
	case query == "" && len(l.sessions) > 0:
		l.heading("No earlier sessions in this project. Search to find the others.")
	case query == "" && l.inTabs > 0:
		l.heading("No other sessions: all of them are open in tabs")
	default:
		l.heading("No sessions found")
	}
	for _, i := range sessions[:min(listed, len(sessions))] {
		l.infos[len(l.runs)] = i
		if on := l.where[i]; on != nil {
			l.add(launchRow("", i.DisplayTitle(), on.Name, on.shortPath(i.Cwd), claude.Ago(i.Time)),
				func() { l.w.openThere(on, i.ID, i.Cwd, i.DisplayTitle(), "", l.place) })
			continue
		}
		l.add(launchRow("", i.DisplayTitle(), "", claude.ShortPath(i.Cwd), claude.Ago(i.Time)),
			func() { l.w.openSession(i, l.account, "", l.place) })
	}
	if len(l.silent) > 0 && !l.loading {
		l.heading("No answer from " + strings.Join(l.silent, ", "))
	}
}

// launchRow is a line of the list. place: the window a tab is in.
func launchRow(icon, name, place, folder, when string) *gtk.Box {
	column := func(text string, width int, mode pango.EllipsizeMode) *gtk.Label {
		l := label(text, "dim-label")
		l.SetEllipsize(mode)
		l.SetSizeRequest(width, -1)
		l.SetTooltipText(text)
		return l
	}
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
	if place != "" {
		b.Append(column(place, 150, pango.EllipsizeEnd))
	}
	b.Append(column(folder, 320, pango.EllipsizeStart))
	t := column(when, 90, pango.EllipsizeNone)
	t.SetXAlign(1)
	b.Append(t)
	return b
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
