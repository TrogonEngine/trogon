#!/usr/bin/env bash
# Verify the Linux SDK tools on a clean machine: a fresh container with no Go
# toolchain, no Git and no network. The host stages two bundles from this
# checkout (HEAD and a later commit in a temporary clone) and exports them as
# archives. The container imports both, checks provenance, runs both tools
# on sample inputs from the SDK's test data, switches between the bundles
# and refuses a corrupted one, then prints a report.
#
#	bash packaging/clean-machine.sh [IMAGE]
#
# IMAGE defaults to docker.io/library/debian:stable-slim. Requires Podman,
# Git and the pinned Go toolchain on the host. Pulls IMAGE if it is missing.
set -euo pipefail
die() { echo "clean-machine: $*" >&2; exit 1; }

if [[ ${1:-} == --inside ]]; then
  # Runs in the container from a read-only copy of the carried files.
  carry=$(cd "$(dirname "$0")" && pwd -P)
  sdk="$carry/sdk-tools.sh"
  read -r prev cur < "$carry/ids"
  work=$(mktemp -d)
  store="$work/store"
  section() { printf '\n== %s\n' "$*"; }
  pass() { printf 'ok    %s\n' "$*"; }
  refused() {
    local what=$1 err
    shift
    if err=$("$@" 2>&1); then die "unexpected success: $what"; fi
    printf 'ok    %s refused: %s\n' "$what" "$(tail -n1 <<< "$err")"
  }
  active() { readlink "$store/current"; }
  # samples ID: run both tools of the active bundle and print a digest of
  # their output, which must not depend on the bundle.
  samples() {
    local tools="$store/current" out="$work/out.$1" in="$carry/samples"
    mkdir -p "$out"
    "$tools/scenefmt" -check "$in"/good/room.scene "$in"/good/copy.scene "$in"/good/nometa.prefab > "$out/scenefmt.txt"
    if "$tools/scenefmt" -check "$in/messy" > "$out/messy.txt" 2>&1; then die "scenefmt accepted an unformatted scene"; fi
    "$tools/assetbake" -bus music -target-lufs -22 "$in/mono.ogg" > "$out/loudness.json"
    "$tools/assetbake" sky -size 16 -out "$out/sky.ibl" "$in/sky_day.hdr" > /dev/null
    "$tools/assetbake" sky -check -size 16 -out "$out/sky.ibl" "$in/sky_day.hdr" > /dev/null
    sed 's|.*/||' "$out/messy.txt" > "$out/messy.names" && rm "$out/messy.txt"
    (cd "$out" && sha256sum scenefmt.txt messy.names loudness.json sky.ibl | sha256sum | cut -c1-16)
  }

  section Machine
  . /etc/os-release
  echo "distro   $PRETTY_NAME"
  echo "kernel   $(uname -r) (the host kernel)"
  echo "arch     $(uname -m)"
  echo "libc     $(getconf GNU_LIBC_VERSION 2>/dev/null || echo 'not glibc')"
  echo "user     $(id -u):$(id -g)"
  for cmd in go git gcc curl wget; do
    if command -v "$cmd" >/dev/null; then die "$cmd is installed"; fi
  done
  echo "absent   go git gcc curl wget"
  echo "network  interfaces: $(ls /sys/class/net | tr '\n' ' ')"
  if (exec 3<>/dev/tcp/1.1.1.1/443) 2>/dev/null; then die "network is reachable"; fi
  echo "network  outbound TCP to 1.1.1.1:443 fails"

  section "Import archives"
  cp "$carry/previous.tar" "$work/bad.tar"
  printf 'X' | dd of="$work/bad.tar" bs=1 seek=4096 conv=notrunc status=none
  refused "corrupted archive" bash "$sdk" import "$store" "$work/bad.tar" "$prev"
  [[ -z $(ls -A "$store") ]] || die "a refused import left files"
  bash "$sdk" import "$store" "$carry/previous.tar" "$prev"
  bash "$sdk" import "$store" "$carry/current.tar" "$cur"
  pass "previous $prev"
  pass "current  $cur"

  section "Provenance (static binaries, no ELF interpreter)"
  for id in "$prev" "$cur"; do
    echo "bundle $id"
    bash "$sdk" verify "$store" "$id" | sed 's/^/  /'
  done

  section "Restore"
  bash "$sdk" use "$store" "$prev"
  bash "$sdk" use "$store" "$cur"
  [[ $(active) == "$cur" ]] || die "current is not active"
  want=$(samples "$cur")
  pass "current active, samples $want"
  for step in previous current; do
    bash "$sdk" rollback "$store"
    id=$(active)
    [[ $id == "$([[ $step == previous ]] && echo "$prev" || echo "$cur")" ]] || die "rollback chose $id"
    bash "$sdk" verify "$store" "$id" > /dev/null
    got=$(samples "$id-$step")
    [[ $got == "$want" ]] || die "samples differ: $got"
    pass "rollback to $step $id: provenance verified, samples $got"
  done
  echo damaged >> "$store/$prev/scenefmt"
  refused "rollback to corrupted previous" bash "$sdk" rollback "$store"
  [[ $(active) == "$cur" ]] || die "current changed"
  bash "$sdk" verify "$store" "$cur" > /dev/null
  [[ $(samples "$cur-after") == "$want" ]] || die "samples differ"
  pass "current stays $cur and verifies"

  section "Samples (current bundle)"
  echo "scenefmt -check: accepted 3 canonical files, rejected an unformatted scene"
  echo "assetbake loudness: $(cat "$work/out.$cur/loudness.json")"
  echo "assetbake sky: $(sha256sum < "$work/out.$cur/sky.ibl" | cut -c1-16), -check passes"
  printf '\nclean machine verification passed\n'
  exit 0
