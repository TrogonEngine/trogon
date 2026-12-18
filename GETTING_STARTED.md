# Trogon

![Trogon above the Waterworks](docs/brand/trogon-banner.png)

Trogon is a game engine in Go for 3D and 2D, built without a C compiler. Edit a scene in [Studio](https://github.com/TrogonEngine/editor), replay a route and find the first tick where the result changes.

**[Guide](https://trogonengine.github.io/docs/guide/)** · [All modules](https://trogonengine.github.io/docs/#modules) · [Changelog](CHANGELOG.md) · [Roadmap](docs/roadmap.md)

This repository is the SDK. It pins a tested set of modules and holds the integration tests and command-line tools. Trogon is before 1.0: a release can change an API or a file format in place.

## Run a demo

With Go 1.27.1, render a frame on the CPU or open a desktop window.

```sh
git clone https://github.com/TrogonEngine/trogon.git
cd trogon
export CGO_ENABLED=0
go run ./cmd/headless -backend software -out cubes.png
go run ./cmd/window
```

For a detailed still on Vulkan, render at twice the requested width and height with 4× MSAA. The final PNG keeps the requested dimensions.

```sh
go run ./cmd/headless -scene room -backend vulkan -width 1280 -height 720 -supersample -aa msaa4x -out room.png
```

Headless `-supersample` shades four times as many pixels and needs more memory. Omit it for faster iteration.

Both commands accept `-aa` with `auto`, `off`, `fxaa`, `msaa4x`, `spatial` or `quality`. Choose `spatial` to smooth edges after color grading. Choose `quality` to combine that filter with 4× MSAA where supported. The window defaults to `auto` and headless to `off`. The software backend has no MSAA. See the [render settings](https://trogonengine.github.io/docs/render/).

To watch a character visit every landmark in a generated world, run the [terrain tour](cmd/internal/tour). The second command replays the same seed without a window and checks that changing the worker count or restoring a checkpoint preserves the final state.

```sh
go run ./cmd/window -tour -seed 42 -ci
go test -count=1 -v -run '^TestTour$/^seed_42$' ./cmd/internal/tour
```

Compare the tick count and hash in both outputs. For this revision, seed 42 finishes at tick 7526 with hash `2c164e4b29a13ce0`.

The [saved grove](cmd/internal/tour/testdata/grove.json) moves the first destination two metres, removes a tree, moves another and adds one. Run the same edited world with and without a window.

~~~sh
go run ./cmd/window -tour -seed 42 -tour-edits cmd/internal/tour/testdata/grove.json -ci
go test -count=1 -v -run '^TestEditedTour$' ./cmd/internal/tour
~~~

The edited route reaches all five destinations in 7,294 ticks. Its checkpoint replay ends with hash `a60360d530b8ede2`. Use the original seed to reproduce it. A new layout can remove an edit's source. The terrain plugin logs these conflicts and keeps the file intact.

The [crossing tour](cmd/internal/tour/crossing.go) crosses the roof and bridge in both directions, descends the bank and walks through the lower passage and back. The camera shortens its follow distance under the ceiling. This route replaces the road network, so use it without `-tour-edits`.

~~~sh
go run ./cmd/window -tour -tour-crossing -ci -seed 42
go test -count=1 -v -run '^TestCrossingTour$' ./cmd/internal/tour
~~~

Seed 42 reaches six stops in 2,827 ticks. The window and checkpoint runs agree on hash `911ad39ca2521f26`.

To see a hundred people on the roads of the same world, one of whom stops and speaks in a close-up, run the [crowd](cmd/internal/crowd):

```sh
go run ./cmd/window -crowd
```

For a full game, clone [Waterworks](https://github.com/TrogonEngine/waterworks) and run `CGO_ENABLED=0 go run ./cmd/editor` there. Press Ctrl+G and choose **Run suite**. On Linux, the [missing fuse demo](https://github.com/TrogonEngine/waterworks/tree/main/examples/pumps) also works without a display.

### Walk together

Run these commands in two terminals on one machine. In the second terminal, replace `INVITATION` with the value printed after `-join` by the host.

```sh
# Host
go run ./cmd/together -host 127.0.0.1:7777

# Guest
go run ./cmd/together -join INVITATION
```

Move with W, A, S and D. Turn with the arrow keys or drag the mouse. For a second machine on your LAN, bind the host to its LAN address. A wildcard such as `:7777` puts the loopback address in the invitation unless you set `-address` to the host's reachable address and port. Keep each invitation private. It includes the player's key and lets that player reconnect.

When late input corrects another player's position, the game displays the correction over 100 ms. Joins and jumps over 3 m take effect immediately. The simulation, camera and local controls use the current position throughout.

For a replay check, add `-headless -ticks 3600` to both commands. The players walk automatically and print the state hash at tick 3600. The hashes should match. Use a multiple of four for `-ticks`.

To add multiplayer to your game, see [the public netcode packages](docs/multiplayer.md). Run `go run ./examples/multiplayer` to watch two headless players reconnect after a simulated outage and compare confirmed state.

## Run the integrated workspace

Follow the [workspace guide](workspace/README.md) to export the 17 pinned modules, launch Pine Crossing in Studio and verify both headless MCP modes. The workspace reproduces a fixed source snapshot independently of this checkout’s standalone Go dependencies.

## Run a headless agent

Use the [lightweight MCP launcher](docs/agent-lite.md) to step a simulation from an MCP client. The default mode runs without graphics. Pass a rate from 1 to 5 to allow on-demand software thumbnails, measured in frames per second.

## Modules

Each module has its own repository, version and tests. A game imports the ones it needs.

| Area | Modules |
| --- | --- |
| Foundation | [core](https://github.com/TrogonEngine/core), [assets](https://github.com/TrogonEngine/assets), [diagnostics](https://github.com/TrogonEngine/diagnostics) |
| Simulation | [physics](https://github.com/TrogonEngine/physics), [navigation](https://github.com/TrogonEngine/navigation), [animation](https://github.com/TrogonEngine/animation), [characters](https://github.com/TrogonEngine/characters), [effects](https://github.com/TrogonEngine/effects) |
| Picture and interface | [render](https://github.com/TrogonEngine/render), [text](https://github.com/TrogonEngine/text), [gameui](https://github.com/TrogonEngine/gameui) |
| Sound | [mixer](https://github.com/TrogonEngine/mixer), [audio3d](https://github.com/TrogonEngine/audio3d) |
| Generation | [procedural](https://github.com/TrogonEngine/procedural), [worlds](https://github.com/TrogonEngine/worlds) |
| Tools | [editor](https://github.com/TrogonEngine/editor), [agents](https://github.com/TrogonEngine/agents), [playtest](https://github.com/TrogonEngine/playtest) |
| Forks | [platform](https://github.com/TrogonEngine/platform), [gpu](https://github.com/TrogonEngine/gpu), [shader](https://github.com/TrogonEngine/shader), [canvas](https://github.com/TrogonEngine/canvas), [ui](https://github.com/TrogonEngine/ui), [audio](https://github.com/TrogonEngine/audio), [goffi](https://github.com/TrogonEngine/goffi) |

[Who owns what](docs/repositories.md) says where a change belongs.

## Build a game

`go run ./cmd/newgame -module example.com/mygame ../mygame` creates a small game to change. [Make a game](docs/getting-started.md) goes on from there to editing, testing and packaging.

To start from scratch, see [NewSimulation](trogon.go) and its [test](trogon_test.go), or pick individual [modules](docs/repositories.md).

Write a plugin in Go with `core.Plugin` and compile it into the game. The [platforms example](examples/platforms) moves entities on the fixed tick and renders the result. Use [process plugins](plugin/README.md) to call a separate Go, Rust, C++ or other executable instead. The three example plugins steer a crowd with a cached flow field and Trogon navigation checks every step.

## Work on the engine

```sh
GOWORK=off bash tools/check.sh -short   # integration checks
bash packaging/plugins.sh matrix        # the module versions of this checkout
```

[Working with the modules](docs/modules.md) sets up a workspace with all of them. Read [CONTRIBUTING](CONTRIBUTING.md) and the [release policy](docs/versions.md) before you send a change.

## Native GPU roadmap

[platform](https://github.com/TrogonEngine/platform) handles windowing, input and presentation. [gpu](https://github.com/TrogonEngine/gpu) provides graphics and compute backends. The native API will target Vulkan first and keep WebGPU available for browsers.

1. **Measure first.** Compare windowed and headless capabilities on the same adapter. Track draw counts and frame times in [Waterworks](https://github.com/TrogonEngine/waterworks).
2. **Prototype on Vulkan.** Move window device creation from `platform` to `gpu` and expose memory and synchronization controls. Keep scene passes in [render](https://github.com/TrogonEngine/render) and compile WGSL to SPIR-V with [shader](https://github.com/TrogonEngine/shader).
3. **Verify and expand.** Verify that culling preserves every pixel. Compare draw counts and require no regression in p99 frame time on the same route. Then bring the API to Direct3D 12 and Metal. Keep software rendering and headless tests.

## Documentation

- [Platform support](docs/platforms.md): what was measured on each system, and what was not
- [Playtest lab](docs/playtest-lab.md)
- [Scene merge driver](docs/scene-merge.md) for Git
- [Checking release assets](docs/asset-checks.md)
- [Process plugins](plugin/README.md) in other languages
- [Plano em português](docs/authoring.pt-BR.md)

## License

No license has been chosen for the project yet. See the [licenses of its dependencies](tools/lint/licences.txt).
