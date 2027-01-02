# Working with the engine folders

The engine is one Go module, `github.com/trogonengine/trogon`. Each part of it is a folder with its own guide, such as [core](../../foundation/core), [render](../../graphics/render) and [editor](../../authoring/editor). See the [folder guide](conventions.md), [ownership map](repositories.md), [feature queue](../plans/roadmap.md) and [issue guide](../../CONTRIBUTING.md) before planning a larger change.

## Choose what to test

Use the [Trogon Go version](../../TROGON_GO_VERSION) selected by this SDK. While you work, test the folder you change and those that use it.

```sh
export GOWORK=off CGO_ENABLED=0
go test -short ./environment/procedural/... ./environment/worlds/...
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

Studio imports `motion` to edit and export compositions. Motion depends on Core and sends textures through the graphics contracts. Only the renderer's `motion_surface_test.go` integration test loads a composition directly to check the resulting pixels.

The headless host composes a game using the SDK root. Its explicit entry covers only that package. Headless and the process plugin may use the specific root helpers listed in the table. The other subsystems keep these dependencies out of production code. Test-only imports are listed by file. Engine packages cannot import commands.

## Check a game against a change

Test each game against the versions in its own `go.mod` first. To try a local engine change in it, put both in a workspace.

```sh
go work init ./trogon ./waterworks
CGO_ENABLED=0 go -C waterworks test -short ./...
```

A test that passes only in the workspace means the game still needs an update of its `go.mod`. An update of the engine may bring a fork along when the new engine requires that version of it. The [dependency check](../../tools/lint/cmd/depcheck/main.go) counts both as one change. Download the engine first with `GOWORK=off go mod download github.com/trogonengine/trogon`, because the check reads its manifest offline.

## Optional packages

A game compiles only the packages it imports. The terrain plugin of Worlds and the presence plugin of Characters use Core. The root package of Procedural uses only the Go standard library.

| Go import | Entry point |
| --- | --- |
| `github.com/trogonengine/trogon/environment/procedural` | `Compile` and `Graph.Walk` for fields, `CompileLayout` and `Plan.Run` for placements |
| `github.com/trogonengine/trogon/environment/worlds` | `New(DefaultConfig())`, then `Terrain.Walk` |
| `github.com/trogonengine/trogon/environment/worlds/terrain` | `terrain.NewPlugin(terrain.DefaultConfig())` in a Core app |
| `github.com/trogonengine/trogon/content/mods/runtime` | `NewPlugin` for headless or graphical games. The optional `content/mods/menu` package adds the F1 overlay. |
| `github.com/trogonengine/trogon/presentation/ui/style` | `Style.Resolve`, `Style.Scale` and `Draw` for an RGBA target |
| `github.com/trogonengine/trogon/actors/characters` | `Assemble`, then `Character.Compile` and `Clip.Sample` |
| `github.com/trogonengine/trogon/actors/characters/presence` | Configure rigs, parts and presets, then call `presence.NewPlugin(cfg)` |

### UI and audio

The [toolkit](../../presentation/ui), its [styles](../../presentation/ui/style) and the [audio drivers](../../audio/drivers) ship in the SDK module. A game can import just the RGBA styling packages without compiling desktop widgets or native drivers. The audio driver package is named `audio`. Use the [mixer](../../audio/mixer) for game voices, buses and spatial audio.

From the SDK root, run the checks for the libraries and their consumers together.

```sh
go test -short ./presentation/ui/... ./audio/mixer/... ./authoring/editor/ui ./authoring/editor/design/uiscreen/... ./authoring/editor/studio
go run ./cmd/uiscreen docs
```

## Old import paths

Use the following imports when updating a game. Keep any suffix after the package name.

| Before | Now |
| --- | --- |
| `github.com/trogonengine/core` | `github.com/trogonengine/trogon/foundation/core` |
| `github.com/trogonengine/render/window` | `github.com/trogonengine/trogon/graphics/render/window` |
| `github.com/trogonengine/ui` (including `/style`) | `github.com/trogonengine/trogon/presentation/ui` (including `/style`) |
| `github.com/trogonengine/audio` | `github.com/trogonengine/trogon/audio/drivers` |

Then replace the old requirements in `go.mod` with `github.com/trogonengine/trogon` and run `go mod tidy`. The scene format is unchanged.

## Fork dependencies

The [SDK](../../go.mod) uses four [graphics forks](repositories.md#upstream-forks)
under their own `github.com/trogonengine/...` module paths. Use these imports
throughout your application. For example, keep GPU types on
`github.com/trogonengine/gpu`. An import of `github.com/gogpu/wgpu` creates
a second set of types. Applications on these pins need no `replace` directives.

Check [Waterworks](https://github.com/TrogonEngine/waterworks/blob/main/go.mod)
separately because the game can select other versions. For a local edit, add
the fork checkout with `go work use` and verify its `module` line matches
the import path. Keep local paths out of published manifests.

To take a new version of a fork, see [versions and releases](versions.md#update-a-fork).

The core package uses only the standard library. The plain playtest runner needs only the standard library. The [game adapter](https://github.com/TrogonEngine/waterworks/tree/main/cmd/internal/playtest) supplies gameplay parsing and simulation. The [proposal package](https://github.com/TrogonEngine/trogon/tree/main/authoring/agents/proposal) runs independently of the optional tagged agent server.
