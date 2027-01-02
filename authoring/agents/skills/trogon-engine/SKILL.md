---
name: trogon-engine
description: Start or extend a Trogon Engine game in Go, select the correct SDK or shared Go fork, discover Trogon APIs, or change engine internals. Use for end-to-end game requests, newgame scaffolding, workspace issues and Studio or Harbor development builds.
---

# Trogon Engine

Find the SDK by the `module github.com/trogonengine/trogon` line in `go.mod`. The multi-repository workspace has `trogon/`, `harbor/` and `forks/trogon-go/` alongside each other. Check the applicable `AGENTS.md` and each affected repository's working tree. Target the user's checkout. Other worktrees under `fixes/` and previous packages in `output/` can contain different code.

The paths in these skills follow the SDK with `authoring/`, `foundation/` and `graphics/`. For an older SDK, look up packages in the selected checkout with `go list` or the catalog helper before editing imports.

## Resolve the toolchain and project

In this shared workspace, set these paths from the parent of `trogon/`. In a standalone SDK set `SDK` to the checkout, `GO` to the selected Go executable and `CGO_ENABLED=0`. Check the module's toolchain directive.

```sh
SDK="$PWD/trogon"
GO="$PWD/forks/trogon-go/trogon/go"
"$GO" version
"$GO" -C "$SDK" env GOMOD GOWORK GOROOT
```

For an existing game, set `GAME` to its absolute root. Run `"$GO" -C "$GAME" env GOWORK` and `"$GO" -C "$GAME" list -m -f '{{.Dir}}' github.com/trogonengine/trogon`. Check signatures and examples in that resolved SDK. Harbor can select a different SDK through its own `go.work`. Leave the project's selection intact unless changing it is part of the task.

## Create and exercise a game

For a standalone Go game, use a new or empty destination outside the SDK. Substitute the game's module path and directory. Leave `GOWORK` unset for the game commands so Go finds the generated workspace.

```sh
GAME="$PWD/mygame"
GOWORK=off "$GO" -C "$SDK" run ./cmd/newgame -module example.com/mygame "$GAME"
unset GOWORK
"$GO" -C "$GAME" test -count=1 ./...
```

The module flag sets Go imports. For a named game update the window and error titles in `main.go`, the name and title in `release.json`, and matching instructions and binary paths in `README.md` and `.gitignore`.

The starter embeds `scenes/level.scene`, runs rules in `game/` and draws them through `main.go`, `look.go` and `view.go`. It looks for an entity named `Player` and names starting with `Beacon`. Adapt the objective, inputs, scene, presentation and route tests together. Run the game with `"$GO" -C "$GAME" run .` on a desktop. For a Studio-first project, inspect `authoring/editor/GUIDE.md` and the chosen template's actual main package. For a simulation library, begin at `trogon.go` and `trogon_test.go`.

Use `-pinned` only for a project intended to use published modules. Resolve and test those dependencies with `GOWORK=off` in the game. Review manifest changes. Local SDK features can precede the published version.

## Discover features

Run [scripts/sdk.py](scripts/sdk.py) relative to this skill's directory, with a trusted SDK. It runs the checkout's `-sdk-only` bridge and needs no agent connection. It uses the sibling Go fork when present. Pass `--go` for another toolchain.

```sh
python3 scripts/sdk.py --sdk "$SDK"
python3 scripts/sdk.py --sdk "$SDK" "buoyancy" --limit 3
"$GO" -C "$SDK" doc ./simulation/physics/marine.Waterplane
```

Follow `next_offset` with `--offset` and the same query. Confirm the returned `go_doc` symbol against the selected game SDK. Search source and tests for features beyond the catalog. A recipe describes Go code. Live actions depend on the connected host.

## Continue by task

| Goal | Local starting point | Related skill when available |
| --- | --- | --- |
| Game systems, physics, AI, worlds, saves, mods | `foundation/core/GUIDE.md`, `cmd/newgame/template/game` | `$trogon-gameplay` |
| 2D or 3D graphics, effects, cameras | `examples/render/`, `graphics/scene3d/README.md` | `$trogon-rendering` |
| Import, packs, characters, animation, audio | `content/assets/GUIDE.md`, `audio/mixer/GUIDE.md` | `$trogon-assets` |
| Scene, graph and HUD authoring | `authoring/editor/docs/` | `$trogon-studio` |
| Inspect, play or edit via MCP | `authoring/agents/GUIDE.md` | `$trogon-agents` |
| Replays, regressions and profiling | `docs/guides/studio-tools.md`, `foundation/diagnostics/` | `$trogon-playtest` |
| Online play and servers | `docs/guides/multiplayer.md` | `$trogon-multiplayer` |
| Game builds and exports | `packaging/README.md` | `$trogon-release` |

For changes to the engine, Studio binaries, Harbor integration or Go itself, read [references/development.md](references/development.md).
