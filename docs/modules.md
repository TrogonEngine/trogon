# Working with the split modules

See the [ownership map](repositories.md), [feature queue](roadmap.md) and [issue guide](../CONTRIBUTING.md) before planning a cross-repository change.

The SDK pins a tested set of component revisions. The [version policy](versions.md) explains how plugin releases are selected. Go resolves these in a standalone checkout. A workspace can override individual revisions while you edit multiple repositories.

## Choose what to test

Use Go 1.27.1. To reproduce an SDK result, start in the SDK checkout and run `GOWORK=off CGO_ENABLED=0 bash tools/check.sh -short`. To test a change shared by two modules, start with just those modules. For example, with sibling checkouts of Procedural and Worlds, run these commands from their parent directory.

```sh
unset GOWORK
go work init ./procedural ./worlds
go env GOWORK
go list -m -f '{{.Path}} {{.Dir}}' github.com/trogonengine/procedural
CGO_ENABLED=0 go test ./procedural/... ./worlds/...
(cd worlds && GOWORK=off CGO_ENABLED=0 go test ./...)
```

If you already have a workspace, use `go work use ./procedural ./worlds` in place of `go work init`. The printed directory should be the local Procedural checkout. The last command checks Worlds against the version pinned in its own `go.mod`. A test that passes only in the workspace can indicate that a dependency update is still needed.

## Check the SDK, components and game on their own pins

A single workspace of every repository's `main` branch can select incompatible APIs. For example, a newer Core may have changed the palette fields Waterworks reads. Test each checkout against its own dependencies first. Add only the modules you are changing to a workspace.

The following Bash commands clone the SDK, components and example game into a fresh directory. Each `go -C` command runs from a module root. The `agentapi` tests start local listeners, including temporary Unix sockets on Linux.

```bash
(
  set -e
  mkdir trogon-dev
  cd trogon-dev
  export GOWORK=off CGO_ENABLED=0
  modules="core physics navigation animation assets mods mixer diagnostics effects text render playtest procedural worlds gameui characters editor agents audio3d"
  for project in trogon $modules waterworks; do
    git clone "https://github.com/TrogonEngine/$project.git"
  done
  for project in $modules; do
    go -C "$project" test -short ./...
  done
  go -C agents test -tags agentapi -short ./...
  go -C worlds run ./cmd/worlds -seed 42
  go -C gameui run ./examples/pause
  go -C characters run ./examples/dialogue
  (cd trogon && bash tools/check.sh -short)
  (cd waterworks && bash tools/check.sh -short)
)
```

Update dependencies before consumers. For example, test Core before Render, then test the editor against the selected Assets and Render revisions. The optional Agents API uses the editor's asset browser. Check the SDK and Waterworks last. The [dependency check](../tools/lint/cmd/depcheck/main.go) lists which direct dependencies count as one coordinated SDK update. Procedural, Worlds and Characters are part of that group. Game UI, Audio3D and the audio fork are separate dependency decisions.

If your game imports UI directly, upgrade the SDK, renderer and UI together only when the new renderer and UI versions exactly match the SDK's `go.mod`. This keeps the GPU event interface consistent across both modules. Download the SDK first with `GOWORK=off go mod download github.com/trogonengine/trogon`. The dependency check reads the cached manifest offline. If the manifest is missing or the versions differ, it counts the UI upgrade separately.

## Optional modules

Worlds pins Procedural in its own `go.mod`. Its terrain plugin and the Characters presence plugin use Core. The root packages of Procedural and Game UI use only the Go standard library. None of the four modules requires Waterworks, the editor or an installed SDK.

| Go import | Entry point |
| --- | --- |
| `github.com/trogonengine/procedural` | `Compile` and `Graph.Walk` for fields, `CompileLayout` and `Plan.Run` for placements |
| `github.com/trogonengine/worlds` | `New(DefaultConfig())`, then `Terrain.Walk` |
| `github.com/trogonengine/worlds/terrain` | `terrain.New(terrain.DefaultConfig())` in a Core app |
| `github.com/trogonengine/mods/runtime` | `NewPlugin` for headless or graphical games. The optional `mods/menu` package adds the F1 overlay. |
| `github.com/trogonengine/gameui` | `Compile`, then `Screen.Layout` |
| `github.com/trogonengine/gameui/paint` | `Painter.Draw` on the same frame that handles input |
| `github.com/trogonengine/ui/style` | `Style.Resolve`, `Style.Scale` and `Draw` for an RGBA target |
| `github.com/trogonengine/characters` | `Assemble`, then `Character.Compile` and `Clip.Sample` |
| `github.com/trogonengine/characters/presence` | Configure rigs, parts and presets, then call `presence.New(cfg)` |