fi

[[ $# -le 1 ]] || die "usage: $0 [IMAGE]"
image=${1:-docker.io/library/debian:stable-slim}
command -v podman >/dev/null || die "podman is required"
root=$(cd "$(dirname "$0")/.." && pwd -P)
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
sdk="$root/packaging/sdk-tools.sh"

echo "Staging two bundles" >&2
prev=$(bash "$sdk" stage "$tmp/store")
git clone -q "$root" "$tmp/next"
git -C "$tmp/next" -c user.name=Test -c user.email=test@example.invalid commit -q --allow-empty -m 'Later SDK commit'
cur=$(bash "$tmp/next/packaging/sdk-tools.sh" stage "$tmp/store")
[[ $prev != "$cur" ]] || die "both bundles are the same"

carry="$tmp/carry"
mkdir -p "$carry/samples"
bash "$sdk" export "$tmp/store" "$prev" "$carry/previous.tar"
bash "$sdk" export "$tmp/store" "$cur" "$carry/current.tar"
echo "$prev $cur" > "$carry/ids"
cp -- "$sdk" "$root/packaging/clean-machine.sh" "$carry/"
cp -r -- "$root/cmd/scenefmt/testdata/good" "$root/cmd/scenefmt/testdata/messy" "$carry/samples/"
cp -- "$root/cmd/assetbake/testdata/mono.ogg" "$root/cmd/assetbake/testdata/sky_day.hdr" "$carry/samples/"
chmod -R a+rX "$carry"

podman image exists "$image" || podman pull -q "$image" >/dev/null
echo "Running in $image ($(podman image inspect -f '{{.Digest}}' "$image"))" >&2
echo "Host bundles: previous $prev (revision $(git -C "$root" rev-parse HEAD))"
echo "              current  $cur (revision $(git -C "$tmp/next" rev-parse HEAD))"
podman run --rm --pull=never --network=none --user 65534:65534 \
  -v "$carry:/carry:ro,Z" "$image" bash /carry/clean-machine.sh --inside
