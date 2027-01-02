package ui

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/graphene"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

const maxScale = 8

// viewer is a picture over the window, or in one of its own, to look at while Claude goes on.
// Scroll, pinch, + - 0 or a double click zoom, Left and Right go
// to the conversation's other pictures, dragging moves it, Esc, Ctrl+W or a click next
// to it closes.
type viewer struct {
	*adw.ToolbarView
	header  *adw.HeaderBar
	close   func()
	texture gdk.Texturer
	w, h    float64
	scale   float64 // 0: all of it, or its real size if smaller
	shown   float64 // the scale it is drawn at
	pic     *gtk.Picture
	scroll  *gtk.ScrolledWindow
	label   *gtk.Label
	step    func(by int) // to another picture, or nil
}

func newViewer(texture gdk.Texturer, path string) *viewer {
	v := &viewer{ToolbarView: adw.NewToolbarView(), header: adw.NewHeaderBar(),
		pic: gtk.NewPicture(), scroll: gtk.NewScrolledWindow(), label: label("", "osd", "viewer-zoom")}
	v.pic.SetCanShrink(false)
	v.pic.SetHAlign(gtk.AlignCenter)
	v.pic.SetVAlign(gtk.AlignCenter)
	v.scroll.SetChild(v.pic)
	v.scroll.SetPolicy(gtk.PolicyExternal, gtk.PolicyExternal)
	v.scroll.SetVExpand(true)
	v.label.SetHAlign(gtk.AlignCenter)
	v.label.SetVAlign(gtk.AlignEnd)
	v.label.SetMarginBottom(12)
	over := gtk.NewOverlay()
	over.SetChild(v.scroll)
	over.AddOverlay(v.label)
	v.AddTopBar(v.header)
	v.SetContent(over)
	v.controllers()
	v.set(texture)
	if path != "" {
		v.follow(path)
	}
	for _, adj := range []*gtk.Adjustment{v.scroll.HAdjustment(), v.scroll.VAdjustment()} {
		adj.NotifyProperty("page-size", func() { idle(v.draw) })
	}
	return v
}

// follow shows the file again when it changes, as long as the viewer is open.
func (v *viewer) follow(path string) {
	seen := statText(path)
	after(700, func() bool {
		if v.Root() == nil && v.shown != 0 { // closed
			return false
		}
		now := statText(path)
		if now == seen || now == "" {
			return true
		}
		if st, err := os.Stat(path); err == nil && time.Since(st.ModTime()) < 300*time.Millisecond {
			return true // it may still be written
		}
		t, err := gdk.NewTextureFromFilename(path)
		if err != nil {
			return true // not whole yet: once more
		}
		seen = now
		scale, w, h := v.scale, v.w, v.h
		v.set(t)
		if b := gdk.BaseTexture(t); float64(b.Width()) == w && float64(b.Height()) == h && scale != 0 {
			v.zoom(scale, -1, -1) // the same size: as close as it was
		}
		return true
	})
}

// set shows another picture, all of it.
func (v *viewer) set(texture gdk.Texturer) {
	t := gdk.BaseTexture(texture)
	v.texture, v.w, v.h, v.scale, v.shown = texture, float64(t.Width()), float64(t.Height()), 0, 0
	v.draw()
}