### Shared Studio styles

The [optional Game UI painter](https://github.com/TrogonEngine/gameui/tree/main/paint) uses the [style module](https://github.com/TrogonEngine/ui/tree/main/style) inside the UI fork. It takes an RGBA target, the frame returned by `Screen.Layout` and a set of hovered, focused and pressed IDs. Supply `Painter.Text` to draw labels. Use `Painter.Resolve` to change the Studio defaults and `Painter.Materials` to register textures and CPU shaders.

The style module has its own import path and no desktop toolkit dependency. To edit styles, start in the parent directory of the Game UI and editor checkouts. Include the nested style module explicitly. If a workspace already exists there, use `go work use` in place of `go work init`.

```sh
git clone https://github.com/TrogonEngine/ui.git
unset GOWORK
go work init ./ui/style ./gameui ./editor
CGO_ENABLED=0 go test ./ui/style/... ./gameui/paint ./editor/ui
```

## Import map

Both columns are relative to `github.com/trogonengine/`. Keep subpackage suffixes. Match the most specific prefix first.

| Previous prefix | Current prefix |
| --- | --- |
| `trogon/plugins/audio` | `mixer` |
| `trogon/plugins/diag` | `diagnostics` |
| `trogon/plugins/particles` | `effects` |
| `trogon/plugins/text` | `text` |
| `trogon/assets/fonts` | `text/fonts` |
| `trogon/plugins/scenerender` | `render/scenerender` |
| `trogon/editor/experiment` | `playtest/experiment` |
| `trogon/plugins/agentapi` | `agents/agentapi` |
| `trogon/examples/minimal` | `editor/examples/minimal` |
| `trogon/tools/schemagen` | `core/tools/schemagen` |
| `trogon/plugins/physics` | `physics` |
| `trogon/editor/proposal` | `agents/proposal` |
| `trogon/plugins/assets` | `assets` |
| `trogon/plugins/render` | `render` |
| `trogon/plugins/window` | `render/window` |
| `trogon/cmd/mcp-bridge` | `agents/cmd/mcp-bridge` |
| `trogon/plugins/world` | `core/world` |
| `trogon/plugins/anim` | `animation` |
| `trogon/tools/gpugen` | `render/tools/gpugen` |
| `trogon/plugins/nav` | `navigation` |
| `trogon/plugins/ui` | `editor/ui` |
| `trogon/contracts` | `core/contracts` |
| `trogon/testscene` | `render/testscene` |
| `trogon/editor` | `editor` |
| `trogon/core` | `core` |

The engine schema lock lives in core. Game components keep their project lock and IDs. The scene format is unchanged.

## Fork dependencies

The [SDK](../go.mod) uses seven [TrogonEngine forks](repositories.md#seven-upstream-forks)
under their own `github.com/trogonengine/...` module paths. Use these imports
throughout your application. For example, keep GPU types on
`github.com/trogonengine/gpu`. An import of `github.com/gogpu/wgpu` creates
a second set of types. Applications on these pins need no `replace` directives.

Check [Waterworks](https://github.com/TrogonEngine/waterworks/blob/main/go.mod)
separately because the game can select other versions. For a local edit, add
the fork checkout with `go work use` and verify its `module` line matches
the import path. Keep local paths out of published manifests.

Update direct consumers first. In each affected module, run the following
commands and review the changes to `go.mod` and `go.sum`.

```sh
GOWORK=off go mod tidy
GOWORK=off go list -m all
```

The core package uses the standard library. Its module also contains contracts and world storage. The plain playtest runner needs only the standard library. The [game adapter](https://github.com/TrogonEngine/waterworks/tree/main/cmd/internal/playtest) supplies gameplay parsing and simulation. The [proposal package](https://github.com/TrogonEngine/agents/tree/main/proposal) runs independently of the optional tagged agent server.
