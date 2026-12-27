#!/bin/sh
# Adds the signed Mac app to the draft release that CI made, then makes the release public.
# First push the tag, for example v0.2.0, and wait for CI to pass.
set -eu
cd "$(dirname "$0")/.."
version="$1"
tag="v$version"

stop() {
    echo "$1" >&2
    exit 1
}

echo "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$' || stop "Say which version: just version=0.2.0 publish"
[ -z "$(git status --porcelain)" ] || stop "Commit or put away your changes first, so the app matches $tag."
commit=$(git rev-parse --verify --quiet "$tag^{commit}") || stop "There's no tag $tag here."
[ "$(git rev-parse HEAD)" = "$commit" ] || stop "Switch to $tag first, so the app is built from it: git switch --detach $tag"
[ "$(git ls-remote origin "refs/tags/$tag" | cut -f 1)" = "$(git rev-parse "$tag")" ] || stop "The tag $tag on GitHub is missing or different. Push it first."
draft=$(gh release view "$tag" --json isDraft --jq .isDraft) || stop "There's no release $tag on GitHub yet. Wait for CI to pass."
[ "$draft" = true ] || stop "$tag is already public."

just version="$version" mac-release
gh release upload "$tag" bin/sidetrack-mac-app-arm64.zip --clobber
gh release edit "$tag" --draft=false
echo "Sidetrack $version is public."
