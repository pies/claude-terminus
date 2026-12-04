package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/graphene"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/claude"
	"claude-terminus/internal/code"
	"claude-terminus/internal/markdown"
)

const maxMatches = 2000

// fileView is a tab that shows a file: Markdown as a document, other text with line numbers
// and colours. It only reads, and follows the file as it changes.
type fileView struct {
	*gtk.Box
	path, cwd string
	from      *Conversation // whose tab it was opened from
	pane      *pane
	text      string
	seen      string // the file's time and size, as shown
	scroll    *gtk.ScrolledWindow
	view      *numberedView
	page      *adw.Clamp
	doc       *gtk.Box
	labels    []*gtk.Label // of the document, in order
	status    *gtk.Label
	search    *gtk.SearchEntry
	source    *gtk.ToggleButton
	tags      map[string]*gtk.TextTag
	matches   []match
	match     int
}

type match struct {
	label    *gtk.Label // nil: in the text
	from, to int
}

func statText(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprint(st.ModTime().UnixNano(), st.Size())
}

// newFileView is nil if the file can't be shown.
func newFileView(path, cwd string) *fileView {
	if !code.Shown(path) {
		return nil
	}
	f := &fileView{Box: vbox(0, "file-view"), path: path, cwd: cwd, match: -1, tags: map[string]*gtk.TextTag{},
		scroll: gtk.NewScrolledWindow(), view: newNumberedView(), page: adw.NewClamp(), doc: vbox(12, "file-document"),
		status: label("", "dim-label", "caption"), search: gtk.NewSearchEntry(), source: gtk.NewToggleButtonWithLabel("Source")}

	name := label(claude.ShortPath(path), "file-path")
	name.SetHExpand(true)
	name.SetSelectable(true)
	name.SetEllipsize(pango.EllipsizeStart)
	f.search.SetPlaceholderText("Search")
	f.search.SetObjectProperty("width-chars", 5)
	f.search.SetObjectProperty("max-width-chars", 22)
	f.search.ConnectSearchChanged(func() { f.find(true) })
	f.search.ConnectActivate(func() { f.step(1) })
	f.search.ConnectNextMatch(func() { f.step(1) })
	f.search.ConnectPreviousMatch(func() { f.step(-1) })
	f.search.ConnectStopSearch(func() { f.search.SetText(""); f.Focus() })
	keys := gtk.NewEventControllerKey()
	keys.SetPropagationPhase(gtk.PhaseCapture)
	keys.ConnectKeyPressed(func(key, _ uint, mods gdk.ModifierType) bool {
		back := (key == gdk.KEY_Return || key == gdk.KEY_KP_Enter) && mods&gdk.ShiftMask != 0
		if back {
			f.step(-1)
		}
		return back
	})
	f.search.AddController(keys)
	f.source.AddCSSClass("flat")
	f.source.SetTooltipText("Show the Markdown as it is written")
	f.source.SetVisible(code.IsDocument(path))
	f.source.ConnectToggled(f.render)
	apart := iconButton("window-new-symbolic", "Move to a new window", func() {
		if f.pane != nil {
			f.pane.win.activate(f.pane)
			f.pane.win.tabToWindow("")
		}
	})
	outside := iconButton("document-open-symbolic", "Open in another app", func() {
		l := gtk.NewFileLauncher(gio.NewFileForPath(path))
		l.SetAlwaysAsk(true)
		l.Launch(context.Background(), nil, nil)
	})
	bar := hbox(6, "file-bar")
	for _, w := range []gtk.Widgetter{name, f.status, f.search, f.source, apart, outside} {
		bar.Append(w)
	}
	f.Append(bar)
	f.scroll.SetVExpand(true)
	f.scroll.SetHExpand(true)
	f.scroll.AddCSSClass("conversation")
	f.Append(f.scroll)

	tag := func(name, property string, value any) {
		t := gtk.NewTextTag(name)
		t.SetObjectProperty(property, value)
		f.view.Buffer().TagTable().Add(t)
		f.tags[name] = t
	}
	for c := range code.Colours {
		tag(c, "foreground", "#888888")
	}
	tag("here", "paragraph-background", "rgba(255,190,0,0.18)")
	tag("found", "background", "rgba(255,190,0,0.40)")
	style := adw.StyleManagerGetDefault()
	colours := func() {
		i := 0
		if style.Dark() {
			i = 1
		}
		for c, pair := range code.Colours {
			f.tags[c].SetObjectProperty("foreground", pair[i])
		}
	}
	f.page.SetMaximumSize(980)
	f.page.SetTighteningThreshold(800)
	f.page.SetChild(f.doc)

	// The file is watched while the tab shows.
	shown := false
	f.ConnectMap(func() {
		shown = true
		colours()
		f.load()
		glib.TimeoutAdd(1000, func() bool {
			if shown {
				colours()
				f.load()
			}
			return shown
		})
	})
	f.ConnectUnmap(func() { shown = false })
	f.load()
	return f
}

