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
  modules="core physics navigation animation assets mixer diagnostics effects text render playtest procedural worlds gameui characters editor agents audio3d"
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

Update dependencies before consumers. For example, test Core before Render, then test the editor against the selected Assets and Render revisions. The optional Agents API uses the editor's asset browser. Check the SDK and Waterworks last. The [dependency check](../tools/lint/cmd/depcheck/main.go) lists which direct dependencies count as one coordinated SDK update. Forks, Audio3D and the optional modules below are separate dependency decisions.

## Optional modules

Worlds pins Procedural in its own `go.mod`. Its terrain plugin and the Characters presence plugin use Core. The root packages of Procedural and Game UI use only the Go standard library. None of the four modules requires Waterworks, the editor or an installed SDK.

| Go import | Entry point |
| --- | --- |
| `github.com/trogonengine/procedural` | `Compile` and `Graph.Walk` for fields, `CompileLayout` and `Plan.Run` for placements |
| `github.com/trogonengine/worlds` | `New(DefaultConfig())`, then `Terrain.Walk` |
| `github.com/trogonengine/worlds/terrain` | `terrain.New(terrain.DefaultConfig())` in a Core app |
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

Check the **main module's** `go.mod` before changing imports. In this [SDK checkout](../go.mod), the [six replacements](../tools/forks/README.md) select forks for upstream paths. For example, `github.com/gogpu/gogpu` maps to [platform](https://github.com/TrogonEngine/platform), `github.com/gogpu/wgpu` to [gpu](https://github.com/TrogonEngine/gpu) and `github.com/gogpu/naga` to [shader](https://github.com/TrogonEngine/shader).

- When using SDK pins that import upstream paths, keep those paths and copy the matching version-specific `replace` directives into your main module. Go ignores replacements declared by dependencies.
- When the selected modules import `github.com/trogonengine/...` directly, use those same paths. Mixing a fork's path with its upstream path gives distinct Go types. Check [Waterworks](https://github.com/TrogonEngine/waterworks/blob/main/go.mod) independently because the game can pin a different set of modules.

Update direct consumers first. After a dependency change, run `GOWORK=off go mod tidy` in the affected module and review the diff. Check which replacements still match the selected versions with the following command.

```sh
GOWORK=off go list -m -f '{{if .Replace}}{{.Path}} {{.Version}} => {{.Replace.Path}} {{.Replace.Version}}{{end}}' all
```

For a consumer using a direct fork path, add the matching checkout with `go work use`. Check its `module` line first. A checkout declaring `github.com/trogonengine/platform` will not override imports of `github.com/gogpu/gogpu` by itself. Keep local paths out of published manifests.

The core package uses the standard library. Its module also contains contracts and world storage. The plain playtest runner needs only the standard library. The [game adapter](https://github.com/TrogonEngine/waterworks/tree/main/cmd/internal/playtest) supplies gameplay parsing and simulation. The [proposal package](https://github.com/TrogonEngine/agents/tree/main/proposal) runs independently of the optional tagged agent server.
