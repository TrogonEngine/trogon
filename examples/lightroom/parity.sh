#!/usr/bin/env bash
# Compare SDK, Studio preview and a verified Linux release archive.
set -euo pipefail
cd "$(dirname "$0")/../../.."
case "${1:-}" in intel|nvidia) ;; *) echo 'Usage: parity.sh intel|nvidia' >&2; exit 2;; esac
export VK_DRIVER_FILES="/usr/share/vulkan/icd.d/${1}_icd.x86_64.json"
export GOD3_GFX_BACKEND=vulkan CGO_ENABLED=0
test -f "$VK_DRIVER_FILES"
vulkaninfo --summary 2>/dev/null | grep -E 'deviceName|PHYSICAL_DEVICE_TYPE_(DISCRETE|INTEGRATED)_GPU'
out=$(mktemp -d)
echo "$out"
mkdir -p "$out/assets"
go build -mod=readonly -buildvcs=false -o "$out/player" ./trogon/examples/lightroom
"$out/player" -pack trogon/examples/lightroom/room.json -scene "$out/assets/room.pak"
(cd "$out" && ./player -capture sdk)
python3 -B trogon/packaging/desktop.py build trogon/examples/lightroom "$out/game.zip" --target linux-amd64 --profile release --assets "$out/assets"
python3 -B trogon/packaging/desktop.py verify "$out/game.zip"
unzip -q "$out/game.zip" -d "$out/unpacked"
cmp "$out/assets/room.pak" "$out/unpacked/assets/room.pak"
(cd "$out/unpacked" && ./game -capture ../release)
TROGON_LIGHTROOM_CAPTURE="$out" go test -count=1 -run '^TestLightRoomPreview$' -v ./editor-src/internal/gamepreview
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
