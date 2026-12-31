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
# Keep the static site and a self-contained copy for opening from disk.
{
    sed '/<script src="wasm_exec.js">/,$d' "$out/index.html"
    printf '<script>\n'
    cat "$out/wasm_exec.js"
    printf '\n</script>\n<script type="application/octet-stream" id="binary">\n'
    base64 < "$out/viewer.wasm.gz"
    printf '\n</script>\n'
    sed '1,/<script src="wasm_exec.js">/d' "$out/index.html"
} > "$out/Trogon-Viewer.html"
