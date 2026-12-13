#!/usr/bin/env bash
# Preview independent plugin updates in an alternate modfile. Use only
# the SDK's own dependency checker and module metadata during discovery.
set -euo pipefail
cd "$(dirname "$0")/.."
export GOWORK=off CGO_ENABLED=0 GOTOOLCHAIN=local
root=$PWD
matrix() { (cd tools/lint && go run ./cmd/pluginversions "$@"); }
case "${1:-matrix}" in
  matrix) matrix; exit ;;
  check)
    matrix -json=false
    if [[ ${GITHUB_REF_TYPE:-} == tag ]]; then
      test "$GITHUB_REF_NAME" = "$(cat VERSION)"
    fi
    go mod tidy -diff
    go mod verify
    exit ;;
  update) ;;
  *) echo "usage: bash packaging/plugins.sh [matrix|check|update]" >&2; exit 2 ;;
esac

git diff --quiet HEAD -- go.mod go.sum || { echo "commit or stash go.mod and go.sum first" >&2; exit 1; }
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
cp go.mod go.sum VERSION "$tmp"
matrix -root "$tmp" -update -check-base "$root/go.mod" -json=false
if cmp -s go.mod "$tmp/go.mod"; then
  echo "No compatible plugin updates."
  exit
fi
go mod tidy -modfile="$tmp/go.mod"
matrix -root "$tmp" -check-base "$root/go.mod" -json=false
go mod verify -modfile="$tmp/go.mod"
# Do not let a refresh rewrite unrelated or previously recorded checksums.
# Only entries added or removed with a changed pin are permitted.
awk '
  FILENAME == ARGV[1] || FILENAME == ARGV[2] {
    if ($1 ~ /^github\.com\/trogonengine\/(agents|animation|assets|core|diagnostics|editor|effects|mixer|navigation|physics|playtest|render|text)$/) {
      if (FILENAME == ARGV[1]) old[$1]=$2; else new[$1]=$2
    }
    next
  }
  FILENAME == ARGV[3] { prior[$0]=1; next }
  {
    if ($0 in prior) { delete prior[$0]; next }
    v=$2; sub(/\/go.mod$/, "", v)
    if (!($1 in new) || new[$1]==old[$1] || v!=new[$1]) bad=1
  }
  END {
    for (line in prior) {
      split(line, fields); m=fields[1]; v=fields[2]; sub(/\/go.mod$/, "", v)
      if (!(m in old) || old[m]==new[m] || v!=old[m]) bad=1
    }
    if (bad) { print "Unexpected go.sum changes" > "/dev/stderr"; exit 1 }
  }
' go.mod "$tmp/go.mod" go.sum "$tmp/go.sum"
git diff --quiet HEAD -- go.mod go.sum
cp "$tmp/go.mod" "$tmp/go.sum" .
git diff -- go.mod
