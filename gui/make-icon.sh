#!/bin/sh
# Regenerates gui/AppIcon.icns from gui/Sources/Brand.swift. Only needed when the logo changes.
set -eu
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/AppIcon.iconset"
swiftc -o "$tmp/icon" gui/icon/main.swift gui/Sources/Brand.swift
"$tmp/icon" "$tmp/AppIcon.iconset"
iconutil -c icns -o gui/AppIcon.icns "$tmp/AppIcon.iconset"
echo "wrote gui/AppIcon.icns"
