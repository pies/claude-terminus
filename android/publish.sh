#!/bin/bash
# Builds the Android app and puts it where the server gives it to the paired phones: they show
# "An update of this app is ready" within a minute, or once they are connected again.
#   publish.sh          tests, builds and publishes
#   publish.sh --usb    and installs it on the phone at the USB cable (for the first time)
set -euo pipefail
cd "$(dirname "$0")"
[ -n "${JAVA_HOME:-}" ] || { [ -d /usr/lib/jvm/java-21-openjdk-amd64 ] && export JAVA_HOME=/usr/lib/jvm/java-21-openjdk-amd64; }
code=$(($(date +%s) / 60))
built=$(LC_ALL=C date '+%-d %b %H:%M')
./gradlew --console=plain -q -Pcode=$code -Pbuilt="$built" :app:testDebugUnitTest :app:assembleRelease </dev/null
version="$(sed -n 's/^ *versionName = "\([^"]*\)".*/\1/p' app/build.gradle.kts) ($built)"
dir="${XDG_DATA_HOME:-$HOME/.local/share}/terminus/android"
mkdir -p "$dir"
cp app/build/outputs/apk/release/app-release.apk "$dir/new.apk"
mv "$dir/new.apk" "$dir/terminus.apk"
printf '{"code":%s,"version":"%s"}\n' "$code" "$version" > "$dir/new.json"
mv "$dir/new.json" "$dir/terminus.json"
echo "published $version ($code), $(du -h "$dir/terminus.apk" | cut -f1)"
if [ "${1:-}" = --usb ]; then
  "${ANDROID_HOME:-$HOME/Android/Sdk}/platform-tools/adb" -d install -r "$dir/terminus.apk"
fi
