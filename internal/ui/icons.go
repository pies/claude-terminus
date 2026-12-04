package ui

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

//go:embed icons/*.svg
var icons embed.FS

// addIcons puts the app's own icons where GTK finds them: it reads them from files only.
func addIcons() {
	cache, err := os.UserCacheDir()
	if err != nil {
		return
	}
	root := filepath.Join(cache, "claude-terminus", "icons")
	dir := filepath.Join(root, "hicolor", "scalable", "actions")
	err = os.MkdirAll(dir, 0o755)
	files, _ := icons.ReadDir("icons")
	for _, f := range files {
		data, _ := icons.ReadFile("icons/" + f.Name())
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, f.Name()), data, 0o644)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "claude-terminus: icons:", err)
	}
	gtk.IconThemeGetForDisplay(gdk.DisplayGetDefault()).AddSearchPath(root)
}
