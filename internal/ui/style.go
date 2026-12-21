package ui

import (
	_ "embed"
	"fmt"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
)

//go:embed style.css
var css string

// Style is the look shared by all windows.
type Style struct {
	Family string  // "" follows GNOME's monospace font
	Size   float64 // in points
	Zoom   float64
	font   *gtk.CSSProvider
}

// NewStyle loads the stylesheet and follows the system's dark mode and font.
func NewStyle() *Style {
	s := &Style{Size: 12, Zoom: 1, font: gtk.NewCSSProvider()}
	display := gdk.DisplayGetDefault()
	base := gtk.NewCSSProvider()
	base.LoadFromString(css)
	gtk.StyleContextAddProviderForDisplay(display, base, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
	gtk.StyleContextAddProviderForDisplay(display, s.font, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION+1)
	adw.StyleManagerGetDefault().NotifyProperty("dark", s.Apply)
	if iface != nil {
		iface.ConnectChanged(func(key string) {
			if key == "monospace-font-name" || key == "font-name" {
				s.Apply()
			}
		})
	}
	s.Apply()
	return s
}

// iface is GNOME's interface settings; nil where they are not installed (macOS), as GSettings
// would stop the app for a schema it does not know.
var iface = func() *gio.Settings {
	if mac { // (GLib may have no schemas at all there, which its lookup does not take)
		return nil
	}
	if src := gio.SettingsSchemaSourceGetDefault(); src != nil && src.Lookup("org.gnome.desktop.interface", true) != nil {
		return gio.NewSettings("org.gnome.desktop.interface")
	}
	return nil
}()

// ifaceString is a GNOME interface setting, "" without them.
func ifaceString(key string) string {
	if iface == nil {
		return ""
	}
	return iface.String(key)
}

func (s *Style) family() string {
	if s.Family != "" {
		return s.Family
	}
	if f := pango.FontDescriptionFromString(ifaceString("monospace-font-name")).Family(); f != "" {
		return f
	}
	return "Monospace"
}

// SetZoom changes the size of every conversation's text.
func (s *Style) SetZoom(z float64) {
	s.Zoom = min(4, max(0.3, z))
	s.Apply()
}

// Apply sets the font and the colours, which are a terminal's, a little softer than GTK's.
func (s *Style) Apply() {
	plain := strings.NewReplacer(`\`, "", `"`, "")
	family := plain.Replace(s.family())
	other := pango.FontDescriptionFromString(ifaceString("font-name")) // of the rest of the app
	otherSize := float64(other.Size()) / pango.SCALE
	if otherSize <= 0 {
		otherSize = 11
	}
	size := s.Size * s.Zoom
	font := pango.NewFontDescription()
	font.SetFamily(family)
	font.SetSize(int(size * pango.SCALE))
	layout := gtk.NewLabel("").CreatePangoLayout("0")
	layout.SetFontDescription(font)
	_, row := layout.PixelSize() // lines are spaced as in the terminal
	fg, bg := "#171421", "#ffffff"
	if adw.StyleManagerGetDefault().Dark() {
		fg, bg = "#deddda", "#1e1e1e"
	}
	s.font.LoadFromString(fmt.Sprintf(`
.conversation, .conversation .conv-code, .conversation textview.side-mono, .conversation textview.file-text { font-family: "%s"; }
.conversation { font-size: %.1fpt; background-color: %s; }
.conversation .conv-list, .conversation .conv-prompt, .conversation .conv-entry { color: %s; }
.conversation .conv-text { line-height: %dpx; }
.conversation .session-bar, .conversation .task-bar { font-family: "%s"; font-size: %.1fpt; }`, family, size, bg, fg, row, plain.Replace(other.Family()), otherSize*0.92))
	realignMono()
}
