#!/bin/sh
# Builds Ocluso.app (SwiftUI menu-bar app) into ./build. macOS 14+.
# Usage: gui/build-app.sh [path/to/ocluso-cli-to-bundle]
set -eu
cd "$(dirname "$0")/.."
OUT=build/Ocluso.app
CLI=${1:-build/ocluso}
rm -rf "$OUT"
mkdir -p "$OUT/Contents/MacOS" "$OUT/Contents/Resources"
ARCH=$(uname -m)
swiftc -O -parse-as-library -target "$ARCH-apple-macos14.0" \
  -o "$OUT/Contents/MacOS/Ocluso" gui/Sources/*.swift
cp gui/AppIcon.icns "$OUT/Contents/Resources/"
if [ -x "$CLI" ]; then
  cp "$CLI" "$OUT/Contents/Resources/ocluso"
  touchid/build.sh "$OUT/Contents/Resources/ocluso-touch-id" # must sit next to the CLI
fi
cat > "$OUT/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleName</key><string>Ocluso</string>
  <key>CFBundleDisplayName</key><string>Ocluso</string>
  <key>CFBundleIdentifier</key><string>dev.ocluso.app</string>
  <key>CFBundleExecutable</key><string>Ocluso</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>0.4.1</string>
  <key>CFBundleVersion</key><string>1</string>
  <key>LSMinimumSystemVersion</key><string>14.0</string>
  <key>NSHighResolutionCapable</key><true/>
</dict></plist>
PLIST
codesign --force --deep --sign - "$OUT" >/dev/null 2>&1 || echo "warning: ad-hoc codesign failed" >&2
echo "built $OUT"
