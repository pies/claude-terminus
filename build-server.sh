#!/bin/sh
# Build terminus-server, the server without the app, for every kind of computer, into dist/ or the
# folder given. It needs Go only.
set -eu
cd "$(dirname "$0")"
to=${1:-dist}
mkdir -p "$to"
for kind in linux-x86_64 linux-aarch64 macos-arm64 macos-x86_64; do
  system=${kind%-*} arch=${kind#*-}
  [ "$system" = macos ] && system=darwin
  case $arch in x86_64) arch=amd64 ;; aarch64) arch=arm64 ;; esac
  CGO_ENABLED=0 GOOS=$system GOARCH=$arch go build -trimpath -ldflags=-s -o "$to/terminus-server-$kind" ./cmd/terminus-server
done