// showPicture opens a picture over the window, as large as it is if it fits.
func showPicture(texture gdk.Texturer, path string, from gtk.Widgetter) {
	root, _ := gtk.BaseWidget(from).Root().CastType(gtk.GTypeWindow).(*gtk.Window)
	if root == nil {
		return
	}
	title := "Picture"
	if path != "" {
		title = filepath.Base(path)
	}
	// The window's size, less a margin that shows it is over the window and takes a click to
	// close it. The same for all pictures, as it goes to the conversation's other ones.
	const margin = 48
	width, height := max(360, root.Width()-2*margin), max(240, root.Height()-2*margin)

	v, d := newViewer(texture, path), adw.NewDialog()
	d.SetTitle(title)
	d.SetContentWidth(width)
	d.SetContentHeight(height)
	d.AddCSSClass("viewer")
	d.SetChild(v)
	v.close = func() { d.Close() }
	if all, at := picturesAround(from); len(all) > 1 && path == "" {
		number := func() { d.SetTitle(fmt.Sprintf("Picture %d of %d", at+1, len(all))) }
		v.step = func(by int) {
			n := at + by
			if n < 0 || n >= len(all) {
				return
			}
			at = n
			number()
			decodeLater(all[n], func(t *gdk.Texture) {
				if at == n && v.texture != nil { // it may have gone on, or closed
					v.set(t)
				}
			})
		}
		number()
	}
	control(d, v.keys())
	outside := false
	click := gtk.NewGestureClick() // the dialog is as large as the window, with the rest dimmed
	click.SetPropagationPhase(gtk.PhaseCapture)
	click.ConnectPressed(func(_ int, x, y float64) {
		b, ok := v.ComputeBounds(d)
		outside = ok && !b.ContainsPoint(graphene.NewPointAlloc().Init(float32(x), float32(y)))
	})
	click.ConnectReleased(func(int, float64, float64) {
		if outside {
			idle(v.close)
		}
	})
	control(d, click)
	v.header.PackStart(iconButton("window-new-symbolic", "Open in a window of its own", func() {
		w, win := newViewer(v.texture, path), adw.NewWindow()
		w.scale = v.scale
		win.SetTitle(title)
		win.SetApplication(root.Application())
		win.SetDefaultSize(width, height)
		win.AddCSSClass("viewer")
		win.SetContent(w)
		w.close = win.Close
		control(win, w.keys())
		win.ConnectCloseRequest(func() bool { after(500, func() bool { w.free(); return false }); return false })
		d.Close()
		win.Present()
	}))
	w := windowOf(from)
	d.ConnectClosed(func() {
		if w != nil {
			w.refocus() // to write on, rather than on the picture clicked
		}
		after(500, func() bool { v.free(); return false }) // it fades out first
	})
	d.Present(from)
}

// free lets go of the picture: Go's garbage collector sees only a small object, not the many
// megabytes behind it.
func (v *viewer) free() {
	takeApart(v.scroll)
	v.pic.SetPaintable(nil)
	v.texture, v.step = nil, nil
	go runtime.GC()
}

func (v *viewer) controllers() {
	px, py := -1.0, -1.0
	motion := gtk.NewEventControllerMotion()
	motion.ConnectMotion(func(x, y float64) { px, py = x, y })
	control(v.scroll, motion)
	wheel := gtk.NewEventControllerScroll(gtk.EventControllerScrollVertical)
	wheel.SetPropagationPhase(gtk.PhaseCapture)
	wheel.ConnectScroll(func(_, dy float64) bool {
		v.zoom(v.now()*math.Pow(1.15, -dy), px, py)
		return true
	})
	control(v.scroll, wheel)
	pinch := gtk.NewGestureZoom()
	start := 1.0
	pinch.ConnectBegin(func(*gdk.EventSequence) { start = v.now() })
	pinch.ConnectScaleChanged(func(f float64) { v.zoom(start*f, px, py) })
	control(v.scroll, pinch)
	drag := gtk.NewGestureDrag()
	var fx, fy float64
	h, u := v.scroll.HAdjustment(), v.scroll.VAdjustment()
	drag.ConnectDragBegin(func(float64, float64) { fx, fy = h.Value(), u.Value() })
	drag.ConnectDragUpdate(func(dx, dy float64) { h.SetValue(fx - dx); u.SetValue(fy - dy) })
	control(v.scroll, drag)
	click := gtk.NewGestureClick()
	click.ConnectReleased(func(n int, x, y float64) {
		switch {
		case n != 2:
		case v.scale == 0 && v.fit() < 1:
			v.zoom(1, x, y)
		case v.scale == 0:
			v.zoom(2, x, y)
		default:
			v.zoom(0, x, y)
		}
	})
	control(v.scroll, click)
}

