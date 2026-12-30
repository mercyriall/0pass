#!/bin/sh
set -eu
arch=${1:-$(go env GOARCH)}
case "$arch" in
  arm64) cpu=arm64 ;;
  amd64) cpu=x86_64 ;;
  *) echo "Unsupported macOS architecture: $arch" >&2; exit 1 ;;
esac

# Isolate Swift archives by build so architectures and cached cgo objects never mix.
build=$(mktemp -d)
trap 'rm -rf "$build"' EXIT
export MACOSX_DEPLOYMENT_TARGET=12.0
swiftc -parse-as-library -O -emit-library -static -target "$cpu-apple-macosx12.0" \
  internal/touchid/TouchID.swift -o "$build/libtouch.a"
runtime=$(swiftc -print-target-info | plutil -extract paths.runtimeResourcePath raw -o - -)
export CGO_LDFLAGS="-L$build -L$runtime/macosx"
GOARCH="$arch" CGO_ENABLED=1 go build -tags touchid -ldflags "${RELEASE_LDFLAGS:-}" -o "${2:-0pass}" .
