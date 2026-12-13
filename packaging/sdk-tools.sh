#!/usr/bin/env bash
# Stage or select a local Linux SDK tool bundle on a trusted local filesystem.
set -euo pipefail
die() { echo "sdk-tools: $*" >&2; exit 1; }
case "${1:-}:$#" in
  stage:2|verify:3|use:3) ;;
  *) die "usage: $0 stage STORE | {verify|use} STORE PACKAGE_ID" ;;
esac
[[ -n $2 ]] || die "missing store path"
if [[ $1 == stage ]]; then mkdir -p -- "$2"; fi
store=$(realpath -e -- "$2")
[[ -d $store ]] || die "invalid store"
scratch() {
  tmp=$(mktemp -d -- "$store/.stage.XXXXXXXX")
  trap 'rm -rf -- "$tmp"' EXIT
}

# Hash the same four names in the same order on both paths. Never take a
# filename from a downloaded checksum list or execute a file to verify it.
checksums() { (cd "$1" && sha256sum assetbake scenefmt build-info.txt versions.json); }
digest() { sha256sum < "$1" | cut -d' ' -f1; }
verify() {
  local dir="$store/$1"
  [[ $1 =~ ^[0-9a-f]{64}$ ]] || die "invalid package ID"
  [[ -d $dir && ! -L $dir && -x $dir/assetbake && -x $dir/scenefmt ]] || die "missing package or executable"
  for file in SHA256SUMS assetbake scenefmt build-info.txt versions.json; do
    [[ -f $dir/$file && ! -L $dir/$file ]] || die "invalid package file: $file"
  done
  [[ $(digest "$dir/SHA256SUMS") == "$1" ]] || die "wrong package ID"
  checksums "$dir" | cmp -s - "$dir/SHA256SUMS" || die "checksum mismatch"
}

if [[ $1 != stage ]]; then
  verify "$3"
  if [[ $1 == use ]]; then
    [[ -L $store/current || ! -e $store/current ]] || die "current is not a link"
    scratch
    ln -s -- "$3" "$tmp/current"
    mv -Tf -- "$tmp/current" "$store/current"
  fi
  exit 0
fi

root=$(cd "$(dirname "$0")/.." && pwd -P)
[[ $store/ != "$root/"* ]] || die "choose a store outside the checkout"
cd "$root"
status=$(git status --porcelain --untracked-files=normal)
[[ -z $status ]] || die "commit changes or use a clean checkout"
rev=$(git rev-parse --verify HEAD)
# Exclude ignored files, sibling workspaces and developer build flags.
scratch
git clone -q --no-checkout --local . "$tmp/src"
git -C "$tmp/src" checkout -q --detach "$rev"
cd "$tmp/src"
export GOENV=off GOWORK=off GOFLAGS='' CGO_ENABLED=0 GOEXPERIMENT=''
export GOOS=linux GOARCH=amd64 GOAMD64=v1
[[ $(go env GOHOSTOS)/$(go env GOHOSTARCH) == linux/amd64 ]] || die "requires Linux amd64"
[[ $(go env GOVERSION) == "$(awk '$1=="toolchain" {print $2}' go.mod)" ]] || die "use the Go toolchain in go.mod"
out="$tmp/package"
mkdir "$out"
bash packaging/plugins.sh matrix > "$out/versions.json"
go build -mod=readonly -trimpath -buildvcs=true -o "$out/" ./cmd/assetbake ./cmd/scenefmt
(
  cd "$out"
  for tool in assetbake scenefmt; do
    metadata=$(go version -m "$tool")
    grep -Fxq $'\tbuild\tvcs.revision='"$rev" <<< "$metadata" || die "wrong revision in $tool"
    grep -Fxq $'\tbuild\tvcs.modified=false' <<< "$metadata" || die "dirty build of $tool"
    printf '%s\n' "$metadata"
  done
) > "$out/build-info.txt"
checksums "$out" > "$out/SHA256SUMS"
id=$(digest "$out/SHA256SUMS")
# Never repair a damaged package in place. A concurrent staging operation
# can win the rename, in which case its output must verify too.
mv -Tn -- "$out" "$store/$id"
verify "$id"
echo "$id"
