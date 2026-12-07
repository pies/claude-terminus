package ui

/*
#cgo pkg-config: gtk4
#include <gtk/gtk.h>

extern void terminusPointer(guintptr, int, double, double);

// The first button's press, the pointer's moves and the release, in the surface's coordinates.
static gboolean on_pointer(GtkEventController *c, GdkEvent *e, gpointer data) {
	GdkEventType t = gdk_event_get_event_type(e);
	int kind = -1;
	if (t == GDK_BUTTON_PRESS && gdk_button_event_get_button(e) == 1) kind = 0;
	else if (t == GDK_MOTION_NOTIFY) kind = 1;
	else if (t == GDK_BUTTON_RELEASE) kind = 2;
	double x, y;
	if (kind >= 0 && gdk_event_get_position(e, &x, &y)) terminusPointer((guintptr) data, kind, x, y);
	return FALSE;
}

static void watch_pointer(guintptr widget, guintptr handle) {
	GtkEventController *c = gtk_event_controller_legacy_new();
	gtk_event_controller_set_propagation_phase(c, GTK_PHASE_CAPTURE);
	g_signal_connect(c, "event", G_CALLBACK(on_pointer), (gpointer) handle);
	gtk_widget_add_controller(GTK_WIDGET((gpointer) widget), c);
}
*/
import "C"

import (
	"runtime/cgo"
	"strings"
	"unicode/utf8"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/graphene"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
)

//export terminusPointer
func terminusPointer(handle C.guintptr, kind C.int, x, y C.double) {
	cgo.Handle(handle).Value().(func(int, float64, float64))(int(kind), float64(x), float64(y))
}

// A message is drawn as one label per paragraph, list, code block or table cell, and a label
// selects only in itself. spanSelect lets a drag go on into the next ones: the first is selected
// from where the drag began, the ones between in full, the last up to the pointer. Labels share
// the primary selection, so only one can show a selection: this one is drawn with Pango
// attributes instead.

// spanPart is a label's part of the selection, in characters.
type spanPart struct {
	l        *gtk.Label
	from, to int
}

// span is what a drag selected over more than one label, in order; nil if none.
var span []spanPart

// spanText is what span selected, blocks apart as in the message.
func spanText() string {
	var b strings.Builder
	for i, p := range span {
		text := []rune(p.l.Text())
		if p.from >= p.to || p.to > len(text) {
			continue
		}
		if b.Len() > 0 {
			b.WriteString(between(span[i-1].l, p.l))
		}
		b.WriteString(string(text[p.from:p.to]))
	}
	return b.String()
}

// between is what goes between the text of two labels: a tab between cells of a table row, a
// line between its rows, an empty line between blocks.
func between(a, b *gtk.Label) string {
	ga, oka := a.Parent().(*gtk.Grid)
	gb, okb := b.Parent().(*gtk.Grid)
	if oka && okb && ga == gb {
		_, ra, _, _ := ga.QueryChild(a)
		_, rb, _, _ := gb.QueryChild(b)
		if ra == rb {
			return "\t"
		}
		return "\n"
	}
	return "\n\n"
}

// highlight shows a part of a label as selected; from == to shows none.
func highlight(l *gtk.Label, from, to int) {
	if from >= to {
		l.SetAttributes(nil)
		return
	}
	text := l.Text()
	at := func(chars int) uint { // the byte where a character starts
		i := 0
		for n := range text {
			if i == chars {
				return uint(n)
			}
			i++
		}
		return uint(len(text))
	}
	c := adw.StyleManagerGetDefault().AccentColorRGBA()
	bg := pango.NewAttrBackground(uint16(c.Red()*65535), uint16(c.Green()*65535), uint16(c.Blue()*65535))
	alpha := pango.NewAttrBackgroundAlpha(uint16(0.4 * 65535))
	attrs := pango.NewAttrList()
	for _, a := range []*pango.Attribute{bg, alpha} {
		a.SetStartIndex(at(from))
		a.SetEndIndex(at(to))
		attrs.Insert(a)
	}
	l.SetAttributes(attrs)
}

