// Package project has the settings of projects: windows with a name.
package project

import (
	"path/filepath"
	"slices"
	"strings"
)

// Project is a named window's settings.
type Project struct {
	Name     string   `json:"name"`
	Icon     string   `json:"icon,omitempty"`   // an emoji, or Mascot
	Folder   string   `json:"folder,omitempty"` // of new tabs
	Account  string   `json:"account,omitempty"`
	Sessions []string `json:"sessions,omitempty"` // opened in it, the latest last
	Todo     string   `json:"todo,omitempty"`     // a to-do list of its own: the file
	Browser  string   `json:"browser,omitempty"`  // for links: an app's id; "": as in Preferences
	// AWS Vault: nil and "" are as the app has it.
	Vault        *bool  `json:"vault,omitempty"`
	VaultCommand string `json:"vault_command,omitempty"`
}

// Mascot is the Ninozaur as an icon: a picture of the app, which a text cannot show.
const Mascot = "icon:ct-ninozaur"

const kept = 300 // sessions a project remembers

// Label is the name with the emoji before it.
func (p *Project) Label() string {
	if p.Icon == "" || p.Icon == Mascot {
		return p.Name
	}
	return p.Icon + " " + p.Name
}

// Remember keeps a session as one of the project's, wherever its folder is.
func (p *Project) Remember(id string) {
	if id == "" || slices.Contains(p.Sessions, id) {
		return
	}
	p.Sessions = append(p.Sessions, id)
	p.Sessions = p.Sessions[max(0, len(p.Sessions)-kept):]
}

// Has says whether a session is the project's: opened in it, or in its folder or below.
// Without a folder or sessions every session is.
func (p *Project) Has(id, cwd string) bool {
	if p == nil || p.Folder == "" && len(p.Sessions) == 0 || slices.Contains(p.Sessions, id) {
		return true
	}
	if p.Folder == "" || cwd == "" {
		return false
	}
	rel, err := filepath.Rel(p.Folder, cwd)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}
