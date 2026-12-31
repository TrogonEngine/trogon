#!/bin/sh
# Run from this directory with Zig 0.14.1 and ufbx v0.25.0.
set -eu
src=${1:?path to ufbx checkout}
(cd "$src" && sha256sum -c - <<'HASHES'
fec0fc4fc19b5448bda73107a55ad3a64f84a05db87137f00d1cb06e77216f97  ufbx.c
8143498efaf5d79b78366e1c5017cf6a43302b0d3f80837d051530571ba9ce65  ufbx.h
0dd48ebadf52273c736256325c8f078c03c8bb4facee22a4122de0ad3f615391  LICENSE
HASHES
)
"${ZIG:-zig}" cc -target wasm32-wasi -mexec-model=reactor -Oz -DNDEBUG -DUFBX_NO_STDIO \
    -DUFBX_NO_SUBDIVISION -DUFBX_NO_GEOMETRY_CACHE -DUFBX_NO_FORMAT_OBJ -DUFBX_NO_TESSELLATION \
    -I"$src" bridge.c "$src/ufbx.c" -Wl,--export=malloc -Wl,--export=load -Wl,--strip-all \
    -Wl,-z,stack-size=1048576 -Wl,--max-memory=536870912 -o ../ufbx.wasm
chmod 644 ../ufbx.wasm
cp "$src/LICENSE" ../LICENSE-ufbx
