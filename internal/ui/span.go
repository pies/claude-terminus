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

extern void terminusForget(guintptr);

static void forget_pointer(gpointer data, GClosure *closure) { terminusForget((guintptr) data); }

static void watch_pointer(guintptr widget, guintptr handle) {
	GtkEventController *c = gtk_event_controller_legacy_new();
	gtk_event_controller_set_propagation_phase(c, GTK_PHASE_CAPTURE);
	g_signal_connect_data(c, "event", G_CALLBACK(on_pointer), (gpointer) handle, forget_pointer, 0);
	gtk_event_controller_set_name(c, "ct"); // ours, for takeApart
	gtk_widget_add_controller(GTK_WIDGET((gpointer) widget), c);
}
*/
import "C"

import (
	"runtime/cgo"
	"slices"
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

// The conversation is drawn as many labels: one per paragraph, list, code block or table cell,
// in many rows. A label selects only in itself, and only one shows a selection at a time (they
// share the primary selection). So in the conversation the labels don't select: spanSelect does,
// from the press to the pointer over all of them, and draws it with Pango attributes.

// spanPart is a label's part of the selection, in characters.
type spanPart struct {
	l        *gtk.Label
	from, to int
}

// span is what a drag selected, in order; nil if none.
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
// line between its rows, an empty line between blocks and messages.
func between(a, b *gtk.Label) string {
	ga, oka := a.Parent().(*gtk.Grid)
	gb, okb := b.Parent().(*gtk.Grid)
	if oka && okb && glib.InternObject(ga).Native() == glib.InternObject(gb).Native() {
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
		l.SetAttributes(baseAttrs(l))
		// GTK 4.22 can merge the attributes into those of the label's markup, where they stay
		// (when it has no links and no CSS font): parse the markup again. The same markup is
		// not parsed again, so set none first.
		if l.UseMarkup() {
			markup := l.Label()
			l.SetMarkup("")
			l.SetMarkup(markup)
		}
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
	attrs := baseAttrs(l)
	if attrs == nil {
		attrs = pango.NewAttrList()
	}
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

// spanSelect selects text in the rows of a conversation with the pointer. It watches the
// pointer's events (in C: the bindings don't take them), which nothing in the rows can stop.
func spanSelect(list *gtk.ListBox) {
	pressed := false
	var from spot
	// where an event's point is in the list
	in := func(x, y float64) (float64, float64, bool) {
		native := list.Native()
		if native == nil {
			return 0, 0, false
		}
		nx, ny := native.SurfaceTransform()
		p, ok := gtk.BaseWidget(native).ComputePoint(list, graphene.NewPointAlloc().Init(float32(x-nx), float32(y-ny)))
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
			from = spotAt(list, x, y)
			pressed = from.l != nil
		case 2:
			pressed = false
		case 1:
			if pressed {
				spanTo(list, from, spotAt(list, x, y))
			}
		}
	})
	C.watch_pointer(C.guintptr(glib.InternObject(list).Native()), C.guintptr(h))
}

// spot is a place in the conversation's text: a label, which row it is in, and a character.
type spot struct {
	l       *gtk.Label
	row, at int
}

// rowLabels are the labels of a row that hold its text, as they show. They no longer select by
// themselves: spanSelect does.
func rowLabels(r *gtk.ListBoxRow) (out []*gtk.Label) {
	for _, l := range labelsIn(r, nil) {
		if l.Selectable() {
			l.SetSelectable(false)
			l.AddCSSClass("conv-select")
			l.SetCursorFromName("text")
		}
		if l.HasCSSClass("conv-select") && l.Mapped() {
			out = append(out, l)
		}
	}
	return out
}

// spotAt is the place at a point in the list: in the label there, or the nearest one above it in
// that row; the start of the row's first one if it is above them all.
func spotAt(list *gtk.ListBox, x, y float64) spot {
	r := list.RowAtY(int(y))
	if r == nil {
		return spot{}
	}
	labels := rowLabels(r)
	if len(labels) == 0 {
		return spot{}
	}
	i, at := labelAt(list, labels, x, y)
	if i < 0 {
		return spot{labels[0], r.Index(), 0}
	}
	return spot{labels[i], r.Index(), at}
}

// spanTo selects from one place to another, in either order.
func spanTo(list *gtk.ListBox, a, b spot) {
	clearSpan()
	if b.l == nil {
		return
	}
	// all the labels from a's row to b's, in order
	first, last := min(a.row, b.row), max(a.row, b.row)
	var labels []*gtk.Label
	for i := first; i <= last; i++ {
		if r := list.RowAtIndex(i); r != nil {
			labels = append(labels, rowLabels(r)...)
		}
	}
	index := func(s spot) int {
		return slices.IndexFunc(labels, func(l *gtk.Label) bool {
			return glib.InternObject(l).Native() == glib.InternObject(s.l).Native()
		})
	}
	ia, ib := index(a), index(b)
	if ia < 0 || ib < 0 {
		return
	}
	if ib < ia || ib == ia && b.at < a.at {
		a, b, ia, ib = b, a, ib, ia
	}
	if ia == ib && a.at == b.at {
		return
	}
	for i := ia; i <= ib; i++ {
		l := labels[i]
		p := spanPart{l, 0, utf8.RuneCountInString(l.Text())}
		if i == ia {
			p.from = a.at
		}
		if i == ib {
			p.to = b.at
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
	// The layout is placed in the label's own coordinates, which start inside its padding (a code
	// block has some): its bounds start outside.
	p, ok := gtk.BaseWidget(box).ComputePoint(l, graphene.NewPointAlloc().Init(float32(x), float32(y)))
	if !ok {
		return -1, 0
	}
	ox, oy := l.LayoutOffsets()
	layout := l.Layout()
	px := int((float64(p.X()) - float64(ox)) * pango.SCALE)
	py := int((float64(p.Y()) - float64(oy)) * pango.SCALE)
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
