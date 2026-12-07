package ui

import (
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// copiedNote is a window's small "Copied to clipboard" note, shown for a moment after a copy.
type copiedNote struct {
	l     *gtk.Label
	shown int // counts the copies, so that the last one decides when it goes
}

// copiedNotes are the windows' notes, by window.
var copiedNotes = map[uintptr]*copiedNote{}

// newCopiedNote puts the note over a window's content, hidden.
func newCopiedNote(w *Window, content gtk.Widgetter) *gtk.Overlay {
	overlay := gtk.NewOverlay()
	overlay.SetChild(content)
	l := label("Copied to clipboard", "copied-note")
	l.SetHAlign(gtk.AlignCenter)
	l.SetVAlign(gtk.AlignEnd)
	l.SetMarginBottom(84) // above the prompt and the bar under it
	l.SetCanTarget(false)
	overlay.AddOverlay(l)
	copiedNotes[glib.InternObject(w).Native()] = &copiedNote{l: l}
	return overlay
}

// copyText puts text on the clipboard, and says so in the window of from.
func copyText(from gtk.Widgetter, text string) {
	gtk.BaseWidget(from).Clipboard().SetText(text)
	root := gtk.BaseWidget(from).Root()
	if root == nil {
		return
	}
	n := copiedNotes[glib.InternObject(root).Native()]
	if n == nil {
		return
	}
	n.shown++
	shown := n.shown
	n.l.AddCSSClass("shown")
	after(1100, func() bool {
		if n.shown == shown {
			n.l.RemoveCSSClass("shown")
		}
		return false
	})
}
