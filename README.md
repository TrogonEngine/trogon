# Trogon

![Trogon above the Waterworks](docs/brand/trogon-banner.png)

Trogon is a modular Go engine for 3D and 2D games. Edit a scene in [Studio](https://github.com/TrogonEngine/editor), replay a route and find the first tick where the result changes.

Read the [changelog](CHANGELOG.md) and [release policy](docs/versions.md) or run `bash packaging/plugins.sh matrix` to see the component versions selected by this checkout.

## Run a demo

From this checkout with Go 1.27.1, render a frame on the CPU or open a desktop window.

```sh
export CGO_ENABLED=0
go run ./cmd/headless -backend software -out cubes.png
go run ./cmd/window
```

For a full game, clone [Waterworks](https://github.com/TrogonEngine/waterworks) and run `CGO_ENABLED=0 go run ./cmd/editor` there. Press Ctrl+G and choose **Run suite**. On Linux, the [missing fuse demo](https://github.com/TrogonEngine/waterworks/tree/main/examples/pumps) also works without a display.

## Build a game

Start with [NewSimulation](trogon.go) and its [test](trogon_test.go), or pick individual [modules](docs/repositories.md). Copy the relevant [fork replacements](docs/modules.md#fork-dependencies) from [go.mod](go.mod) into your application. Go ignores replacements in dependencies.

Use [process plugins](plugin/README.md) to call Rust, C++ or other executables from a game. Both example plugins choose a destination for Trogon navigation.

Run `GOWORK=off bash tools/check.sh -short` for integration checks.

## Native GPU roadmap

Today Trogon uses [wgpu](https://github.com/TrogonEngine/wgpu). We plan to evolve that fork into `gpu`, with native device capabilities driving desktop rendering. WebGPU stays available for browsers.

1. **Measure first.** Record [Waterworks](https://github.com/TrogonEngine/waterworks) draw counts and frame times. Then request the same optional features for windowed and headless devices and repeat the benchmark.
2. **Prototype on Vulkan.** Keep scene passes in [render](https://github.com/TrogonEngine/render). Move device limits, memory and synchronization into `gpu`. Use [shader](https://github.com/TrogonEngine/shader) to compile WGSL to SPIR-V. Move [GoGPU](https://github.com/TrogonEngine/gogpu) window and input handling into `platform` so `gpu` can create the device.
3. **Verify and expand.** Verify that culling preserves every pixel. Compare draw counts and require no regression in p99 frame time on the same route. Then bring the API to Direct3D 12 and Metal. Keep software rendering and headless tests.

[Module guide](docs/modules.md) · [Playtest lab](docs/playtest-lab.md) · [Roadmap](docs/roadmap.md) · [Plano em português](docs/authoring.pt-BR.md)

No project-wide license selected. See [third-party licenses](tools/lint/licences.txt).
