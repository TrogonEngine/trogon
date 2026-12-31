#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."
go_bin=${GO:-go}
out=${1:-dist/viewer}
mkdir -p "$out"
export GOOS=js GOARCH=wasm CGO_ENABLED=0
"$go_bin" build -trimpath -ldflags="-s -w" -o "$out/viewer.wasm" ./examples/viewer
if [ "${WEBGPU:-0}" = 1 ]; then
    "$go_bin" build -trimpath -ldflags="-s -w" -tags=scene3d_webgpu -o "$out/webgpu.wasm" ./examples/viewer
fi
cp "$("$go_bin" env GOROOT)/lib/wasm/wasm_exec.js" examples/viewer/index.html "$out/"
gzip -9 -n -c "$out/viewer.wasm" >"$out/viewer.wasm.gz"
wc -c "$out/viewer.wasm" "$out/viewer.wasm.gz"
