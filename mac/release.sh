#!/bin/sh
# Builds the Mac app, signs it, has Apple check it and zips it, ready to share.
# Needs a Developer ID certificate in the Keychain, and this once, to save your Apple login:
#   xcrun notarytool store-credentials sidetrack --team-id <your team>
# With more than one certificate, set MAC_CERTIFICATE to the full name or hash of one.
set -eu
cd "$(dirname "$0")/.."
version="$1"
certificate="${MAC_CERTIFICATE:-Developer ID Application}"
profile=sidetrack
arch=$(uname -m)
[ "$arch" = arm64 ] || arch=intel
zip="bin/sidetrack-mac-app-$arch.zip"
app=bin/release/Sidetrack.app # apart from bin/Sidetrack.app, which may be open
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

rm -f "$zip"
mkdir -p bin/release
./mac/build.sh "$version" "$app" "$certificate"
codesign --verify --deep --strict "$app"

ditto -c -k --keepParent "$app" "$work/upload.zip"
echo "Sending it to Apple. This often takes a few minutes."
xcrun notarytool submit "$work/upload.zip" --keychain-profile "$profile" --wait --output-format json > "$work/answer.json" || true
status=$(plutil -extract status raw -o - "$work/answer.json" 2>/dev/null) || status=
if [ "$status" != Accepted ]; then
    cat "$work/answer.json" >&2
    if id=$(plutil -extract id raw -o - "$work/answer.json" 2>/dev/null); then
        xcrun notarytool log "$id" --keychain-profile "$profile" >&2 || true
    fi
    echo "Apple didn't accept the app, so there's no zip." >&2
    exit 1
fi

# Attach Apple's answer, so the app also opens on a Mac that's offline.
xcrun stapler staple "$app"
spctl --assess --type execute --verbose "$app"
ditto -c -k --keepParent "$app" "$zip"
echo "Built $zip"
