#!/usr/bin/env bash
# Local checks to run before pushing. CI runs the same groups as separate
# jobs (.github/workflows/ci.yml).
#
# Usage: tools/check.sh [-race] [-short] [-shard i/n] [-target os/arch] [group...]
#
#   static       formatting, vet, lints, generated files, architecture, scenes
#   cross-build  the seven targets without cgo, or the one given by -target
#   test         the engine folders except editor and render
#   test-editor  editor
#   test-render  render, its main package in four parts or only part i of n
#   test-sdk     everything outside the engine folders, and the agent API
#
#   -race   also run the race detector over every package
#   -short  pass -short to go test (skips the slowest GPU tests)
#   The Vulkan golden images run in Waterworks with tools/check.sh -golden.
#
# Without a group it runs all of them. It runs from any directory inside
# the repository and exits non-zero if any check fails. Every check runs
# even after one fails.
set -u
set -o pipefail
cd "$(dirname "$0")/.." || exit 2

usage() {
	echo "usage: tools/check.sh [-race] [-short] [-shard i/n] [-target os/arch] [static|cross-build|test|test-editor|test-render|test-sdk ...]" >&2
	exit 2
}
race=0
flags=(-count=1 -timeout=30m)
shard=
targets=(linux/amd64 linux/arm64 windows/amd64 windows/arm64 darwin/amd64 darwin/arm64 js/wasm)
groups=()
while [ $# -gt 0 ]; do
	case $1 in
	-race) race=1 ;;
	-short) flags+=(-short) ;;
	-shard)
		[[ ${2:-} =~ ^([1-9][0-9]?)/([1-9][0-9]?)$ ]] && ((BASH_REMATCH[1] <= BASH_REMATCH[2])) || usage
		shard=$2; shift ;;
	-target)
		[[ " ${targets[*]} " == *" ${2:-none} "* ]] || usage
		targets=("$2"); shift ;;
	static | cross-build | test | test-editor | test-render | test-sdk) groups+=("$1") ;;
	*) usage ;;
	esac
	shift
