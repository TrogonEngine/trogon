#!/usr/bin/env bash
# Build the checked-out Studio and player with the shared Trogon Go toolchain.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd -P)
repo=$(cd "$here/../../.." && pwd -P)
compiler=${TROGON_GO:-"$repo/../forks/trogon-go/trogon/go"}
compiler=$(command -v "$compiler") || {
    echo "Set TROGON_GO to the shared Trogon Go executable. See tools/forks/go/README.md." >&2
    exit 1
}
if [[ $compiler != /* ]]; then compiler="$PWD/$compiler"; fi
export GOWORK=${GOWORK:-auto} GOTOOLCHAIN=local CGO_ENABLED=0
goroot=$("$compiler" env GOROOT)
if [[ ! -f "$goroot/src/runtime/trogon_heap.go" ]]; then
    echo "Missing Trogon heap support in $goroot. See tools/forks/go/README.md." >&2
    exit 1
fi
mkdir -p "${1:-$repo/dist/profile}"
dest=$(cd "${1:-$repo/dist/profile}" && pwd -P)
cd "$repo"
"$compiler" version
"$compiler" build -o "$dest/calibrate" "$here/testdata/calibrate.go"
"$dest/calibrate" > "$dest/measurements.json"
flags=(-tags=agentapi,trogonheap)
"$compiler" test "${flags[@]}" -short ./foundation/diagnostics/sceneprofile ./authoring/editor/internal/runtimeplay
"$compiler" test "${flags[@]}" -short -run 'TestObjectProfiler|TestProfileByteCounters' ./authoring/editor/studio
"$compiler" build "${flags[@]}" -o "$dest/trogon-player" "$here/testdata/player.go"
"$compiler" build "${flags[@]}" -o "$dest/mcp-bridge" ./authoring/agents/cmd/mcp-bridge
"$compiler" build "${flags[@]}" -o "$dest/trogon-studio" ./authoring/editor/cmd/studio
printf 'Studio, player, MCP bridge and calibration results in %s\n' "$dest"
