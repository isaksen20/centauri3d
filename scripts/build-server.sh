#!/bin/sh
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
android_version=$(sed -n 's/.*android:versionName="\([0-9][0-9.]*\)".*/\1/p' android/AndroidManifest.xml)
version=${1:-"${android_version:?Fant ikke versjonsnummer i AndroidManifest.xml}-1"}
mkdir -p dist
for arch in amd64 arm64; do
    CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags="-s -w -X main.version=$version" \
        -o "dist/centauri3d-linux-$arch" ./server
done
