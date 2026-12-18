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

## Build the full workspace

Run this alternative in a fresh directory. Each test pattern names a module because the workspace root has no `go.mod`. The `agentapi` tests start local listeners, including temporary Unix sockets on Linux.

```sh
mkdir trogon-dev && cd trogon-dev
unset GOWORK
export CGO_ENABLED=0
for project in trogon core physics navigation animation assets mixer diagnostics effects text render playtest procedural worlds gameui characters editor agents waterworks; do
  git clone "https://github.com/TrogonEngine/$project.git"
done
go work init ./trogon ./core ./physics ./navigation ./animation ./assets ./mixer ./diagnostics ./effects ./text ./render ./playtest ./procedural ./worlds ./gameui ./characters ./editor ./agents ./waterworks
go test -short ./core/... ./assets/... ./physics/... ./navigation/... ./animation/... ./render/...
go test -short ./mixer/... ./diagnostics/... ./effects/... ./text/... ./editor/... ./agents/... ./playtest/...
go test -tags agentapi -short ./agents/...
go test ./procedural/... ./worlds/... ./gameui/... ./characters/...
go run ./worlds/cmd/worlds -seed 42
go run ./gameui/examples/pause
go run ./characters/examples/dialogue
(cd trogon && bash tools/check.sh -short)
(cd waterworks && bash tools/check.sh -short)
```

Run the same checks with `GOWORK=off` inside a repository before publishing. A local checkout can otherwise hide a missing requirement. Update in dependency order. Start with core and playtest. Build the rendering, assets, animation, physics and navigation modules against core. The editor consumes assets and rendering. The optional agent API imports the editor's asset browser. The SDK and Waterworks pin the tested components last. The SDK dependency check groups these exact first-party module names for a coordinated update. The audio forks and Audio3D remain separate dependency decisions.

## Optional modules

Worlds pins Procedural in its own go.mod. Their workspace entries let you edit them together. Characters and the Game UI root package use only the Go standard library. None of the four require the game, editor or an installed SDK. Add only the modules your application imports.

| Go import | Entry point |
| --- | --- |
| `github.com/trogonengine/procedural` | `Compile`, then `Graph.Walk` |
| `github.com/trogonengine/worlds` | `New(DefaultConfig())`, then `Terrain.Walk` |
| `github.com/trogonengine/gameui` | `Compile`, then `Screen.Layout` |
| `github.com/trogonengine/gameui/paint` | `Painter.Draw` on the same frame that handles input |
| `github.com/trogonengine/ui/style` | `Style.Resolve`, `Style.Scale` and `Draw` for an RGBA target |
| `github.com/trogonengine/characters` | `Assemble`, then `Character.Compile` and `Clip.Sample` |

### Shared Studio styles

The [optional Game UI painter](https://github.com/TrogonEngine/gameui/tree/main/paint) uses the [style module](https://github.com/TrogonEngine/ui/tree/main/style) inside the UI fork. It takes an RGBA target, the frame returned by `Screen.Layout` and a set of hovered, focused and pressed IDs. Supply `Painter.Text` to draw labels. Use `Painter.Resolve` to change the Studio defaults and `Painter.Materials` to register textures and CPU shaders.

The style module has its own import path and no desktop toolkit dependency. When editing styles locally, run these commands from the workspace above.

```sh
git clone https://github.com/TrogonEngine/ui.git
go work use ./ui/style
go test ./ui/style/... ./gameui/paint ./editor/ui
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

Check the **main module's** `go.mod` before changing imports. In this [SDK checkout](../go.mod), the [six replacements](../tools/forks/README.md) select forks for upstream paths. For example, `github.com/gogpu/gogpu` maps to [platform](https://github.com/TrogonEngine/platform), `github.com/gogpu/wgpu` to [gpu](https://github.com/TrogonEngine/gpu) and `github.com/gogpu/naga` to [shader](https://github.com/TrogonEngine/shader).

- When using SDK pins that import upstream paths, keep those paths and copy the matching version-specific `replace` directives into your main module. Go ignores replacements declared by dependencies.
- When the selected modules import `github.com/trogonengine/...` directly, use those same paths. Mixing a fork's path with its upstream path gives distinct Go types. Check [Waterworks](https://github.com/TrogonEngine/waterworks/blob/main/go.mod) independently because the game can pin a different set of modules.

Update direct consumers first. After a dependency change, run `GOWORK=off go mod tidy` in the affected module and review the diff. Check which replacements still match the selected versions with the following command.

```sh
GOWORK=off go list -m -f '{{if .Replace}}{{.Path}} {{.Version}} => {{.Replace.Path}} {{.Replace.Version}}{{end}}' all
```

To work on a fork locally, clone its TrogonEngine repository and add the checkout with `go work use`. Keep local paths out of the published application manifests.

The core package uses the standard library. Its module also contains contracts and world storage. The plain playtest runner needs only the standard library. The [game adapter](https://github.com/TrogonEngine/waterworks/tree/main/cmd/internal/playtest) supplies gameplay parsing and simulation. The [proposal package](https://github.com/TrogonEngine/agents/tree/main/proposal) runs independently of the optional tagged agent server.
