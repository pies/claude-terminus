#!/bin/sh
# Build ./claude-terminus. The first build compiles the GTK bindings, which takes a while.
set -eu
cd "$(dirname "$0")"
if ! pkg-config --exists libadwaita-1 gobject-introspection-1.0; then
  [ -d .sysroot/usr ] || ./setup-headers.sh
  export PKG_CONFIG_PATH="$PWD/.sysroot/usr/lib/x86_64-linux-gnu/pkgconfig"
fi
exec go build "$@"
