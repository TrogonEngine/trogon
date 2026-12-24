#!/usr/bin/env bash
# Exercise real builds in two paths and simulate a subsequent SDK commit.
# Check provenance against forged bundles and restore bundles from archives
# without network access where user namespaces allow it.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
store="$tmp/SDK store"
sdk=$PWD/packaging/sdk-tools.sh
# Stage from the checkout in the current directory.
stage() { bash packaging/sdk-tools.sh stage "$1"; }
use() { bash "$sdk" use "$store" "$1"; }
reject() { if "$@" >/dev/null 2>&1; then echo "unexpected success: $*" >&2; exit 1; fi; }
# refuse PATTERN COMMAND...: the command fails and its error names PATTERN.
refuse() {
  local pattern=$1 err
  shift
  if err=$("$@" 2>&1 >/dev/null); then echo "unexpected success: $*" >&2; exit 1; fi
  grep -Eq -- "$pattern" <<< "$err" || { echo "wrong error for $*, want $pattern: $err" >&2; exit 1; }
}

first=$(stage "$store")
[[ $(stage "$tmp/second") == "$first" ]]
[[ ! -e $store/current ]]
use "$first"
[[ ! -e $store/previous ]]
(cd tools/lint && go run ./cmd/sdkmatrix) | cmp - "$store/current/versions.json"
for tool in assetbake scenefmt toolcheck; do
  [[ -x $store/current/$tool ]]
  grep -Fq "github.com/trogonengine/trogon/cmd/$tool" "$store/current/build-info.txt"
done
report=$(bash "$sdk" verify "$store" "$first")
grep -Fq "provenance ok: 3 tools, revision $(git rev-parse HEAD)" <<< "$report"
go run ./cmd/toolcheck -revision "$(git rev-parse --short=12 HEAD)" "$store/$first" >/dev/null
refuse 'is not the required' go run ./cmd/toolcheck -revision 0000000 "$store/$first"

git clone -q . "$tmp/next"
cd "$tmp/next"
echo test > sdk-change.txt
reject stage "$store"
git add sdk-change.txt
git -c user.name=Test -c user.email=test@example.invalid commit -qm 'Exercise a different build'
next=$(stage "$store")
[[ $first != "$next" && $(readlink "$store/current") == "$first" ]]
use "$next"
[[ $(readlink "$store/current") == "$next" && $(readlink "$store/previous") == "$first" ]]
use "$first"
[[ $(readlink "$store/previous") == "$next" ]]
cp "$store/$next/versions.json" "$tmp/version-backup"
echo damaged >> "$store/$next/versions.json"
reject use "$next"
cp "$tmp/version-backup" "$store/$next/versions.json"
bash "$sdk" verify "$store" "$next" >/dev/null
cp "$store/$next/scenefmt" "$tmp/scenefmt-backup"
echo damaged >> "$store/$next/scenefmt"
refuse 'checksum mismatch' use "$next"
refuse 'SHA256SUMS does not match' "$store/$first/toolcheck" "$store/$next"
cp "$tmp/scenefmt-backup" "$store/$next/scenefmt"
reject use ../current
[[ $(readlink "$store/current") == "$first" ]]

# forge BASE EDIT...: copy a package, run EDIT in the copy, then rewrite its
# checksums so that only the provenance check can catch the change. Prints
# the forged package ID.
forge() {
  local base=$1 dir id
  shift
  dir=$(mktemp -d -- "$tmp/forge.XXXXXXXX")
  cp -p -- "$store/$base"/* "$dir/"
  (cd "$dir" && "$@")
  (cd "$dir" && sha256sum assetbake scenefmt toolcheck build-info.txt versions.json) > "$dir/SHA256SUMS"
  id=$(sha256sum < "$dir/SHA256SUMS" | cut -d' ' -f1)
  mv -T -- "$dir" "$store/$id"
  echo "$id"
}
buildinfo() { for tool in assetbake scenefmt toolcheck; do go version -m "$tool"; done > build-info.txt; }
swap() { cp -- "$1" scenefmt; }
# A binary from another revision, with and without its build-info.txt.
refuse 'build-info.txt does not match' use "$(forge "$first" swap "$store/$next/scenefmt")"
refuse "scenefmt: revision $(git rev-parse HEAD) differs" use "$(forge "$first" eval 'swap "$store/$next/scenefmt"; buildinfo')"
# A build of the right revision with uncommitted changes.
echo dirty > sdk-change.txt
GOWORK=off CGO_ENABLED=0 GOFLAGS='' GOAMD64=v1 go build -trimpath -o "$tmp/dirty/" ./cmd/scenefmt
git checkout -q -- sdk-change.txt
refuse 'vcs.modified="true"' use "$(forge "$next" eval 'swap "$tmp/dirty/scenefmt"; buildinfo')"
# A matrix that names other module versions or another toolchain.
refuse 'the matrix pins v9' use "$(forge "$next" sed -i 's/"v0[^"]*"/"v9.9.9"/' versions.json)"
refuse 'the matrix requires go1.0' use "$(forge "$next" sed -i 's/"toolchain": "[^"]*"/"toolchain": "go1.0"/' versions.json)"
[[ $(readlink "$store/current") == "$first" && $(readlink "$store/previous") == "$next" ]]

# Carry both packages as archives to a new store and restore them there.
cd "$tmp"
bash "$sdk" export "$store" "$first" first.tar
bash "$sdk" export "$store" "$next" next.tar
bash "$sdk" export "$store" "$first" again.tar
cmp first.tar again.tar
offline=()
if unshare -rn true 2>/dev/null; then
  offline=(unshare -rn)
  echo "Restoring without network access"
  if unshare -rn bash -c 'exec 3<>/dev/tcp/1.1.1.1/53' 2>/dev/null; then
    echo "network reachable inside unshare -rn" >&2
    exit 1
  fi
else
  echo "Skipping network isolation: unshare -rn is unavailable"
fi
restore="$tmp/restore"
run() { "${offline[@]}" bash "$sdk" "$@"; }
active() { [[ $(readlink "$restore/current") == "$1" ]]; }
cp next.tar bad.tar
printf 'X' | dd of=bad.tar bs=1 seek=4096 conv=notrunc status=none
refuse 'wrong package ID|checksum mismatch|provenance' run import "$restore" bad.tar "$next"
tar -cf extra.tar -C "$store/$next" SHA256SUMS assetbake scenefmt toolcheck build-info.txt versions.json -C "$tmp" bad.tar
refuse 'unexpected archive contents' run import "$restore" extra.tar "$next"
refuse 'wrong package ID' run import "$restore" first.tar "$next"
[[ -z $(ls -A "$restore") ]]
run import "$restore" first.tar "$first"
run import "$restore" next.tar "$next"
(umask 077 && bash "$sdk" export "$restore" "$first" round-trip.tar)
cmp first.tar round-trip.tar
run use "$restore" "$first"
run use "$restore" "$next"
run rollback "$restore"
active "$first"
run verify "$restore" "$first" >/dev/null
run rollback "$restore"
active "$next"
run verify "$restore" "$next" >/dev/null
echo damaged >> "$restore/$first/assetbake"
refuse 'checksum mismatch' run rollback "$restore"
active "$next"
[[ $(readlink "$restore/previous") == "$first" ]]
echo "Verified reproducibility, provenance, activation, offline restore and tamper rejection: $first"
