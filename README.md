# Trogon

A modular 3D engine in Go. Trogon includes a simulation kernel, world and rendering plugins, a scene editor toolkit, an asset pipeline and a headless host. [The Waterworks](https://github.com/TrogonEngine/waterworks) is a separate game using these packages.

## Run a project

Use Go 1.27.1 from the module root.

```sh
export CGO_ENABLED=0
go run ./examples/minimal -project ./examples/minimal
go run ./cmd/headless -backend software -out cubes.png
go run ./cmd/window
```

The [minimal project](examples/minimal) opens a standalone scene, edits it, runs undo and redo, simulates a tick from unsaved state and reopens a saved copy. The window demo needs a desktop and a compatible graphics backend. For a static CPU-only build without a renderer, use `go build -tags nullbackend -o /tmp/trogon-headless ./cmd/headless`.

## Packages

| Path | Purpose |
| --- | --- |
| [core](core) | Plugin lifecycle, scheduling, commands and replay |
| [contracts](contracts) | Data types and capability interfaces |
| [plugins](plugins) | Implementations including GoGPU rendering, audio, physics and assets |
| [editor](editor) | Documents, browser, merging, history and [project loading](editor/project) |
| [headless](headless) | Offscreen command with application-defined scenes and flags |
| [cmd](cmd) | Window, headless, assetbake, scenefmt and optional MCP bridge |

The engine has no dependency on the reference game. The graphical editor for that game lives in its repository. Keep the [audio fork](https://github.com/TrogonEngine/audio) replacement from [go.mod](go.mod) in consuming applications until the device changes are available upstream. Spatial mixing uses [audio3d](https://github.com/TrogonEngine/audio3d).

## Checks

```sh
GOWORK=off CGO_ENABLED=0 go test -short ./...
GOWORK=off bash tools/check.sh -short
```

The second command includes cross-builds, schema generation, lint and agent tests. The optional local agent API requires the `agentapi` build tag. The default release excludes it. Legacy God3 schema tags, identifiers and binary signatures preserve compatibility with existing scenes and recordings.

This project is under development. No project-wide license has been selected. See the [dependency inventory](tools/lint/licences.txt) for third-party modules.
