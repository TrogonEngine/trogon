#!/usr/bin/env bash
# Resolve releases in alternate module files. Compile candidates without
# running their code. The SDK workflow tests the final selection separately.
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
# Do not let a refresh rewrite unrelated or previously recorded checksums.
# Only entries added or removed with a changed pin are permitted.
check_sums() {
  awk '
  FILENAME == ARGV[1] || FILENAME == ARGV[2] {
    if ($1 == "require") sub(/^require[[:space:]]+/, "")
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
}

# Build the import checker once from the SDK's standard-library-only sources.
# Its go list subprocess must read the trial pins, not the checkout's go.mod.
go test -c -mod=readonly -o "$tmp/architecture.test" arch_test.go arch_modules_test.go arch_deps_test.go
compatible() {
  go build -mod=readonly -modfile="$1" -o /dev/null ./... || return 1
  GOFLAGS="${GOFLAGS:-} -mod=readonly '-modfile=$1'" "$tmp/architecture.test" -test.run '^TestArchitecture$'
}

# A policy rejection or an incompatible API can be isolated. A fetch or
# integrity failure must stop the whole run, including a fallback attempt.
candidate() {
  go mod tidy -modfile="$tmp/go.mod" || exit 1
  matrix -root "$tmp" -check-base "$root/go.mod" -json=false || return 1
  go mod verify -modfile="$tmp/go.mod" || exit 1
  check_sums || exit 1
  compatible "$tmp/go.mod"
}

# Prefer the complete batch so modules that must move together still can.
# Fall back to a deterministic pass over the same discovered pins. Each
# trial starts from the last accepted set, never from a rejected tidy.
cp "$tmp/go.mod" "$tmp/proposed.mod"
if ! candidate; then
  echo "Trying independent updates against the current SDK."
  compatible "$root/go.mod"
  mkdir "$tmp/accepted"
  cp go.mod go.sum "$tmp/accepted/"
  awk '
    $1 == "require" { sub(/^require[[:space:]]+/, "") }
    $1 ~ /^github\.com\/trogonengine\// && $2 ~ /^v/ {
      if (NR==FNR) prior[$1]=$2
      else if ($1 in prior && prior[$1]!=$2) print $1, $2
    }
  ' go.mod "$tmp/proposed.mod" | LC_ALL=C sort > "$tmp/updates"
  while read -r path version; do
    cp "$tmp/accepted/go.mod" "$tmp/accepted/go.sum" "$tmp/"
    go mod edit -modfile="$tmp/go.mod" -require="$path@$version"
    if candidate; then
      cp "$tmp/go.mod" "$tmp/go.sum" "$tmp/accepted/"
      echo "Selected $path@$version"
    else
      echo "Deferred $path@$version" >&2
    fi
  done < "$tmp/updates"
  cp "$tmp/accepted/go.mod" "$tmp/accepted/go.sum" "$tmp/"
  if cmp -s go.mod "$tmp/go.mod"; then
    echo "No independent updates passed the SDK checks."
    exit 0
  fi
fi
git diff --quiet HEAD -- go.mod go.sum
cp "$tmp/go.mod" "$tmp/go.sum" .
git diff -- go.mod
