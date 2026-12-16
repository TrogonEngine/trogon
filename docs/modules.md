# Working with the split modules

See the [ownership map](repositories.md), [feature queue](roadmap.md) and [issue guide](../CONTRIBUTING.md) before planning a cross-repository change.

The SDK pins a tested set of component revisions. The [version policy](versions.md) explains how plugin releases are selected. Go resolves these in a standalone checkout. A workspace can override individual revisions while you edit multiple repositories.

```sh
mkdir trogon-dev && cd trogon-dev
for project in trogon core physics navigation animation assets mixer diagnostics effects text render playtest procedural worlds gameui characters editor agents waterworks; do
  git clone "https://github.com/TrogonEngine/$project.git"
done
go work init ./trogon ./core ./physics ./navigation ./animation ./assets ./mixer ./diagnostics ./effects ./text ./render ./playtest ./procedural ./worlds ./gameui ./characters ./editor ./agents ./waterworks
go test -short ./core/... ./mixer/... ./diagnostics/... ./effects/... ./text/... ./editor/... ./agents/... ./playtest/...
go test -tags agentapi -short ./agents/...
go test ./procedural/... ./worlds/... ./gameui/... ./characters/...
go run ./worlds/cmd/worlds -seed 42
go run ./gameui/examples/pause
go run ./characters/examples/dialogue
(cd trogon && bash tools/check.sh -short)
(cd waterworks && bash tools/check.sh -short)
```

Run the same checks with `GOWORK=off` inside a repository before publishing. A local checkout can otherwise hide a missing requirement. Update in dependency order. Start with core and playtest. Build the rendering, assets, animation, physics and navigation modules against core. The editor consumes assets and rendering. The optional agent API imports the editor's asset browser. The SDK and Waterworks pin the tested components last. The SDK dependency check groups these exact first-party module names for a coordinated update. Audio and Audio3D remain separate dependency decisions.

If your game imports UI directly, upgrade the SDK, renderer and UI together only when the new renderer and UI versions exactly match the SDK's `go.mod`. This keeps the GPU event interface consistent across both modules. Download the SDK first with `GOWORK=off go mod download github.com/trogonengine/trogon`. The dependency check reads the cached manifest offline. If the manifest is missing or the versions differ, it counts the UI upgrade separately.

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

The SDK and Waterworks use seven [TrogonEngine forks](../tools/forks/README.md), each under its own `github.com/trogonengine/...` module path. Go resolves them like any other requirement, so applications need no `replace` lines. Every module in the graph must import the fork path: one that still imports `github.com/gogpu/wgpu` brings in a second, incompatible copy of its types.

When changing a fork, update its direct consumers first, then the modules above them. Run `GOWORK=off go mod tidy` in each and check the result with `GOWORK=off go list -m all`.

To work on a fork locally, clone its TrogonEngine repository and add the checkout with `go work use`. Keep local paths out of the published application manifests.

The core package uses the standard library. Its module also contains contracts and world storage. The plain playtest runner needs only the standard library. The [game adapter](https://github.com/TrogonEngine/waterworks/tree/main/cmd/internal/playtest) supplies gameplay parsing and simulation. The [proposal package](https://github.com/TrogonEngine/agents/tree/main/proposal) runs independently of the optional tagged agent server.
