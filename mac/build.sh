#!/bin/sh
# Builds bin/Sidetrack.app for this Mac: the menu, with bin/sidetrack inside.
set -eu
cd "$(dirname "$0")/.."
version="$1"
app=bin/Sidetrack.app
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

rm -rf "$app"
# Mac disks ignore case, so sidetrack can't sit beside Sidetrack in MacOS.
mkdir -p "$app/Contents/MacOS" "$app/Contents/Helpers" "$app/Contents/Resources" "$work/Sidetrack.iconset"
cp mac/Info.plist "$app/Contents/Info.plist"
cp LICENSE THIRD_PARTY_NOTICES.txt "$app/Contents/Resources/"
plutil -replace CFBundleShortVersionString -string "$version" "$app/Contents/Info.plist"
cp bin/sidetrack "$app/Contents/Helpers/sidetrack"

for size in 16 32 128 256; do
    sips -z $size $size web/public/icon-512.png --out "$work/Sidetrack.iconset/icon_${size}x${size}.png" >/dev/null
    double=$((size * 2))
    sips -z $double $double web/public/icon-512.png --out "$work/Sidetrack.iconset/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns "$work/Sidetrack.iconset" -o "$app/Contents/Resources/Sidetrack.icns"

swiftc -O -swift-version 5 -target "$(uname -m)-apple-macos14.0" mac/Sidetrack.swift -o "$app/Contents/MacOS/Sidetrack"
# Apple Silicon only runs signed programs. "-" signs for this Mac, without a certificate.
codesign --force --sign - "$app/Contents/Helpers/sidetrack"
codesign --force --sign - "$app"
echo "Built $app"
