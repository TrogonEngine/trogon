#!/usr/bin/env bash
# Local checks to run before pushing. No hosted CI is required.
#
# Usage: tools/check.sh [-race] [-short]
#
#   -race   also run the race detector over every package
#   -short  pass -short to go test (skips the slowest GPU tests)
#   The Vulkan golden images run in Waterworks with tools/check.sh -golden.
#
# It runs from any directory inside the repository and exits non-zero if
# any check fails. Every check runs even after one fails.
set -u
set -o pipefail
cd "$(dirname "$0")/.." || exit 2

race=0
short=()
for a in "$@"; do
	case $a in
	-race) race=1 ;;
	-short) short=(-short) ;;
	*) echo "usage: tools/check.sh [-race] [-short]" >&2; exit 2 ;;
	esac
done

tmp=$(mktemp -d) || exit 2
trap 'rm -rf -- "$tmp"' EXIT
fail=0
step() { echo "== $*"; }
bad() { echo "FAILED: $*"; fail=1; }

step versions
bash packaging/plugins.sh check || bad versions

step upstream
go run ./tools/upstream || bad upstream

step gofmt
out=$(git ls-files -z -co --exclude-standard '*.go' | xargs -0 -r gofmt -l) || bad gofmt
[ -z "$out" ] || bad "gofmt: $out"

# The agent API is behind the agentapi build tag (blueprint §10); the
# vet, lint and cross-build steps run with and without it, so tagged code
# is covered too. arch_agentapi_test.go checks a release build has none of
# it.
agentapi=(-tags agentapi)

plugins=(github.com/trogonengine/{mixer,diagnostics,effects,text}/...)
step vet
go vet ./... || bad vet
go vet "${agentapi[@]}" ./... || bad "vet -tags agentapi"

step god3lint
lint="$tmp/god3lint"
if (cd tools/lint && export GOWORK=off && go build -o "$lint" ./cmd/god3lint && go test ./...); then
	go vet -vettool="$lint" ./... "${plugins[@]}" || bad god3lint
	go vet -vettool="$lint" "${agentapi[@]}" ./... "${plugins[@]}" || bad "god3lint -tags agentapi"
else
	bad "god3lint build or tests"
fi

# The seven targets of the CGO-free cross-build matrix (§13 M0).
step cross-build
for t in linux/amd64 linux/arm64 windows/amd64 windows/arm64 darwin/amd64 darwin/arm64 js/wasm; do
	CGO_ENABLED=0 GOOS=${t%/*} GOARCH=${t#*/} go build ./... "${plugins[@]}" || bad "build $t"
	CGO_ENABLED=0 GOOS=${t%/*} GOARCH=${t#*/} go build "${agentapi[@]}" ./... || bad "build $t -tags agentapi"
done

# go generate must not change anything: compare the working tree before
# and after, so uncommitted edits of your own do not count as drift.
step generate-drift
before=$(git diff --binary; git ls-files -zo --exclude-standard | xargs -0 -r sha256sum) || bad "generate snapshot"
go generate ./... >/dev/null || bad "go generate"
after=$(git diff --binary; git ls-files -zo --exclude-standard | xargs -0 -r sha256sum) || bad "generate snapshot"
if [ "$before" != "$after" ]; then
	bad "go generate changed files: commit the regenerated code"
	git status --short
fi

# One dependency upgrade per change (§1): the working tree's go.mod files
# against the remote main branch, when there is one.
step dependencies
if git rev-parse -q --verify origin/main >/dev/null; then
	for m in go.mod tools/lint/go.mod; do
		(cd tools/lint && GOWORK=off go run ./cmd/depcheck -base origin/main -head "" -modfile "$m") || bad "depcheck $m"
	done
fi

# Scene and prefab files are canonical JSON and repeat no (scene GUID,
# entity UUID) identity (rule W1, §15). Every one in the repository is
# checked in one run, so the duplicate check spans them all; testdata/
# holds deliberately bad fixtures and is left out.
step scenefmt
mapfile -d '' scenes < <(git ls-files -z -co --exclude-standard -- '*.scene' '*.prefab' ':(exclude,glob)**/testdata/**')
if [ ${#scenes[@]} -gt 0 ]; then
	go run ./cmd/scenefmt -check "${scenes[@]}" || bad scenefmt
else
	echo "no scene files"
fi

# Check the demo's sidecars and all repository paths for collisions.
step assetcheck
editor=github.com/trogonengine/editor
editor_root=$(go list -m -f '{{.Dir}}' "$editor") || bad "resolve editor"
if [ -n "$editor_root" ]; then
 demo="$editor_root/examples/minimal"
 go run ./tools/assetcheck -git "$demo/scenes" || bad assetcheck
 go run ./cmd/scenefmt -check "$demo/scenes/marker.scene" || bad "editor demo scene"
else
 bad "editor module missing"
fi

step minimal-project
CGO_ENABLED=0 go run "$editor/examples/minimal" -project "${demo:-}" || bad "minimal project"
CGO_ENABLED=0 go run -tags nullbackend ./cmd/headless -backend null -out "$tmp/cubes.png" || bad "headless nullbackend"

step test
CGO_ENABLED=0 go test -count=1 "${short[@]}" ./... || bad test

# First argument sets CGO_ENABLED. Pass the remaining flags to go test.
agenttests() {
	local cgo=$1
	shift
	CGO_ENABLED=$cgo go test "$@" "${agentapi[@]}" -count=1 "${short[@]}" github.com/trogonengine/agents/agentapi/... github.com/trogonengine/agents/cmd/mcp-bridge/... &&
		CGO_ENABLED=$cgo go test "$@" "${agentapi[@]}" -count=1 "${short[@]}" -run '^TestAgent' ./cmd/internal/integration ./headless
}
step test-plugins
CGO_ENABLED=0 go test -count=1 "${short[@]}" "${plugins[@]}" || bad "plugin tests"

step test-agentapi
agenttests 0 || bad "test -tags agentapi"

if [ $race = 1 ]; then
	step race
	CGO_ENABLED=1 go test -race -count=1 "${short[@]}" ./... || bad race
	agenttests 1 -race || bad "race -tags agentapi"
fi

if [ $fail = 0 ]; then echo "all checks passed"; else echo "SOME CHECKS FAILED"; fi
exit $fail
