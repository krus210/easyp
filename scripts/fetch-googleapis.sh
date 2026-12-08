#!/bin/sh
# Usage: fetch-googleapis.sh COMMIT DIR
# Makes DIR a shallow checkout of googleapis at COMMIT; an existing checkout
# of that commit is reused, anything else in DIR is replaced.
set -eu

commit=$1
dir=$2

if [ "$(git -C "$dir" rev-parse HEAD 2>/dev/null || true)" = "$commit" ]; then
	exit 0
fi
rm -rf "$dir"
mkdir -p "$dir"
git -C "$dir" init -q
git -C "$dir" fetch -q --depth 1 https://github.com/googleapis/googleapis "$commit"
git -C "$dir" -c advice.detachedHead=false checkout -q FETCH_HEAD
