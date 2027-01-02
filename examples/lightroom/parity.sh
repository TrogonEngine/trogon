#!/usr/bin/env bash
# Compare SDK, Studio preview and a verified Linux release archive.
set -euo pipefail
cd "$(dirname "$0")/../.."
source examples/lightroom/device.sh
select_vulkan_device "${1:-}"
export GOD3_GFX_BACKEND=vulkan CGO_ENABLED=0
out=$(mktemp -d)
echo "$out"
mkdir -p "$out/assets"
go build -mod=readonly -buildvcs=false -o "$out/player" ./examples/lightroom
"$out/player" -pack examples/lightroom/room.json -scene "$out/assets/room.pak"
(cd "$out" && ./player -capture sdk)
python3 -B packaging/desktop.py build ./examples/lightroom "$out/game.zip" --target linux-amd64 --profile release --assets "$out/assets"
python3 -B packaging/desktop.py verify "$out/game.zip"
unzip -q "$out/game.zip" -d "$out/unpacked"
cmp "$out/assets/room.pak" "$out/unpacked/assets/room.pak"
(cd "$out/unpacked" && ./game -capture ../release)
TROGON_LIGHTROOM_CAPTURE="$out" go test -count=1 -run '^TestLightRoomPreview$' -v ./authoring/editor/internal/gamepreview
cd "$out"
for name in frame-{00..03}.png; do
 cmp "sdk/$name" "studio/$name"
 cmp "sdk/$name" "release/$name"
 sha256sum "sdk/$name" "studio/$name" "release/$name"
done
cmp sdk/frame-00.png sdk/frame-03.png
if cmp -s sdk/frame-00.png sdk/frame-01.png || cmp -s sdk/frame-01.png sdk/frame-02.png; then
 echo 'The camera path or light switch did not change the image' >&2
 exit 1
fi
