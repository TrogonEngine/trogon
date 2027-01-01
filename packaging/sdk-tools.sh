#!/usr/bin/env bash
# Stage, carry or select a local Linux SDK tool bundle on a trusted local
# filesystem. Only stage needs Git and Go; the other commands use Bash,
# coreutils, cmp and tar, and never touch the network.
set -euo pipefail
die() { echo "sdk-tools: $*" >&2; exit 1; }
case "${1:-}:$#" in
  stage:2|rollback:2|verify:3|use:3|export:4|import:4) ;;
  *) die "usage: $0 stage STORE | {verify|use} STORE PACKAGE_ID | rollback STORE
       | export STORE PACKAGE_ID ARCHIVE | import STORE ARCHIVE PACKAGE_ID" ;;
esac
[[ -n $2 ]] || die "missing store path"
if [[ $1 == stage || $1 == import ]]; then mkdir -p -- "$2"; fi
store=$(realpath -e -- "$2")
[[ -d $store ]] || die "invalid store"
scratch() {
  tmp=$(mktemp -d -- "$store/.stage.XXXXXXXX")
  trap 'rm -rf -- "$tmp"' EXIT
}

# Hash the same names in the same order on every path. Never take a
# filename from a downloaded checksum list, and run nothing from a package
# before its checksums match the trusted ID.
names=(assetbake scenefmt toolcheck build-info.txt versions.json)
checksums() { (cd "$1" && sha256sum -- "${names[@]}"); }
digest() { sha256sum < "$1" | cut -d' ' -f1; }
valid_id() { [[ $1 =~ ^[0-9a-f]{64}$ ]] || die "invalid package ID"; }
# verify_dir DIR ID [REVISION]: check the checksums, then the provenance of
# every tool with the package's own, now verified, toolcheck.
verify_dir() {
  local dir=$1
  [[ -d $dir && ! -L $dir ]] || die "missing package"
  for file in SHA256SUMS "${names[@]}"; do
    [[ -f $dir/$file && ! -L $dir/$file ]] || die "invalid package file: $file"
  done
  [[ $(digest "$dir/SHA256SUMS") == "$2" ]] || die "wrong package ID"
  checksums "$dir" | cmp -s - "$dir/SHA256SUMS" || die "checksum mismatch"
  [[ -x $dir/assetbake && -x $dir/scenefmt && -x $dir/toolcheck ]] || die "missing executable"
  "$dir/toolcheck" ${3:+-revision "$3"} "$dir" || die "provenance check failed"
}
verify() { valid_id "$1"; verify_dir "$store/$1" "$@"; }
# relink NAME ID: point NAME at a package without a moment where it is missing.
relink() {
  [[ -L $store/$1 || ! -e $store/$1 ]] || die "$1 is not a link"
  ln -s -- "$2" "$tmp/$1"
  mv -Tf -- "$tmp/$1" "$store/$1"
}
# activate ID: switch current to a verified package and remember the old one.
activate() {
  verify "$1" >/dev/null
  scratch
  local old=
  if [[ -L $store/current ]]; then old=$(readlink -- "$store/current"); fi
  if [[ -n $old && $old != "$1" ]]; then relink previous "$old"; fi
  relink current "$1"
}

case $1 in
  verify) verify "$3"; exit 0 ;;
  use) activate "$3"; exit 0 ;;
  rollback)
    [[ -L $store/previous ]] || die "no previous package"
    activate "$(readlink -- "$store/previous")"
    exit 0 ;;
  export)
    verify "$3" >/dev/null
    out=$(realpath -m -- "$4")
    [[ ! -e $out ]] || die "$4 exists"
    scratch
    tar -C "$store/$3" -cf "$tmp/archive" --format=gnu --owner=0 --group=0 --numeric-owner --mode=u=rwX,go=rX \
      --mtime=@0 -- SHA256SUMS "${names[@]}"
    mv -Tn -- "$tmp/archive" "$out"
    exit 0 ;;
  import)
    valid_id "$4"
    if [[ -e $store/$4 ]]; then verify "$4" >/dev/null; exit 0; fi
    [[ -f $3 ]] || die "missing archive"
    scratch
    # Accept exactly the package names, nothing else and no directories.
    printf '%s\n' SHA256SUMS "${names[@]}" > "$tmp/expected"
    tar -tf "$3" | cmp -s - "$tmp/expected" || die "unexpected archive contents"
    mkdir "$tmp/package"
    tar -xf "$3" -C "$tmp/package" --no-same-owner --no-same-permissions
    verify_dir "$tmp/package" "$4" >/dev/null
    mv -Tn -- "$tmp/package" "$store/$4"
    verify "$4" >/dev/null
    exit 0 ;;
esac

root=$(cd "$(dirname "$0")/.." && pwd -P)
[[ $store/ != "$root/"* ]] || die "choose a store outside the checkout"
cd "$root"
status=$(git status --porcelain --untracked-files=normal)
[[ -z $status ]] || die "commit changes or use a clean checkout"
rev=$(git rev-parse --verify HEAD)
# Exclude ignored files, sibling workspaces and developer build flags.
scratch
git clone -q --no-checkout . "$tmp/src"
git -C "$tmp/src" checkout -q --detach "$rev"
cd "$tmp/src"
export GOENV=off GOWORK=off GOTOOLCHAIN=local GOFLAGS='' CGO_ENABLED=0 GOEXPERIMENT=''
export GOOS=linux GOARCH=amd64 GOAMD64=v1
[[ $(go env GOHOSTOS)/$(go env GOHOSTARCH) == linux/amd64 ]] || die "requires Linux amd64"
[[ $(go env GOVERSION) == "$(cat TROGON_GO_VERSION)" ]] || die "use the Trogon Go compiler pinned in TROGON_GO_VERSION"
out="$tmp/package"
mkdir "$out"
(cd tools/lint && go run ./cmd/sdkmatrix) > "$out/versions.json"
go build -mod=readonly -trimpath -buildvcs=true -o "$out/" ./cmd/assetbake ./cmd/scenefmt ./cmd/toolcheck
(cd "$out" && for tool in assetbake scenefmt toolcheck; do go version -m "$tool"; done) > "$out/build-info.txt"
checksums "$out" > "$out/SHA256SUMS"
id=$(digest "$out/SHA256SUMS")
verify_dir "$out" "$id" "$rev" >/dev/null
# Never repair a damaged package in place. A concurrent staging operation
# can win the rename, in which case its output must verify too.
mv -Tn -- "$out" "$store/$id"
verify "$id" "$rev" >/dev/null
echo "$id"
