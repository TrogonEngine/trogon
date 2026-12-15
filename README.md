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

Both commands accept `-aa=auto`, `-aa=off`, `-aa=fxaa` and `-aa=msaa4x`.
The window starts in Auto (FXAA without a preset). Headless captures default
to Off so reference images stay reproducible. For programmatic captures use
`headless.Options{AntiAliasing: render.AAFXAA}` alongside the backend and image
size. Software rendering supports FXAA. MSAA 4× needs a multisample-capable
GPU backend. See the [render settings](https://github.com/TrogonEngine/render#anti-aliasing).

For a full game, clone [Waterworks](https://github.com/TrogonEngine/waterworks) and run `CGO_ENABLED=0 go run ./cmd/editor` there. Press Ctrl+G and choose **Run suite**. On Linux, the [missing fuse demo](https://github.com/TrogonEngine/waterworks/tree/main/examples/pumps) also works without a display.

## Build a game

`go run ./cmd/newgame -module example.com/mygame ../mygame` creates a small game to change. [Make a game](docs/getting-started.md) goes on from there to editing, testing and packaging.

To start from scratch, see [NewSimulation](trogon.go) and its [test](trogon_test.go), or pick individual [modules](docs/repositories.md).

Write a plugin in Go with `core.Plugin` and compile it into the game. The [platforms example](examples/platforms) moves entities on the fixed tick and renders the result. Use [process plugins](plugin/README.md) to call a separate Go, Rust, C++ or other executable instead. The three example plugins steer a crowd with a cached flow field and Trogon navigation checks every step.

Run `GOWORK=off bash tools/check.sh -short` for integration checks.

## Native GPU roadmap

[platform](https://github.com/TrogonEngine/platform) handles windowing, input and presentation. [gpu](https://github.com/TrogonEngine/gpu) provides graphics and compute backends. The native API will target Vulkan first and keep WebGPU available for browsers.

1. **Measure first.** Compare windowed and headless capabilities on the same adapter. Track draw counts and frame times in [Waterworks](https://github.com/TrogonEngine/waterworks).
2. **Prototype on Vulkan.** Move window device creation from `platform` to `gpu` and expose memory and synchronization controls. Keep scene passes in [render](https://github.com/TrogonEngine/render) and compile WGSL to SPIR-V with [shader](https://github.com/TrogonEngine/shader).
3. **Verify and expand.** Verify that culling preserves every pixel. Compare draw counts and require no regression in p99 frame time on the same route. Then bring the API to Direct3D 12 and Metal. Keep software rendering and headless tests.

[Module guide](docs/modules.md) · [Platform support](docs/platforms.md) · [Playtest lab](docs/playtest-lab.md) · [Roadmap](docs/roadmap.md) · [Plano em português](docs/authoring.pt-BR.md)

No project-wide license selected. See [third-party licenses](tools/lint/licences.txt).
