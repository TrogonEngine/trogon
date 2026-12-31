# Packed lighting scene

From the SDK checkout, choose a fresh output directory and capture the four
camera states with a physical Vulkan device.

```sh
out=$(mktemp -d)
go run ./examples/lightroom -pack examples/lightroom/room.json -scene "$out/room.pak"
GOD3_GFX_BACKEND=vulkan go run ./examples/lightroom -scene "$out/room.pak" -capture "$out/frames"
```

To compare the same cameras in Studio, the SDK and a packaged Linux game,
run the parity check. It needs Vulkan tools, Python 3, unzip and a Go
toolchain. It compares the packed assets and every captured PNG byte for byte.

```sh
bash examples/lightroom/parity.sh intel
bash examples/lightroom/parity.sh amd
bash examples/lightroom/parity.sh nvidia
```

The broader suite also covers frame motion, reflections, shadows, streaming,
film output and Studio inspection. Run `bash examples/lightroom/verify.sh intel`
with the matching Vulkan driver, substituting `amd` or `nvidia` as needed.
Set `TROGON_VK_ICD` to the driver's JSON file if it is outside the default
location. AMD defaults to RADV. Each check requires a single physical device
of the requested vendor and prints its output directory.
