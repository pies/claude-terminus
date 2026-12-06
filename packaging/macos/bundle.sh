#!/bin/bash
# Makes "Claude Terminus.app" from a claude-terminus built on this Mac, with the GTK and libadwaita
# it links inside it (build-gtk.sh's in $GTK_PREFIX, for macOS 14), so it runs without Homebrew. Then signs it ad hoc and zips it.
# Usage: packaging/macos/bundle.sh <binary> <version> <zip>
# Needs: brew install dylibbundler librsvg adwaita-icon-theme hicolor-icon-theme
set -euo pipefail
binary=$1 version=$2 zip=$3
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
brew=$(brew --prefix)
gtk=${GTK_PREFIX:-$brew} # where GTK was built (build-gtk.sh), else Homebrew's
app="Claude Terminus.app"
rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources/share/glib-2.0/schemas" "$app/Contents/Frameworks"

cp "$binary" "$app/Contents/MacOS/claude-terminus"
# The libraries it links, and theirs, in Frameworks, found there.
dylibbundler -od -b -ns -x "$app/Contents/MacOS/claude-terminus" \
  -d "$app/Contents/Frameworks" -p @executable_path/../Frameworks/ > /dev/null

# GTK's settings (it stops without them) and the icons it draws.
cp -L "$gtk"/share/glib-2.0/schemas/org.gtk.*.xml "$app/Contents/Resources/share/glib-2.0/schemas/"
glib-compile-schemas "$app/Contents/Resources/share/glib-2.0/schemas"
mkdir -p "$app/Contents/Resources/share/icons"
cp -RL "$brew/share/icons/hicolor" "$app/Contents/Resources/share/icons/" # files, not links into Homebrew
mkdir -p "$app/Contents/Resources/share/icons/Adwaita"
cp -L "$brew/share/icons/Adwaita/index.theme" "$app/Contents/Resources/share/icons/Adwaita/"
cp -RL "$brew/share/icons/Adwaita/symbolic" "$app/Contents/Resources/share/icons/Adwaita/"

# The icon, from the app's SVG.
set_dir=$(mktemp -d)/AppIcon.iconset
mkdir -p "$set_dir"
for size in 16 32 128 256 512; do
  rsvg-convert -w $size -h $size "$root/data/local.pies.ClaudeTerminus.svg" -o "$set_dir/icon_${size}x${size}.png"
  rsvg-convert -w $((size * 2)) -h $((size * 2)) "$root/data/local.pies.ClaudeTerminus.svg" -o "$set_dir/icon_${size}x${size}@2x.png"
done
iconutil -c icns "$set_dir" -o "$app/Contents/Resources/AppIcon.icns"

oldest=14.0
cat > "$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>Claude Terminus</string>
  <key>CFBundleDisplayName</key><string>Claude Terminus</string>
  <key>CFBundleIdentifier</key><string>local.pies.ClaudeTerminus</string>
  <key>CFBundleExecutable</key><string>claude-terminus</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>$version</string>
  <key>CFBundleVersion</key><string>$version</string>
  <key>LSMinimumSystemVersion</key><string>$oldest</string>
  <key>LSApplicationCategoryType</key><string>public.app-category.developer-tools</string>
  <key>NSHighResolutionCapable</key><true/>
  <key>NSSupportsAutomaticGraphicsSwitching</key><true/>
</dict>
</plist>
PLIST

# Ad hoc: no Apple developer account. macOS asks once before it opens it (see README).
# Each program and library must run on the oldest macOS the app is for.
for f in "$app/Contents/MacOS/claude-terminus" "$app"/Contents/Frameworks/*; do
  minos=$(vtool -show-build "$f" 2>/dev/null | awk '/minos/ {print $2; exit}')
  if [ -n "$minos" ] && [ "$(printf '%s\n%s\n' "$minos" "$oldest" | sort -V | tail -1)" != "$oldest" ]; then
    echo "$f needs macOS $minos, newer than $oldest" >&2
    exit 1
  fi
done

# No link may lead out of the app.
if find "$app" -type l | while read -r l; do [ -e "$l" ] && [[ "$(readlink -f "$l")" == "$PWD/$app"* ]] || echo "$l"; done | grep -q .; then
  echo "links out of the app:" >&2; find "$app" -type l >&2; exit 1
fi
codesign --force --deep --sign - "$app"
codesign --verify --deep "$app"
ditto -c -k --keepParent "$app" "$zip"
echo "$zip: $(du -h "$zip" | cut -f1)"
