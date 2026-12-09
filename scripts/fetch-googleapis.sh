#!/bin/sh
# Usage: fetch-googleapis.sh COMMIT DIR
# Makes DIR a shallow checkout of googleapis at COMMIT. An existing checkout
# of that commit is reused. A missing or empty DIR gets a new checkout,
# prepared in a temporary directory next to DIR and moved into place. Any
# other DIR is left untouched and the script fails.
# GOOGLEAPIS_REPO overrides the repository URL.
set -eu

commit=$1
dir=$2
repo=${GOOGLEAPIS_REPO:-https://github.com/googleapis/googleapis}

if [ "$(git -C "$dir" rev-parse HEAD 2>/dev/null || true)" = "$commit" ]; then
	exit 0
fi
if [ -e "$dir" ] && { [ ! -d "$dir" ] || [ -n "$(ls -A "$dir")" ]; }; then
	echo "fetch-googleapis.sh: $dir is not a googleapis checkout of $commit and not empty; remove it or set GOOGLEAPIS_DIR to another directory" >&2
	exit 1
fi

parent=$(dirname "$dir")
mkdir -p "$parent"
tmp=$(mktemp -d "$parent/.googleapis.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
git -C "$tmp" init -q
git -C "$tmp" fetch -q --depth 1 "$repo" "$commit"
git -C "$tmp" -c advice.detachedHead=false checkout -q FETCH_HEAD
if [ -d "$dir" ]; then
	rmdir "$dir"
fi
mv "$tmp" "$dir"
trap - EXIT