done
[ ${#groups[@]} -gt 0 ] || groups=(static cross-build test test-editor test-render test-sdk)

tmp=$(mktemp -d) || exit 2
trap 'rm -rf -- "$tmp"' EXIT
fail=0
step() { echo "== $*"; }
bad() { echo "FAILED: $*"; fail=1; }

# The agent API is behind the agentapi build tag (blueprint §10); the
# vet, lint and cross-build steps run with and without it, so tagged code
# is covered too. internal/arch/agentapi_test.go checks a release build has none of
# it.
agentapi=(-tags agentapi)

module=github.com/trogonengine/trogon
folders='authoring/agents|simulation/ai|actors/animation|content/assets|actors/characters|foundation/core|foundation/diagnostics|graphics/effects|audio/mixer|content/mods|simulation/navigation|simulation/physics|testing/playtest|environment/procedural|presentation/text|presentation/ui|environment/worlds|audio/audio3d|audio/drivers'
# These folders never ran the project lints in their own repositories and
# still have findings. Take a folder off the list once it is clean.
unlinted='actors/animation|content/assets|cmd/assetlink|authoring/editor|examples/render|simulation/navigation|simulation/physics|graphics/render'
go list ./... > "$tmp/packages" || { echo "FAILED: go list" >&2; exit 1; }
# packages PATTERN: the packages below the folders PATTERN names.
packages() { grep -E "^$module/($1)(/|\$)" "$tmp/packages"; }

static() {
	step versions
	go mod tidy -diff || bad "go mod tidy"
	go mod verify || bad "go mod verify"
	if [ "${GITHUB_REF_TYPE:-}" = tag ] && [ "${GITHUB_REF_NAME:-}" != "$(cat VERSION)" ]; then
		bad "the tag is not the version in VERSION"
	fi

	step upstream
	go run ./tools/upstream || bad upstream

	step gofmt
	local out
	out=$(git ls-files -z -co --exclude-standard '*.go' | xargs -0 -r gofmt -l) || bad gofmt
	[ -z "$out" ] || bad "gofmt: $out"

	step vet
	go vet ./... || bad vet
	go vet "${agentapi[@]}" ./... || bad "vet -tags agentapi"

	step god3lint
	local lint="$tmp/god3lint" linted
	mapfile -t linted < <(grep -vE "^$module/($unlinted)(/|\$)" "$tmp/packages"; packages graphics/render/media/film)
	if (cd tools/lint && export GOWORK=off GOFLAGS= && go build -o "$lint" ./cmd/god3lint && go test ./...); then
		go vet -vettool="$lint" "${linted[@]}" || bad god3lint
		go vet -vettool="$lint" "${agentapi[@]}" "${linted[@]}" || bad "god3lint -tags agentapi"
	else
		bad "god3lint build or tests"
	fi

	step architecture
	CGO_ENABLED=0 go test "${flags[@]}" . ./internal/arch || bad architecture

	# go generate must not change anything: compare the working tree before
	# and after, so uncommitted edits of your own do not count as drift.
	step generate-drift
	local before after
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
	local m
	if git rev-parse -q --verify origin/main >/dev/null; then
		for m in go.mod tools/lint/go.mod; do
			(cd tools/lint && GOWORK=off GOFLAGS= go run ./cmd/depcheck -base origin/main -head "" -modfile "$m") || bad "depcheck $m"
		done
	fi

	# Scene and prefab files are canonical JSON and repeat no (scene GUID,
	# entity UUID) identity (rule W1, §15). Every one in the repository is
	# checked in one run, so the duplicate check spans them all; testdata/
	# holds deliberately bad fixtures and the templates of Studio's new
	# projects have placeholders for the UUIDs, so both are left out.
	# Studio's examples use components scenefmt does not know, so it would
	# lay them out differently. The editor's own tests check those.
	step scenefmt
	local scenes
	mapfile -d '' scenes < <(git ls-files -z -co --exclude-standard -- '*.scene' '*.prefab' ':(exclude,glob)**/testdata/**' ':(exclude)authoring/editor/workspace/project/template' ':(exclude)authoring/editor/examples')
	scenes+=(authoring/editor/examples/minimal/scenes/marker.scene)
	go run ./cmd/scenefmt -check "${scenes[@]}" || bad scenefmt

	# Check the demo's sidecars and all repository paths for collisions.
	step assetcheck
	go run ./tools/assetcheck -git authoring/editor/examples/minimal/scenes || bad assetcheck
}

cross-build() {
	step cross-build
	local t
	for t in "${targets[@]}"; do
		CGO_ENABLED=0 GOOS=${t%/*} GOARCH=${t#*/} go build ./... || bad "build $t"
		CGO_ENABLED=0 GOOS=${t%/*} GOARCH=${t#*/} go build "${agentapi[@]}" ./... || bad "build $t -tags agentapi"
	done
}

test() {
	step test
	local pkgs
	mapfile -t pkgs < <(packages "$folders")
	CGO_ENABLED=0 go test "${flags[@]}" "${pkgs[@]}" || bad test
}

test-editor() {
	step test-editor
	CGO_ENABLED=0 go test "${flags[@]}" ./authoring/editor/... || bad test-editor
}

# Keep the DXIL variants distributed across every shard, with a separate
# Go test timer for shader compilation and the rest of the render suite.
render_part() {
	local names status=0
	names=$(awk -v i="$1" -v n="$2" '$0 != "TestDXILTargets" && NR % n == i % n' "$tmp/render.list" | paste -sd'|')
	[ -n "$names" ] || { echo "no tests in part $1/$2"; return 1; }
	render_run "$1.dxil" TestDXILTargets -dxil.shard="$1" -dxil.shards="$2" || status=1
	render_run "$1" "$names" || status=1
	return "$status"
}

render_run() {
	local part=$1 names=$2
	shift 2
	(cd graphics/render && "$tmp/render.test" "${flags[@]/#-/-test.}" -test.run "^($names)\$" "$@" > "$tmp/render.$part.log" 2>&1)
	local status=$?
	[ $status = 0 ] || cat "$tmp/render.$part.log"
	echo "render part $part: $(tail -n 1 "$tmp/render.$part.log")"
	return $status
}

test-render() {
	step "test-render ${shard:-all}"
	local pkgs i pids=()
	if ! CGO_ENABLED=0 go test -c -o "$tmp/render.test" ./graphics/render ||
		! (cd graphics/render && "$tmp/render.test" -test.list .) > "$tmp/render.list"; then
		bad "test-render build"
		return
	fi
	# The first part also takes the other packages, which are quick.
	if [ -z "$shard" ] || [ "${shard%/*}" = 1 ]; then
		mapfile -t pkgs < <(packages graphics/render | grep -vx "$module/graphics/render")
		CGO_ENABLED=0 go test "${flags[@]}" "${pkgs[@]}" || bad "test-render packages"
	fi
	if [ -n "$shard" ]; then
		render_part "${shard%/*}" "${shard#*/}" || bad "test-render $shard"
		return
	fi
	for i in 1 2 3 4; do
		render_part $i 4 & pids+=($!)
	done
	for i in "${pids[@]}"; do wait "$i" || bad "test-render"; done
}

# First argument sets CGO_ENABLED. Pass the remaining flags to go test.
agenttests() {
	local cgo=$1
	shift
	CGO_ENABLED=$cgo go test "$@" "${agentapi[@]}" "${flags[@]}" ./authoring/agents/... &&
		CGO_ENABLED=$cgo go test "$@" "${agentapi[@]}" "${flags[@]}" -run '^TestAgent' ./cmd/internal/integration ./testing/headless
}

test-sdk() {
	step minimal-project
	CGO_ENABLED=0 go run ./authoring/editor/examples/minimal -project authoring/editor/examples/minimal || bad "minimal project"
	CGO_ENABLED=0 go run -tags nullbackend ./cmd/headless -backend null -out "$tmp/cubes.png" || bad "headless nullbackend"

	# The static group tests the root package and internal/arch.
	step test-sdk
	local pkgs
	mapfile -t pkgs < <(grep -vE "^$module(/($folders|authoring/editor|graphics/render|internal/arch)(/.*)?)?\$" "$tmp/packages")
	CGO_ENABLED=0 go test "${flags[@]}" "${pkgs[@]}" || bad test-sdk

	step test-agentapi
	agenttests 0 || bad "test -tags agentapi"
}

for g in "${groups[@]}"; do "$g"; done

if [ $race = 1 ]; then
	step race
	flags+=(-timeout=90m)
	CGO_ENABLED=1 go test -race "${flags[@]}" ./... || bad race
	agenttests 1 -race || bad "race -tags agentapi"
fi

if [ $fail = 0 ]; then echo "all checks passed"; else echo "SOME CHECKS FAILED"; fi
exit $fail
