package ui

import (
	"context"
	"strings"

	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/graphene"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"claude-terminus/internal/lineedit"
	"claude-terminus/internal/markdown"
)

// promptEntry is the prompt field: it looks and edits like Claude Code's own.
type promptEntry struct {
	gtk.TextView
	ed lineedit.Editor
}

var promptType = glib.RegisterSubclass[*promptEntry](
	glib.WithOverrides(func(e *promptEntry) gtk.TextViewOverrides {
		return gtk.TextViewOverrides{SnapshotLayer: e.snapshotLayer}
	}))

func newPromptEntry() *promptEntry {
	e := promptType.New()
	e.SetWrapMode(gtk.WrapWordChar)
	e.SetAcceptsTab(false)
	e.SetHExpand(true)
	e.SetRightMargin(10)
	e.AddCSSClass("conv-entry")
	e.ConnectPasteClipboard(func() {
		clip := e.Clipboard()
		if !clip.Formats().ContainGType(glib.TypeString) {
			return
		}
		e.StopEmission("paste-clipboard")
		clip.ReadTextAsync(context.Background(), func(res gio.AsyncResulter) {
			if text, err := clip.ReadTextFinish(res); err == nil && text != "" {
				e.insert(e.ed.Paste(text))
			}
		})
	})
	e.NotifyProperty("has-focus", e.QueueDraw)
	e.styles()
	e.ConnectMap(func() { idle(e.QueueResize) }) // a text set before it had a width is one row high
	e.Buffer().NotifyProperty("cursor-position", e.QueueDraw)
	return e
}

// styles shows `code`, *bold* and _underline_ as they will look, marks and all.
func (e *promptEntry) styles() {
	buf := e.Buffer()
	tag := func(props map[string]any) *gtk.TextTag {
		t := gtk.NewTextTag("")
		for k, v := range props {
			t.SetObjectProperty(k, v)
		}
		buf.TagTable().Add(t)
		return t
	}
	tags := map[string]*gtk.TextTag{
		"code":      tag(map[string]any{"background": "rgba(127,127,127,0.22)"}),
		"bold":      tag(map[string]any{"weight": 700}),
		"underline": tag(map[string]any{"underline": int(pango.UnderlineSingle)}),
	}
	mark := tag(map[string]any{"foreground": "rgba(150,150,150,0.75)"})
	buf.ConnectChanged(func() {
		start, end := buf.StartIter(), buf.EndIter()
		for _, t := range tags {
			buf.RemoveTag(t, start, end)
		}
		buf.RemoveTag(mark, start, end)
		for _, s := range markdown.Emphasis(e.text()) {
			if s.Kind == "code" {
				buf.ApplyTag(tags[s.Kind], buf.IterAtOffset(s.From), buf.IterAtOffset(s.To))
			} else {
				buf.ApplyTag(tags[s.Kind], buf.IterAtOffset(s.From+s.MarkLength), buf.IterAtOffset(s.To-s.MarkLength))
				buf.ApplyTag(mark, buf.IterAtOffset(s.From), buf.IterAtOffset(s.From+s.MarkLength))
				buf.ApplyTag(mark, buf.IterAtOffset(s.To-s.MarkLength), buf.IterAtOffset(s.To))
			}
		}
	})
}

// text is what the field shows, with placeholders for long pastes.
func (e *promptEntry) text() string {
	buf := e.Buffer()
	return buf.Text(buf.StartIter(), buf.EndIter(), false)
}

func (e *promptEntry) cursor() *gtk.TextIter {
	buf := e.Buffer()
	return buf.IterAtMark(buf.GetInsert())
}

func (e *promptEntry) empty() bool { return e.Buffer().CharCount() == 0 }

func (e *promptEntry) set(text string, atEnd bool) {
	buf := e.Buffer()
	buf.SetText(text)
	if atEnd {
		buf.PlaceCursor(buf.EndIter())
	} else {
		buf.PlaceCursor(buf.StartIter())
	}
}

func (e *promptEntry) insert(text string) {
	buf := e.Buffer()
	buf.BeginUserAction()
	buf.DeleteSelection(true, true)
	buf.InsertAtCursor(text)
	buf.EndUserAction()
	e.ScrollMarkOnscreen(buf.GetInsert())
}

// onEdgeRow: the cursor is in the first or last row as shown (a long line wraps).
func (e *promptEntry) onEdgeRow(first bool) bool {
	edge := e.Buffer().EndIter()
	if first {
		edge = e.Buffer().StartIter()
	}
	return e.IterLocation(e.cursor()).Y() == e.IterLocation(edge).Y()
}

// key handles the line editing keys.
func (e *promptEntry) key(keyval uint, mods gdk.ModifierType) bool {
	name := strings.ToLower(gdk.KeyvalName(keyval))
	for _, m := range []string{"control_", "shift_", "alt_", "meta_", "super_", "iso_level", "caps_lock"} {
		if strings.HasPrefix(name, m) {
			return false // pressed on the way to the next key: that one decides
		}
	}
	if mods != 0 && mods != gdk.ControlMask && mods != gdk.AltMask {
		return false
	}
	buf := e.Buffer()
	if buf.HasSelection() {
		switch {
		case name == "backspace" && mods == 0:
			return false
		case mods == gdk.ControlMask && (name == "h" || name == "d"):
			buf.DeleteSelection(true, true)
			return true
		case mods == gdk.ControlMask && (name == "j" || name == "y"), mods == gdk.AltMask && name == "return":
			buf.DeleteSelection(true, true)
		}
	}
	ed, ok := e.ed.Key(e.text(), e.cursor().Offset(), name, mods == gdk.ControlMask, mods == gdk.AltMask)
	if !ok {
		return false
	}
	if ed.From != ed.To || ed.Text != "" {
		buf.BeginUserAction()
		if ed.From != ed.To {
			buf.Delete(buf.IterAtOffset(ed.From), buf.IterAtOffset(ed.To))
		}
		if ed.Text != "" {
			buf.Insert(buf.IterAtOffset(ed.From), ed.Text)
		}
		buf.EndUserAction()
	}
	buf.PlaceCursor(buf.IterAtOffset(ed.Cursor))
	e.ScrollMarkOnscreen(buf.GetInsert())
	return true
}

// snapshotLayer draws the cursor: a block, as in the terminal.
func (e *promptEntry) snapshotLayer(layer gtk.TextViewLayer, s *gtk.Snapshot) {
	if layer != gtk.TextViewLayerBelowText || !e.HasFocus() {
		return
	}
	at := e.cursor()
	r := e.IterLocation(at)
	width := r.Width()
	if at.EndsLine() || width <= 0 {
		width, _ = e.CreatePangoLayout("0").PixelSize()
	}
	color := e.Color()
	color.SetAlpha(0.4)
	s.AppendColor(color, graphene.RectAlloc().Init(float32(r.X()), float32(r.Y()), float32(width), float32(r.Height())))
}
