package ui

import (
	"context"
	"slices"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// browsers are the apps that open web links, each name once.
func browsers() (out []*gio.AppInfo) {
	var names []string
	for _, app := range gio.AppInfoGetAllForType("x-scheme-handler/https") {
		if !slices.Contains(names, app.Name()) {
			names = append(names, app.Name())
			out = append(out, app)
		}
	}
	return out
}

// browserFor is the browser chosen for links in a widget's window: by its project, or in
// Preferences; "" for GNOME's default.
func browserFor(from gtk.Widgetter) string {
	if theApp == nil {
		return ""
	}
	if from != nil {
		if w := windowOf(from); w != nil && w.project != nil && w.project.Browser != "" {
			return w.project.Browser
		}
	}
	return theApp.browser
}

// openLink opens a web link in the chosen browser.
func openLink(uri string, from gtk.Widgetter) {
	if id := browserFor(from); id != "" {
		for _, app := range gio.AppInfoGetAllForType("x-scheme-handler/https") {
			if app.ID() == id {
				if err := app.LaunchURIs([]string{uri}, nil); err == nil {
					return
				} else {
					warn("cannot open a link in "+app.Name(), err)
				}
			}
		}
	}
	var parent *gtk.Window
	if from != nil {
		parent, _ = gtk.BaseWidget(from).Root().CastType(gtk.GTypeWindow).(*gtk.Window)
	}
	gtk.NewURILauncher(uri).Launch(context.Background(), parent, nil)
}

// browserRow chooses a browser; the first choice is none, called what.
func browserRow(what, now string, set func(id string)) *adw.ComboRow {
	ids, names := []string{""}, []string{what}
	for _, app := range browsers() {
		ids, names = append(ids, app.ID()), append(names, app.Name())
	}
	if now != "" && !slices.Contains(ids, now) {
		ids, names = append(ids, now), append(names, now+" (not installed)")
	}
	row := adw.NewComboRow()
	row.SetTitle("Browser for links")
	row.SetModel(gtk.NewStringList(names))
	row.SetSelected(uint(max(0, slices.Index(ids, now))))
	row.NotifyProperty("selected", func() {
		if i := int(row.Selected()); i < len(ids) {
			set(ids[i])
		}
	})
	return row
}
