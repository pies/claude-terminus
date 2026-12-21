#!/bin/bash
# Builds GTK, libadwaita and the libraries under them from their releases, for macOS 14 and
# later, into one folder. Homebrew only has them for the macOS it runs on and later.
# Usage: packaging/macos/build-gtk.sh <prefix>
# Needs: brew install meson ninja pkgconf (tools only: nothing of Homebrew's goes into the app)
set -euo pipefail
prefix=$1
export MACOSX_DEPLOYMENT_TARGET=${MACOSX_DEPLOYMENT_TARGET:-14.0}
# Only our own libraries (Homebrew's are for a newer macOS), and stand-ins for macOS's own.
here=$(cd "$(dirname "$0")" && pwd)
export PKG_CONFIG_LIBDIR="$prefix/lib/pkgconfig:$prefix/share/pkgconfig:$here/pkgconfig"
export PKG_CONFIG_PATH=
export PATH="$prefix/bin:$PATH"
work=$(mktemp -d)
# Meson also asks CMake, which finds Homebrew's libraries (its libtiff, there for librsvg) past
# any setting: a cmake that is not there makes Meson look only with pkg-config.
mkdir -p "$work/bin"
printf '#!/bin/sh\nexit 1\n' > "$work/bin/cmake"
chmod +x "$work/bin/cmake"
export PATH="$work/bin:$PATH"

# name, release, then its meson options
build() {
  local name=$1 url=$2
  shift 2
  echo "::group::$name"
  (
    cd "$work"
    curl -fsSL -o "${url##*/}" "$url"
    tar xf "${url##*/}"
    cd "$(tar tf "${url##*/}" | head -1 | cut -d/ -f1)"
    # Our fixes, in patches/<name>-*.patch
    for p in "$here/patches/$name"-*.patch; do
      [ -e "$p" ] && patch -p1 --forward < "$p"
    done
    meson setup _build --prefix="$prefix" --libdir=lib --buildtype=release \
      --wrap-mode=default -Ddefault_library=shared "$@"
    meson compile -C _build
    meson install -C _build
  )
  echo "::endgroup::"
}

gnome=https://download.gnome.org/sources

build glib $gnome/glib/2.90/glib-2.90.2.tar.xz \
  -Dtests=false -Dintrospection=disabled -Dnls=disabled -Dman-pages=disabled \
  -Ddocumentation=false -Dsysprof=disabled -Dlibelf=disabled -Ddtrace=disabled

build fribidi https://github.com/fribidi/fribidi/releases/download/v1.0.18/fribidi-1.0.18.tar.xz \
  -Ddocs=false -Dtests=false -Dbin=false

build harfbuzz https://github.com/harfbuzz/harfbuzz/releases/download/15.2.0/harfbuzz-15.2.0.tar.xz \
  -Dglib=enabled -Dgobject=disabled -Dcairo=disabled -Dfreetype=disabled -Dcoretext=enabled \
  -Dicu=disabled -Dgraphite2=disabled -Dchafa=disabled -Dpng=disabled -Dzlib=disabled \
  -Dsubset=enabled -Dtests=disabled -Ddocs=disabled -Dintrospection=disabled \
  -Dutilities=disabled -Dbenchmark=disabled -Draster=disabled -Dvector=disabled -Dgpu=disabled

# cairo brings pixman and libpng along.
build cairo https://cairographics.org/releases/cairo-1.18.6.tar.xz \
  -Dquartz=enabled -Dxlib=disabled -Dxcb=disabled -Dxlib-xcb=disabled -Dfontconfig=disabled \
  -Dfreetype=disabled -Dpng=enabled -Dzlib=enabled -Dglib=enabled -Dtests=disabled \
  -Dlzo=disabled -Dspectre=disabled -Dsymbol-lookup=disabled -Dgtk2-utils=disabled \
  -Ddwrite=disabled -Dtee=disabled -Dgtk_doc=false

# Pango draws with macOS's own fonts (CoreText), not fontconfig.
build pango $gnome/pango/1.59/pango-1.59.0.tar.xz \
  -Dintrospection=disabled -Dfontconfig=disabled -Dfreetype=disabled -Dxft=disabled \
  -Dlibthai=disabled -Dsysprof=disabled -Dcairo=enabled -Ddocumentation=false \
  -Dman-pages=false -Dbuild-testsuite=false -Dbuild-examples=false

build graphene $gnome/graphene/1.10/graphene-1.10.8.tar.xz \
  -Dtests=false -Dinstalled_tests=false -Dintrospection=disabled -Dgobject_types=true -Dgtk_doc=false

build libepoxy $gnome/libepoxy/1.5/libepoxy-1.5.10.tar.xz \
  -Dtests=false -Dx11=false -Dglx=no -Degl=no -Ddocs=false

# It brings libjpeg-turbo along.
build gdk-pixbuf $gnome/gdk-pixbuf/2.44/gdk-pixbuf-2.44.8.tar.xz \
  -Dpng=enabled -Djpeg=enabled -Dtiff=disabled -Dgif=disabled -Dglycin=disabled \
  -Dothers=disabled -Dintrospection=disabled -Dman=false -Ddocumentation=false -Dtests=false \
  -Dinstalled_tests=false -Dgio_sniffing=false -Dthumbnailer=disabled -Dbuiltin_loaders=png,jpeg

# It brings libtiff along. Patched: fast typing (keys sent within one millisecond, as tools that
# type for you do) came out garbled, each key handled as the first of them.
build gtk $gnome/gtk/4.24/gtk-4.24.2.tar.xz \
  -Dx11-backend=false -Dwayland-backend=false -Dbroadway-backend=false -Dmacos-backend=true \
  -Dmedia-gstreamer=disabled -Dprint-cpdb=disabled -Dprint-cups=disabled -Dvulkan=disabled \
  -Dcloudproviders=disabled -Dsysprof=disabled -Dtracker=disabled -Dcolord=disabled \
  -Daccesskit=disabled -Dintrospection=disabled -Ddocumentation=false -Dman-pages=false \
  -Dscreenshots=false -Dbuild-demos=false -Dbuild-testsuite=false -Dbuild-examples=false \
  -Dbuild-tests=false

# It brings ministream along.
build libadwaita $gnome/libadwaita/1.10/libadwaita-1.10.0.tar.xz \
  -Dintrospection=disabled -Dvapi=false -Ddocumentation=false -Dtests=false -Dexamples=false

rm -rf "$work"

# Each library may only link ours and the system's.
bad=$(for f in "$prefix"/lib/*.dylib; do otool -L "$f" | tail -n +2 | awk -v f="$f" '$1 !~ "^(/usr/lib/|/System/|@rpath/|'"$prefix"'/)" {print f ": " $1}'; done)
if [ -n "$bad" ]; then
  echo "linked outside $prefix:" >&2; echo "$bad" >&2; exit 1
fi
echo "GTK for macOS $MACOSX_DEPLOYMENT_TARGET is in $prefix"
