#!/bin/sh
# Build Terminus (unless this is a downloaded build) and add it to the current user's apps.
# It runs from this folder.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
data="${XDG_DATA_HOME:-$HOME/.local/share}"
if [ -f "$here/main.go" ]; then
  "$here/build.sh" -o "$here/terminus" .
fi
mkdir -p "$data/applications" "$data/icons/hicolor/scalable/apps" "$HOME/.local/bin"
cp "$here/data/local.pies.Terminus.svg" "$data/icons/hicolor/scalable/apps/"
cat > "$data/applications/local.pies.Terminus.desktop" <<DESKTOP
[Desktop Entry]
Name=Terminus
Comment=Claude Code sessions in tabs
Keywords=claude;ai;code;session;
Exec="$here/terminus"
Icon=local.pies.Terminus
Type=Application
Categories=GNOME;GTK;Development;
StartupNotify=true
X-GNOME-UsesNotifications=true
Actions=new-window;

[Desktop Action new-window]
Name=New Window
Exec="$here/terminus" -new-window
DESKTOP
ln -sfn "$here/terminus" "$HOME/.local/bin/terminus" # "terminus todo …" and "terminus mcp"
# It was called Claude Terminus until 2.0: what still knows the old name finds this one.
if [ -e "$here/claude-terminus" ]; then ln -sfn terminus "$here/claude-terminus"; fi
if [ -L "$HOME/.local/bin/claude-terminus" ]; then ln -sfn "$here/terminus" "$HOME/.local/bin/claude-terminus"; fi
rm -f "$data/applications/local.pies.ClaudeTerminus.desktop" "$data/icons/hicolor/scalable/apps/local.pies.ClaudeTerminus.svg"
gtk-update-icon-cache -f -t -q "$data/icons/hicolor" 2>/dev/null || true
update-desktop-database -q "$data/applications" 2>/dev/null || true
echo "Installed. Start Terminus from the app grid, or with terminus."