func (f *fileView) Label() string  { return filepath.Base(f.path) }
func (f *fileView) folder() string { return f.cwd }
func (f *fileView) in() *pane      { return f.pane }
func (f *fileView) leave()         { f.pane = nil }
func (f *fileView) state() tabState {
	return tabState{File: f.path, Cwd: f.cwd}
}

func (f *fileView) enter(p *pane) {
	f.pane = p
	page := p.view.Page(f)
	page.SetTitle(f.Label())
	page.SetTooltip(claude.ShortPath(f.path))
	page.SetIcon(gio.NewThemedIcon("text-x-generic-symbolic"))
}

func (f *fileView) Focus() {
	if f.document() && len(f.labels) > 0 {
		f.labels[0].GrabFocus()
		f.labels[0].SelectRegion(0, 0)
	} else {
		f.view.GrabFocus()
	}
}

func (f *fileView) document() bool { return f.source.Visible() && !f.source.Active() }

// --- the file --------------------------------------------------------------------------

func (f *fileView) load() {
	seen := statText(f.path)
	if seen == f.seen && seen != "" {
		return
	}
	text, ok := code.Read(f.path)
	switch {
	case seen == "":
		f.status.SetText("deleted")
		return
	case !ok:
		f.status.SetText("can't be read now")
		return
	}
	first := f.seen == ""
	f.seen = seen
	f.status.SetText("")
	if text != f.text || first {
		f.text = text
		f.render()
	}
}

func (f *fileView) render() {
	adj := f.scroll.VAdjustment()
	at, before := adj.Value(), f.scroll.Child()
	f.matches, f.match, f.labels = nil, -1, nil
	var wanted gtk.Widgetter = f.view
	if f.document() {
		wanted = f.page
		clearBox(f.doc)
		for _, b := range markdown.Render(markdown.JoinLines(f.text), filepath.Dir(f.path)) {
			f.doc.Append(blockWidget(b))
		}
		f.labels = labelsIn(f.doc, nil)
	} else {
		buf := f.view.Buffer()
		buf.SetText(f.text)
		f.view.digits = max(3, len(strconv.Itoa(buf.LineCount())))
		f.view.margin()
		f.colour()
	}
	if before != nil && f.view.Mapped() == !f.document() { // it changed: stay where it was read
		glib.TimeoutAdd(30, func() bool { adj.SetValue(at); return false })
	}
	f.scroll.SetChild(wanted)
	if f.search.Text() != "" {
		f.find(false)
	}
}

// colour does the work in the background: it can take a while.
func (f *fileView) colour() {
	text := f.text
	go func() {
		spans := code.Highlight(f.path, text)
		glib.IdleAdd(func() {
			if f.text != text || f.document() {
				return
			}
			buf := f.view.Buffer()
			for _, s := range spans {
				buf.ApplyTag(f.tags[s.Colour], buf.IterAtOffset(s.From), buf.IterAtOffset(s.To))
			}
		})
	}()
}

func labelsIn(w gtk.Widgetter, out []*gtk.Label) []*gtk.Label {
	for c := gtk.BaseWidget(w).FirstChild(); c != nil; c = gtk.BaseWidget(c).NextSibling() {
		if l, ok := c.(*gtk.Label); ok {
			out = append(out, l)
		} else {
			out = labelsIn(c, out)
		}
	}
	return out
}

// goTo shows a line (from 1), marked. A document shows its source for that.
func (f *fileView) goTo(line int) {
	if f.document() {
		f.source.SetActive(true)
	}
	buf := f.view.Buffer()
	buf.RemoveTag(f.tags["here"], buf.StartIter(), buf.EndIter())
	at, _ := buf.IterAtLine(max(0, min(line, buf.LineCount())-1))
	end := at.Copy()
	end.ForwardLine()
	buf.ApplyTag(f.tags["here"], at, end)
	buf.PlaceCursor(at)
	f.toCursor()
	// Again when the text has been laid out: until then its line heights are guesses.
	for _, ms := range []uint{60, 250} {
		glib.TimeoutAdd(ms, func() bool { f.toCursor(); return false })
	}
}

func (f *fileView) toCursor() {
	f.view.ScrollToMark(f.view.Buffer().GetInsert(), 0, true, 0, 0.3)
}

// --- searching -------------------------------------------------------------------------

func (f *fileView) startSearch() {
	f.search.GrabFocus()
	f.search.SelectRegion(0, -1)
}

func (f *fileView) find(jump bool) {
	buf, what := f.view.Buffer(), f.search.Text()
	buf.RemoveTag(f.tags["found"], buf.StartIter(), buf.EndIter())
	for _, l := range f.labels {
		l.SelectRegion(0, 0)
	}
	f.matches, f.match = nil, -1
	if f.document() {
		for _, l := range f.labels {
			for _, m := range code.Find(l.Text(), what, maxMatches-len(f.matches)) {
				f.matches = append(f.matches, match{l, m[0], m[1]})
			}
		}
	} else {
		for _, m := range code.Find(f.text, what, maxMatches) {
			f.matches = append(f.matches, match{nil, m[0], m[1]})
			buf.ApplyTag(f.tags["found"], buf.IterAtOffset(m[0]), buf.IterAtOffset(m[1]))
		}
	}
	if jump {
		f.step(1)
	}
	f.count()
}

