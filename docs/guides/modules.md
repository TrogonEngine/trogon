# Working with the engine folders

The engine is one Go module, `github.com/trogonengine/trogon`. Each part of it is a folder with its own guide, such as [core](../../core), [render](../../render) and [editor](../../editor). See the [ownership map](repositories.md), [feature queue](../plans/roadmap.md) and [issue guide](../../CONTRIBUTING.md) before planning a larger change.

## Choose what to test

Use Go 1.27.1. While you work, test the folder you change and those that use it.

```sh
export GOWORK=off CGO_ENABLED=0
go test -short ./procedural/... ./worlds/...
```

Before a pull request, run the same groups as CI. Without a group name the script runs all of them.

```sh
bash tools/check.sh -short static
bash tools/check.sh -short test test-editor
bash tools/check.sh -short test-render
bash tools/check.sh -short test-sdk
bash tools/check.sh cross-build
```

## Folder boundaries

A folder may import only what [TestFolderImports](../../internal/arch/folders_test.go) lists for it. For example, Physics may use Core but not Render. The test covers test files and files behind build tags, and it fails on an entry that nothing uses any more. A new entry is a design decision, so it needs the owner's review.

No engine folder may import the SDK root, `cmd/` or the root `internal/`.

## Check a game against a change

Test each game against the versions in its own `go.mod` first. To try a local engine change in it, put both in a workspace.

```sh
go work init ./trogon ./waterworks
CGO_ENABLED=0 go -C waterworks test -short ./...
```

A test that passes only in the workspace means the game still needs an update of its `go.mod`. An update of the engine may bring a fork along when the new engine requires that version of it. The [dependency check](../../tools/lint/cmd/depcheck/main.go) counts both as one change. Download the engine first with `GOWORK=off go mod download github.com/trogonengine/trogon`, because the check reads its manifest offline.

## Optional packages

A game compiles only the packages it imports. The terrain plugin of Worlds and the presence plugin of Characters use Core. The root packages of Procedural and Game UI use only the Go standard library.

| Go import | Entry point |
| --- | --- |
| `github.com/trogonengine/trogon/procedural` | `Compile` and `Graph.Walk` for fields, `CompileLayout` and `Plan.Run` for placements |
| `github.com/trogonengine/trogon/worlds` | `New(DefaultConfig())`, then `Terrain.Walk` |
| `github.com/trogonengine/trogon/worlds/terrain` | `terrain.New(terrain.DefaultConfig())` in a Core app |
| `github.com/trogonengine/trogon/mods/runtime` | `NewPlugin` for headless or graphical games. The optional `mods/menu` package adds the F1 overlay. |
| `github.com/trogonengine/trogon/gameui` | `Compile`, then `Screen.Layout` |
| `github.com/trogonengine/trogon/gameui/paint` | `Painter.Draw` on the same frame that handles input |
| `github.com/trogonengine/ui/style` | `Style.Resolve`, `Style.Scale` and `Draw` for an RGBA target |
| `github.com/trogonengine/trogon/characters` | `Assemble`, then `Character.Compile` and `Clip.Sample` |
| `github.com/trogonengine/trogon/characters/presence` | Configure rigs, parts and presets, then call `presence.New(cfg)` |

### Shared Studio styles

The [optional Game UI painter](https://github.com/TrogonEngine/trogon/tree/main/gameui/paint) uses the [style module](https://github.com/TrogonEngine/ui/tree/main/style) inside the UI fork. It takes an RGBA target, the frame returned by `Screen.Layout` and a set of hovered, focused and pressed IDs. Supply `Painter.Text` to draw labels. Use `Painter.Resolve` to change the Studio defaults and `Painter.Materials` to register textures and CPU shaders.

The style module has its own import path and no desktop toolkit dependency. To edit styles next to the engine, start in the parent directory of the checkout and include the nested style module explicitly.

```sh
git clone https://github.com/TrogonEngine/ui.git
unset GOWORK
go work init ./trogon ./ui/style
CGO_ENABLED=0 go -C trogon test ../ui/style/... ./gameui/paint ./editor/ui
```

## Old import paths

The folders were modules of their own until December 2026. Put `trogon/` in front of the old module name and keep the rest of the path.

| Before | Now |
| --- | --- |
| `github.com/trogonengine/core` | `github.com/trogonengine/trogon/core` |
| `github.com/trogonengine/render/window` | `github.com/trogonengine/trogon/render/window` |
| `github.com/trogonengine/ui` and the other forks | unchanged |

Then replace the old requirements in `go.mod` with `github.com/trogonengine/trogon` and run `go mod tidy`. The scene format is unchanged.

## Fork dependencies

The [SDK](../../go.mod) uses seven [TrogonEngine forks](repositories.md#seven-upstream-forks)
under their own `github.com/trogonengine/...` module paths. Use these imports
throughout your application. For example, keep GPU types on
`github.com/trogonengine/gpu`. An import of `github.com/gogpu/wgpu` creates
a second set of types. Applications on these pins need no `replace` directives.

Check [Waterworks](https://github.com/TrogonEngine/waterworks/blob/main/go.mod)
separately because the game can select other versions. For a local edit, add
the fork checkout with `go work use` and verify its `module` line matches
the import path. Keep local paths out of published manifests.

To take a new version of a fork, see [versions and releases](versions.md#update-a-fork).

The core package uses only the standard library. The plain playtest runner needs only the standard library. The [game adapter](https://github.com/TrogonEngine/waterworks/tree/main/cmd/internal/playtest) supplies gameplay parsing and simulation. The [proposal package](https://github.com/TrogonEngine/trogon/tree/main/agents/proposal) runs independently of the optional tagged agent server.
