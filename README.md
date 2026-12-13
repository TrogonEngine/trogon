# Trogon

![Trogon Engine emblem and a trogon overlooking the waterfalls of the Waterworks](docs/brand/trogon-banner.png)

**Try a level change. Replay the same route. See what breaks.**

Trogon is a modular game engine for **3D and 2D games**, with 3D as its primary focus. The current editor and rendering tools center on 3D scenes. Both kinds of projects can use the simulation, input, audio, replay and playtest modules.

In the Waterworks example for [Trogon Studio](https://github.com/TrogonEngine/editor), ask Codex or Claude Code for a level change, preview it on a copy, and run the same player routes through both versions. Review the first failed step before you keep the edit.

On one test route, the player must climb stairs without taking a shortcut. **38 cm works. At 39 cm, the player slips over the side of the ledge.** Raising the obstacle by 10 cm in a disposable scene expands the passing range from 29–38 cm to 29–48 cm across three tested approaches. You can reproduce the comparison without a model.

## Engine roadmap

[Feature queue and issue drafts](docs/roadmap.md) · [Repository map](docs/repositories.md) · [Plano em português](docs/authoring.pt-BR.md)

These modules can be used from a standalone checkout. See [the module guide](docs/modules.md) to run them together.

| Module | What you can try |
| --- | --- |
| [Trogon Procedural](https://github.com/TrogonEngine/procedural) | Compile and sample a seeded graph across independent regions |
| [Trogon Worlds](https://github.com/TrogonEngine/worlds) | Generate a terrain preview or export cells as JSON Lines |
| [Trogon Game UI](https://github.com/TrogonEngine/gameui) | Lay out a pause menu, [paint it](https://github.com/TrogonEngine/gameui/tree/main/paint) with Studio styles and verify that keyboard and pointer activate the same action |
| [Trogon Characters](https://github.com/TrogonEngine/characters) | Assemble a character preset and sample facial animation at a playback time |

## Try the Playtest lab

Clone [Waterworks](https://github.com/TrogonEngine/waterworks). Its `go.mod` pins the SDK and the component modules. From Waterworks, run `CGO_ENABLED=0 go run ./cmd/editor`. Select **Codex** or **Claude Code** in the left dock. **Ctrl+K** focuses the scene goal and **Ctrl+G** opens the detailed playtest lab. Choose **Run suite** to inspect a failure or **Sweep step height** to find a boundary. **Ask** sends one selected test record through the chosen CLI. **Propose** sends a goal and the selected entity. **Scene edits** lets you inspect and test a proposed change before applying it.

The [product plan](docs/playtest-lab.md) describes the measured example, scope, and next experiments. The engine provides the [experiment runner](https://github.com/TrogonEngine/playtest/tree/main/experiment) and [proposal protocol](https://github.com/TrogonEngine/agents/tree/main/proposal). Waterworks defines what the player can do and what counts as success.

## The missing fuse

A player carries a fuse through the sluice room to start the pumps. After a change to the game, the pumps stay silent. Where do you start looking?

In [The Waterworks](https://github.com/TrogonEngine/waterworks), the pumps should start at tick **729**. We deliberately broke the pickup. The replay caught the first difference at tick **529**. The fuse vanished from the room but never reached the player's inventory.

[Run the missing fuse demo](https://github.com/TrogonEngine/waterworks/tree/main/examples/pumps) on Linux. Watch the same recording pass in the editor and a headless build, then fail in the changed build. You can try it on a machine with no display or GPU.

## How it works

Trogon checks that the recording and the current simulation are [compatible](https://github.com/TrogonEngine/core/blob/main/replay.go). The game decides which actions to record and which state matters. [The Waterworks checks that state after every tick](https://github.com/TrogonEngine/waterworks/blob/main/game/session/replay.go).

- **Try an edit before saving.** [Play mode](https://github.com/TrogonEngine/editor/tree/main/project) runs a copy of the scene, including unsaved changes.
- **Work on the same scene.** The [merge tool](https://github.com/TrogonEngine/editor/tree/main/merge) combines edits to different fields and flags conflicting changes for review.
- **Automate a playtest.** The optional [local agent API](https://github.com/TrogonEngine/agents/tree/main/agentapi) lets tools restore a snapshot and run until a condition is met.

## Run a project

Use Go 1.27.1 from the module root.

```sh
export CGO_ENABLED=0
go run github.com/trogonengine/editor/examples/minimal -project "$(go list -m -f '{{.Dir}}' github.com/trogonengine/editor)/examples/minimal"
go run ./cmd/headless -backend software -out cubes.png
go run ./cmd/window
```

The [minimal project](https://github.com/TrogonEngine/editor/tree/main/examples/minimal) opens a standalone scene, edits it, runs undo and redo, simulates a tick from unsaved state and reopens a saved copy. The window demo needs a desktop and a compatible graphics backend. For a static CPU-only build without a renderer, use `go build -tags nullbackend -o /tmp/trogon-headless ./cmd/headless`.

## Choose a module

Use [NewSimulation](trogon.go) for a windowless world with collision detection. The [example](trogon_test.go) uses the navigation route and a walk animation to record a playtest result. Applications can also import only the components they use.

| Go module under `github.com/trogonengine/` | Responsibility |
| --- | --- |
| [core](https://github.com/TrogonEngine/core) | Runtime, scheduler, replay, shared contracts and world storage for Trogon |
| [physics](https://github.com/TrogonEngine/physics) | Collision queries and character motion for Trogon |
| [navigation](https://github.com/TrogonEngine/navigation) | Grid baking, regional navigation and pathfinding for Trogon |
| [animation](https://github.com/TrogonEngine/animation) | Skeletal poses, animation playback and blending for Trogon |
| [assets](https://github.com/TrogonEngine/assets) | Asset loading, import, baking and hot reload for Trogon |
| [render](https://github.com/TrogonEngine/render) | GoGPU rendering, window surfaces and scene extraction for Trogon |
| [playtest](https://github.com/TrogonEngine/playtest) | Deterministic scenario reports, fault checks and parameter sweeps |
| [editor](https://github.com/TrogonEngine/editor) | Scene editor, documents, undo, project browsing and editing tools for Trogon |
| [agents](https://github.com/TrogonEngine/agents) | Codex and Claude Code proposals, optional agent API and MCP bridge for Trogon |
| [audio3d](https://github.com/TrogonEngine/audio3d) | Spatial audio |
| [audio](https://github.com/TrogonEngine/audio) | GoGPU device backend fork |
| [waterworks](https://github.com/TrogonEngine/waterworks) | Reference game, game-specific editor and authored playtests |

This repository composes the modules. It also contains the [headless host](headless), [commands](cmd), [audio mixer](plugins/audio), diagnostics, particle and text plugins, and integration checks.

### Run the standalone editor

```sh
git clone https://github.com/TrogonEngine/editor.git
cd editor
CGO_ENABLED=0 go run ./cmd/editor
```

The standalone editor renders transform markers as cubes. For the full game scene, model requests and playtest lab, run the Waterworks editor. The [migration guide](docs/modules.md) maps the old imports to their new homes and explains how to develop across repositories.

The engine has no dependency on the reference game. Applications should copy the relevant [fork replacements](docs/modules.md#fork-dependencies) from [go.mod](go.mod) because Go only applies replacements from the main module or workspace. Spatial mixing uses [audio3d](https://github.com/TrogonEngine/audio3d).

## Checks

```sh
GOWORK=off CGO_ENABLED=0 go test -short ./...
GOWORK=off bash tools/check.sh -short
```

The second command includes cross-builds, schema generation, lint and agent tests. The optional local agent API requires the `agentapi` build tag. The default release excludes it. Legacy God3 schema tags, identifiers and binary signatures preserve compatibility with existing scenes and recordings.

This project is under development. No project-wide license has been selected. See the [dependency inventory](tools/lint/licences.txt) for third-party modules.
