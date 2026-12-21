# Packed lighting scene

From the SDK checkout, choose a fresh output directory and capture the four
camera states with a physical Vulkan device.

```sh
out=$(mktemp -d)
go run ./examples/lightroom -pack examples/lightroom/room.json -scene "$out/room.pak"
GOD3_GFX_BACKEND=vulkan go run ./examples/lightroom -scene "$out/room.pak" -capture "$out/frames"
```

To compare the same cameras in Studio, the SDK and a packaged Linux game,
use sibling checkouts named `trogon`, `editor-src` and `render` in a Go
workspace. The parity check needs Vulkan tools, Python 3, unzip and a Go
toolchain. It compares the packed assets and every captured PNG byte for byte.

```sh
bash examples/lightroom/parity.sh intel
bash examples/lightroom/parity.sh nvidia
```

The broader suite also covers frame motion, reflections, shadows, streaming,
film output and Studio inspection. Run `bash examples/lightroom/verify.sh intel`
or `bash examples/lightroom/verify.sh nvidia` on a host with the matching
Vulkan driver. Each run prints its output directory.
