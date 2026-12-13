#!/usr/bin/env bash
# Exercise real builds in two paths and simulate a subsequent SDK commit.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
store="$tmp/SDK store"
stage() { bash packaging/sdk-tools.sh stage "$1"; }
use() { bash packaging/sdk-tools.sh use "$store" "$1"; }
reject() { if "$@" >/dev/null 2>&1; then echo "unexpected success: $*" >&2; exit 1; fi; }

first=$(stage "$store")
[[ $(stage "$tmp/second") == "$first" ]]
[[ ! -e $store/current ]]
use "$first"
bash packaging/plugins.sh matrix | cmp - "$store/current/versions.json"
for tool in assetbake scenefmt; do
  [[ -x $store/current/$tool ]]
  grep -Fq "github.com/trogonengine/trogon/cmd/$tool" "$store/current/build-info.txt"
done
bash packaging/sdk-tools.sh verify "$store" "$first"

git clone -q --local . "$tmp/next"
cd "$tmp/next"
echo test > sdk-change.txt
reject stage "$store"
git add sdk-change.txt
git -c user.name=Test -c user.email=test@example.invalid commit -qm 'Exercise a different build'
next=$(stage "$store")
[[ $first != "$next" && $(readlink "$store/current") == "$first" ]]
use "$next"
[[ $(readlink "$store/current") == "$next" ]]
use "$first"
cp "$store/$next/versions.json" "$tmp/version-backup"
echo damaged >> "$store/$next/versions.json"
reject use "$next"
cp "$tmp/version-backup" "$store/$next/versions.json"
bash packaging/sdk-tools.sh verify "$store" "$next"
echo damaged >> "$store/$next/scenefmt"
reject use "$next"
reject use ../current
[[ $(readlink "$store/current") == "$first" ]]
echo "Verified reproducibility, activation, rollback and tamper rejection: $first"
