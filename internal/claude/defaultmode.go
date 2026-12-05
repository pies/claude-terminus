package claude

import "path/filepath"

// DefaultMode is the permission mode Claude Code starts in, in this folder: permissions.defaultMode
// from its settings, the local ones before the project's before the user's; "default" without it.
func DefaultMode(cwd string) string {
	for _, path := range []string{
		filepath.Join(cwd, ".claude", "settings.local.json"),
		filepath.Join(cwd, ".claude", "settings.json"),
		filepath.Join(mainDir, "settings.json"),
	} {
		var s struct {
			Permissions struct {
				DefaultMode string `json:"defaultMode"`
			} `json:"permissions"`
		}
		if ReadJSON(path, &s) && s.Permissions.DefaultMode != "" {
			return s.Permissions.DefaultMode
		}
	}
	return "default"
}
