#!/usr/bin/env bash
# Reports, for each patch the engine carries for a dependency, whether it is
# still needed at a given version of that dependency.
#
#   tools/forks/patchstatus.sh <module> <version> <patch>...
#
# For each patch it prints one line:
#   NEEDED     the patch applies: the fix is not in this version yet
#   UPSTREAM   the patch is already in this version (it applies in reverse):
#              drop it, and drop the fork if no patch is left
#   CONFLICT   neither: the code moved, so the patch needs reworking
# The exit status is 0 unless a patch is in CONFLICT.
set -eu
mod="$1"; ver="$2"; shift 2
dir=$(go mod download -json "$mod@$ver" | sed -n 's/^[[:space:]]*"Dir": "\(.*\)",$/\1/p')
[ -n "$dir" ] || { echo "cannot download $mod@$ver" >&2; exit 2; }
work=$(mktemp -d); trap 'rm -rf "$work"' EXIT
cp -R "$dir/." "$work/"; chmod -R u+w "$work"
status=0
for p in "$@"; do
  name=$(basename "$p")
  if patch -s -f --dry-run -d "$work" -p1 <"$p" >/dev/null 2>&1; then
    echo "NEEDED    $name ($mod $ver)"
  elif patch -s -f -R --dry-run -d "$work" -p1 <"$p" >/dev/null 2>&1; then
    echo "UPSTREAM  $name ($mod $ver): drop it"
  else
    echo "CONFLICT  $name ($mod $ver): rework it"; status=1
  fi
done
exit $status
