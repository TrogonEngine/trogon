# Trogon

![Trogon above the Waterworks](docs/brand/trogon-banner.png)

Trogon is a modular Go engine for 3D and 2D games. Edit a scene in [Studio](https://github.com/TrogonEngine/editor), replay a route and find the first tick where the result changes.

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

Run `GOWORK=off bash tools/check.sh -short` for integration checks.

[Module guide](docs/modules.md) · [Playtest lab](docs/playtest-lab.md) · [Roadmap](docs/roadmap.md) · [Plano em português](docs/authoring.pt-BR.md)

No project-wide license selected. See [third-party licenses](tools/lint/licences.txt).