func (v *viewer) keys() *gtk.EventControllerKey {
	keys := gtk.NewEventControllerKey()
	keys.SetPropagationPhase(gtk.PhaseCapture) // before the arrows move the focus
	keys.ConnectKeyPressed(func(key, _ uint, mods gdk.ModifierType) bool {
		switch key {
		case gdk.KEY_plus, gdk.KEY_equal, gdk.KEY_KP_Add:
			v.zoom(v.now()*1.25, -1, -1)
		case gdk.KEY_minus, gdk.KEY_KP_Subtract:
			v.zoom(v.now()/1.25, -1, -1)
		case gdk.KEY_0, gdk.KEY_KP_0:
			v.zoom(0, -1, -1)
		case gdk.KEY_Left, gdk.KEY_Right:
			if v.step == nil || mods&(gdk.ControlMask|gdk.ShiftMask|gdk.AltMask) != 0 {
				return false
			}
			v.step(map[uint]int{gdk.KEY_Left: -1, gdk.KEY_Right: 1}[key])
		case gdk.KEY_Escape:
			v.close()
		case gdk.KEY_w:
			if mods&gdk.ControlMask == 0 {
				return false
			}
			v.close()
		default:
			return false
		}
		return true
	})
	return keys
}

// fit is the scale at which all of it shows.
func (v *viewer) fit() float64 {
	w, h := float64(v.scroll.Width()), float64(v.scroll.Height())
	if w <= 1 || h <= 1 { // not shown yet
		return 1
	}
	return min(1, w/v.w, h/v.h)
}

func (v *viewer) now() float64 {
	if v.scale == 0 {
		return v.fit()
	}
	return v.scale
}

// scaled is a picture drawn at another size.
func scaled(t gdk.Texturer, w, h float64) *gdk.Paintable {
	s := gtk.NewSnapshot()
	s.AppendTexture(t, graphene.RectAlloc().Init(0, 0, float32(w), float32(h)))
	return s.ToPaintable(graphene.NewSizeAlloc().Init(float32(w), float32(h)))
}

func (v *viewer) draw() {
	if v.texture == nil { // closed
		return
	}
	s := v.now()
	if s == v.shown {
		return
	}
	v.shown = s
	w, h := math.Max(1, math.Floor(v.w*s)), math.Max(1, math.Floor(v.h*s))
	v.pic.SetPaintable(scaled(v.texture, w, h))
	v.label.SetText(fmt.Sprintf("%.0f%%  ·  %.0f×%.0f", 100*s, v.w, v.h))
}

// zoom keeps the point at x, y of the window (-1: its middle) where it is. 0 shows all of it.
func (v *viewer) zoom(scale, x, y float64) {
	fit, old := v.fit(), v.now()
	if scale != 0 {
		scale = max(fit, min(maxScale, scale))
		if scale-fit < 1e-3 {
			scale = 0
		}
	}
	h, u := v.scroll.HAdjustment(), v.scroll.VAdjustment()
	if x < 0 {
		x, y = h.PageSize()/2, u.PageSize()/2
	}
	// The picture's point there.
	at := func(adj *gtk.Adjustment, p, size float64) float64 {
		return (adj.Value() + p - max(0, (adj.PageSize()-size*old)/2)) / old
	}
	ax, ay := at(h, x, v.w), at(u, y, v.h)
	v.scale = scale
	v.draw()
	s := v.now()
	after(10, func() bool { // once it has its new size
		h.SetValue(ax*s + max(0, (h.PageSize()-v.w*s)/2) - x)
		u.SetValue(ay*s + max(0, (u.PageSize()-v.h*s)/2) - y)
		return false
	})
}