// clearSpan unselects what a drag selected over several labels.
func clearSpan() {
	for _, p := range span {
		highlight(p.l, 0, 0)
	}
	span = nil
}

// spanSelect lets a drag select across the labels in box. It watches the pointer's events,
// which a label taking the drag doesn't stop, as it would a gesture's.
func spanSelect(box gtk.Widgetter) {
	var labels []*gtk.Label
	pressed := false
	from, fromAt := -1, 0
	// where an event's point is in box
	in := func(x, y float64) (float64, float64, bool) {
		native := gtk.BaseWidget(box).Native()
		if native == nil {
			return 0, 0, false
		}
		nx, ny := native.SurfaceTransform()
		p, ok := gtk.BaseWidget(native).ComputePoint(box, graphene.NewPointAlloc().Init(float32(x-nx), float32(y-ny)))
		if !ok {
			return 0, 0, false
		}
		return float64(p.X()), float64(p.Y()), true
	}
	h := cgo.NewHandle(func(kind int, ex, ey float64) {
		x, y, ok := in(ex, ey)
		if !ok {
			return
		}
		switch kind {
		case 0:
			clearSpan()
			pressed = true
			labels = labelsIn(box, nil)
			from, fromAt = labelAt(box, labels, x, y)
		case 2:
			pressed, labels = false, nil
		case 1:
			if pressed && from >= 0 {
				spanTo(labels, from, fromAt, box, x, y)
			}
		}
	})
	C.watch_pointer(C.guintptr(glib.InternObject(box).Native()), C.guintptr(h))
}

// spanTo selects from a point in labels[from] to the label at x, y.
func spanTo(labels []*gtk.Label, from, fromAt int, box gtk.Widgetter, x, y float64) {
	to, toAt := labelAt(box, labels, x, y)
	clearSpan()
	if to < 0 || to == from { // in the first label: it selects itself
		return
	}
	a, aAt, b, bAt := from, fromAt, to, toAt
	if to < from {
		a, aAt, b, bAt = to, toAt, from, fromAt
	}
	for i := a; i <= b; i++ {
		l := labels[i]
		p := spanPart{l, 0, utf8.RuneCountInString(l.Text())}
		if i == a {
			p.from = aAt
		}
		if i == b {
			p.to = bAt
		}
		highlight(l, p.from, p.to)
		span = append(span, p)
	}
}

// labelAt is the label at a point in box, or the nearest one above it, with the character there.
func labelAt(box gtk.Widgetter, labels []*gtk.Label, x, y float64) (int, int) {
	found := -1
	for i, l := range labels {
		r, ok := l.ComputeBounds(box)
		if !ok || !l.Mapped() {
			continue
		}
		if float64(r.Y()) > y {
			break
		}
		found = i
		if y <= float64(r.Y()+r.Height()) && float64(r.X()) <= x && x <= float64(r.X()+r.Width()) {
			break
		}
	}
	if found < 0 {
		return -1, 0
	}
	l := labels[found]
	r, _ := l.ComputeBounds(box)
	ox, oy := l.LayoutOffsets()
	layout := l.Layout()
	px := int((x - float64(r.X()) - float64(ox)) * pango.SCALE)
	py := int((y - float64(r.Y()) - float64(oy)) * pango.SCALE)
	index, trailing, _ := layout.XYToIndex(px, py)
	text := layout.Text()
	index = min(max(index, 0), len(text))
	return found, utf8.RuneCountInString(text[:index]) + trailing
}

// clearSpanOnPress ends a selection over several labels at any press in a window, as a label's
// own selection ends: before what is pressed gets it, so a press in a message starts a new one.
func clearSpanOnPress(w gtk.Widgetter) {
	h := cgo.NewHandle(func(kind int, _, _ float64) {
		if kind == 0 {
			clearSpan()
		}
	})
	C.watch_pointer(C.guintptr(glib.InternObject(w).Native()), C.guintptr(h))
}
