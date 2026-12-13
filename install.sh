#!/bin/sh
# Build Claude Terminus (unless this is a downloaded build) and add it to the current user's apps.
# It runs from this folder.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
data="${XDG_DATA_HOME:-$HOME/.local/share}"
if [ -f "$here/main.go" ]; then
  "$here/build.sh" -o "$here/claude-terminus" .
fi
mkdir -p "$data/applications" "$data/icons/hicolor/scalable/apps" "$HOME/.local/bin"
cp "$here/data/local.pies.ClaudeTerminus.svg" "$data/icons/hicolor/scalable/apps/"
cat > "$data/applications/local.pies.ClaudeTerminus.desktop" <<DESKTOP
[Desktop Entry]
Name=Claude Terminus
Comment=Claude Code sessions in tabs
Keywords=claude;ai;code;session;
Exec="$here/claude-terminus"
Icon=local.pies.ClaudeTerminus
Type=Application
Categories=GNOME;GTK;Development;
StartupNotify=true
X-GNOME-UsesNotifications=true
Actions=new-window;

[Desktop Action new-window]
Name=New Window
Exec="$here/claude-terminus" -new-window
DESKTOP
ln -sfn "$here/claude-terminus" "$HOME/.local/bin/claude-terminus"
ln -sfn "$here/claude-terminus" "$HOME/.local/bin/terminus" # "terminus todo …" and "terminus mcp"
gtk-update-icon-cache -f -t -q "$data/icons/hicolor" 2>/dev/null || true
update-desktop-database -q "$data/applications" 2>/dev/null || true
echo "Installed. Start Claude Terminus from the app grid, or with claude-terminus."
