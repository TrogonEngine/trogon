# Working with the split modules

See the [ownership map](repositories.md), [feature queue](roadmap.md) and [issue guide](../CONTRIBUTING.md) before planning a cross-repository change.

The SDK pins a tested set of component revisions. Go resolves these in a standalone checkout. A workspace can override individual revisions while you edit multiple repositories.

```sh
mkdir trogon-dev && cd trogon-dev
for project in trogon core physics navigation animation assets render playtest editor agents waterworks; do
  git clone "https://github.com/TrogonEngine/$project.git"
done
go work init ./trogon ./core ./physics ./navigation ./animation ./assets ./render ./playtest ./editor ./agents ./waterworks
go test -short ./core/... ./editor/... ./agents/... ./playtest/...
go test -tags agentapi -short ./agents/...
(cd trogon && bash tools/check.sh -short)
(cd waterworks && bash tools/check.sh -short)
```

Run the same checks with `GOWORK=off` inside a repository before publishing. A local checkout can otherwise hide a missing requirement. Update in dependency order. Start with core and playtest. Build the rendering, assets, animation, physics and navigation modules against core. The editor consumes assets and rendering. The optional agent API imports the editor's asset browser. The SDK and Waterworks pin the tested components last. The SDK dependency check groups these exact first-party module names for a coordinated update. The audio forks and Audio3D remain separate dependency decisions.

## Import map

Both columns are relative to `github.com/trogonengine/`. Keep subpackage suffixes. Match the most specific prefix first.

| Previous prefix | Current prefix |
| --- | --- |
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

The engine schema lock lives in core. Game components keep their project lock and IDs. The scene format is unchanged. Include the device fork replacement from the SDK go.mod in applications using audio. Go ignores replacement directives in dependencies.

The core package uses the standard library. Its module also contains contracts and world storage. The plain playtest runner needs only the standard library. The [game adapter](https://github.com/TrogonEngine/waterworks/tree/main/cmd/internal/playtest) supplies gameplay parsing and simulation. The [proposal package](https://github.com/TrogonEngine/agents/tree/main/proposal) runs independently of the optional tagged agent server.
