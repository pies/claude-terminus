#!/bin/sh
# Build ./claude-terminus. The first build compiles the GTK bindings, which takes a while.
set -eu
cd "$(dirname "$0")"
if ! pkg-config --exists gtk4; then
  echo "GTK 4's development files are missing. Debian/Ubuntu: sudo apt install libgtk-4-dev;" >&2
  echo "Fedora: sudo dnf install gtk4-devel; Arch: sudo pacman -S gtk4" >&2
  exit 1
fi
if ! pkg-config --exists libadwaita-1 gobject-introspection-1.0; then
  # Debian and Ubuntu: get them into .sysroot without root (see setup-headers.sh).
  command -v dpkg-architecture >/dev/null || {
    echo "Install libadwaita's and GObject Introspection's development files (libadwaita-devel gobject-introspection-devel)." >&2
    exit 1
  }
  [ -d .sysroot/usr ] || ./setup-headers.sh
  export PKG_CONFIG_PATH="$PWD/.sysroot/usr/lib/$(dpkg-architecture -qDEB_HOST_MULTIARCH)/pkgconfig"
fi
exec go build "$@"