func (f *fileView) count() {
	switch {
	case f.search.Text() == "":
		f.status.SetText("")
	case len(f.matches) == 0:
		f.status.SetText("not found")
	case f.match < 0:
		f.status.SetText(fmt.Sprintf("%d found", len(f.matches)))
	default:
		f.status.SetText(fmt.Sprintf("%d of %d", f.match+1, len(f.matches)))
	}
}

func (f *fileView) step(by int) {
	n := len(f.matches)
	if n == 0 {
		return
	}
	if f.match >= 0 {
		if l := f.matches[f.match].label; l != nil {
			l.SelectRegion(0, 0)
		}
		f.match += by
	} else if by > 0 {
		f.match = 0
	}
	f.match = (f.match + n) % n
	m := f.matches[f.match]
	f.count()
	if m.label == nil {
		buf := f.view.Buffer()
		buf.SelectRange(buf.IterAtOffset(m.from), buf.IterAtOffset(m.to))
		f.toCursor()
		return
	}
	m.label.SelectRegion(m.from, m.to)
	index := len(string([]rune(m.label.Text())[:m.from]))
	y := float32(m.label.Layout().IndexToPos(index).Y()) / pango.SCALE
	if p, ok := m.label.ComputePoint(f.doc, graphene.NewPointAlloc().Init(0, y)); ok {
		adj := f.scroll.VAdjustment()
		if at := float64(p.Y()); at < adj.Value()+20 || at > adj.Value()+adj.PageSize()-60 {
			adj.SetValue(at - adj.PageSize()*0.3)
		}
	}
}

// --- a text with line numbers ----------------------------------------------------------

type numberedView struct {
	gtk.TextView
	digits int
}

var numberedType = glib.RegisterSubclass[*numberedView](
	glib.WithOverrides(func(v *numberedView) gtk.TextViewOverrides {
		return gtk.TextViewOverrides{SnapshotLayer: v.snapshotLayer}
	}))

func newNumberedView() *numberedView {
	v := numberedType.New()
	v.digits = 3
	v.SetEditable(false)
	v.SetMonospace(true)
	v.SetCursorVisible(false)
	v.SetWrapMode(gtk.WrapWordChar)
	v.SetTopMargin(6)
	v.SetBottomMargin(40)
	v.SetRightMargin(10)
	v.AddCSSClass("file-text")
	v.ConnectMap(v.margin)
	return v
}

// margin makes room for the numbers.
func (v *numberedView) margin() {
	w, _ := v.CreatePangoLayout(strings.Repeat("0", v.digits)).PixelSize()
	if v.LeftMargin() != w+26 {
		v.SetLeftMargin(w + 26)
	}
}

func (v *numberedView) snapshotLayer(layer gtk.TextViewLayer, s *gtk.Snapshot) {
	if layer != gtk.TextViewLayerBelowText {
		return
	}
	area, buf := v.VisibleRect(), v.Buffer()
	color := v.Color()
	color.SetAlpha(0.35)
	at, _ := v.LineAtY(area.Y())
	text := v.CreatePangoLayout("")
	for line := at.Line(); line < buf.LineCount(); line++ {
		it, _ := buf.IterAtLine(line)
		y, _ := v.LineYrange(it)
		if y > area.Y()+area.Height() {
			break
		}
		text.SetText(strconv.Itoa(line + 1))
		w, _ := text.PixelSize()
		s.Save()
		s.Translate(graphene.NewPointAlloc().Init(float32(v.LeftMargin()-14-w), float32(y)))
		s.AppendLayout(text, color)
		s.Restore()
	}
}

// --- opening ---------------------------------------------------------------------------

// openPath shows a file in a tab after the current one, or where it is open already; a picture
// in its own window; anything else in its app, a folder in Files.
func openPath(path string, line int, from gtk.Widgetter) {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if code.IsPicture(path) {
		if t, err := gdk.NewTextureFromFilename(path); err == nil {
			showPicture(t, path, from)
			return
		}
	}
	w := windowOf(from)
	if w == nil || !code.Shown(path) {
		gtk.NewFileLauncher(gio.NewFileForPath(path)).Launch(context.Background(), nil, nil)
		return
	}
	for _, t := range w.tabs() {
		if f, ok := t.(*fileView); ok && f.path == path {
			w.app.focus(f)
			if line > 0 {
				f.goTo(line)
			}
			return
		}
	}
	cwd := filepath.Dir(path)
	if t := w.tab(); t != nil {
		cwd = t.folder()
	}
	f := newFileView(path, cwd)
	if f == nil {
		return
	}
	f.from = w.current()
	p := w.firstPane()
	p.view.SetSelectedPage(p.add(f, true))
	if line > 0 {
		f.goTo(line)
	}
}
