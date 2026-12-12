# Trogon

**Test an AI-suggested level change before it touches your scene.**

Trogon is a 3D engine for building games with automated playtests. Ask an assistant for a change, preview the alternatives, and run the same player routes on the original and the proposal. Inspect what broke before you keep the edit.

In The Waterworks, a player needs to climb stairs without taking a shortcut. **38 cm works. At 39 cm, the player slips over the side of the ledge.** Raising the obstacle by 10 cm in a disposable scene expands the passing range from 29–38 cm to 29–48 cm across three tested approaches. You can reproduce the comparison without a model.

## Try the Playtest lab

Use the paired local Trogon and Waterworks checkouts in a Go workspace. From Waterworks, run `CGO_ENABLED=0 go run ./cmd/editor`. Select **Codex** or **Claude Code** in the left dock. **Ctrl+K** focuses the scene goal and **Ctrl+G** opens the detailed playtest lab. Choose **Run suite** to inspect a failure or **Sweep step height** to find a boundary. **Ask** sends one selected test record through the chosen CLI. **Propose** sends a goal and the selected entity. **Scene edits** lets you inspect and test a proposed change before applying it.

The [product plan](docs/playtest-lab.md) describes the measured example, scope, and next experiments. The engine provides the [experiment runner](editor/experiment) and [proposal protocol](editor/proposal). Waterworks defines what the player can do and what counts as success.

## The missing fuse

A player carries a fuse through the sluice room to start the pumps. After a change to the game, the pumps stay silent. Where do you start looking?

In [The Waterworks](https://github.com/TrogonEngine/waterworks), the pumps should start at tick **729**. We deliberately broke the pickup. The replay caught the first difference at tick **529**. The fuse vanished from the room but never reached the player's inventory.

[Run the missing fuse demo](https://github.com/TrogonEngine/waterworks/tree/main/examples/pumps) on Linux. Watch the same recording pass in the editor and a headless build, then fail in the changed build. You can try it on a machine with no display or GPU.

## How it works

Trogon checks that the recording and the current simulation are [compatible](core/replay.go). The game decides which actions to record and which state matters. [The Waterworks checks that state after every tick](https://github.com/TrogonEngine/waterworks/blob/main/game/session/replay.go).

- **Try an edit before saving.** [Play mode](editor/project) runs a copy of the scene, including unsaved changes.
- **Work on the same scene.** The [merge tool](editor/merge) combines edits to different fields and flags conflicting changes for review.
- **Automate a playtest.** The optional [local agent API](plugins/agentapi) lets tools restore a snapshot and run until a condition is met.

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
