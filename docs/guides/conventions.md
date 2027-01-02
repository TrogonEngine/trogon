# Finding and organizing SDK code

Choose a folder by the work it owns. The groups below are for navigation. Import a package directly under `github.com/trogonengine/trogon`. For example, use `github.com/trogonengine/trogon/navigation` to find a path.

| Work | Folders | Where the boundary falls |
| --- | --- | --- |
| Runtime and diagnostics | [core](../../core/README.md), [diagnostics](../../diagnostics/README.md) | Core owns the lifecycle and contracts. Diagnostics observes the running game. |
| Assets and extensions | [assets](../../assets/README.md), [mods](../../mods/README.md), [plugin](../../plugin/README.md) | Separate loading assets, applying data mods and hosting executable extensions. |
| Movement and decisions | [physics](../../physics/README.md), [navigation](../../navigation/README.md), [ai](../../ai/README.md) | AI actions can use pathfinding. A game can request a path independently of a behavior tree. |
| Characters and animation | [characters](../../characters/README.md), [animation](../../animation/README.md), [posegraph](../../posegraph/README.md) | Characters use skeletal animation. Posegraph connects animation to rendering. |
| Generated worlds | [procedural](../../procedural/README.md), [worlds](../../worlds/README.md) | Studio and agents share [graph nodes](../../procedural/graphfile). Worlds owns the terrain. |
| Rendering and scenes | [render](../../render/README.md), [scene3d](../../scene3d/README.md), [effects](../../effects/README.md) | Scene3D composes a scene. Effects simulates particles. Render draws the result. |
| Screens and typography | [ui](../../ui/README.md), [text](../../text/README.md), [motion](../../motion/README.md) | Text owns [plural rules](../../text/locale) and shaping. UI owns widgets and screen files. Motion plays title cards and overlays. |
| Audio | [mixer](../../mixer/README.md) | Spatial processing and device drivers have separate packages so offline mixing works independently. |
| Networking and services | [netcode](../../netcode/README.md), [steam](../../steam/README.md) | Games can run network sessions without Steam. |
| Studio and automation | [editor](../../editor/README.md), [agents](../../agents/README.md) | Studio owns project state, undo and approval UI. Agents own proposals and tool adapters. |
| Tests and unattended runs | [playtest](../../playtest/README.md), [headless](../../headless/README.md), [trogontest](../../trogontest/README.md) | Choose a scenario runner, an offscreen game host or helpers for Go tests. |

## Inside a folder

- Start in `README.md` for the scope and package map. Link to `GUIDE.md` for a runnable walkthrough. Put additional topics under `docs/`. Keep licenses beside the code they cover.
- Use one Go package for code that shares private state. Group files by feature, as in `light_plan.go`, `light_plan_test.go` and `light_plan_bench_test.go`. Keep Go platform suffixes last, before `_test` when applicable. Put fixtures in the owning package's `testdata/`.
- Use a subpackage when callers can use a capability independently. Use a local `internal/` package for details confined to its parent tree. A folder such as `ai` can group packages without a root Go file.
- When two packages implement the same rule, put it with the type or domain that owns it. The [screen file](../../ui/screen/edit.go) owns tree mutations. The [designer](../../ui/screen/designer/scope.go) chooses which conditional properties to edit. Studio manages multi-selection and the project journal.
- Keep reusable logic independent of the command or editor that calls it. Follow [the import rules](modules.md#folder-boundaries) when changing a dependency.

## Commands and examples

Run general commands from `cmd/<name>` and put new standalone demos in `examples/<area>/<name>`. See the [demo index](../../examples/README.md). The [UI screen command](../../cmd/uiscreen) and [HUD](../../examples/ui/hud/README.md) can be tried together from the SDK root.

```sh
go run ./cmd/uiscreen run ./examples/ui/hud
```

Studio owns its [commands](../../editor/cmd) and [embedded projects](../../editor/examples/examples.go). The [MCP bridge](../../agents/cmd/mcp-bridge) needs agent internals. The [qualification tool](../../render/cmd/qualify) belongs to the renderer. The [schema generator fixture](../../core/tools/schemagen/example) tests generated code. The [lamps project](../../playtest/example/lamps) is a release verification fixture. Keep these paths stable. Data-only examples shipped with a format can stay beside it.

## Files shared across platforms

- W1. Format scenes and prefabs with [scenefmt](../../cmd/scenefmt).
- W6. Save by writing a temporary file alongside the target, syncing, renaming and syncing the directory as in [the scene writer](../../tools/scenefmt/scenefmt.go).
- W9. Given the same inputs and settings, a bake must produce identical bytes across machines.
- W10. Check [asset limits](../../core/contracts/assets/limits.go) before allocating.
- W12. Use LF line endings, NFC filenames and paths that remain distinct after case folding.
- W13. Commit each source's metadata alongside it. Check for missing references and duplicate identifiers with [assetcheck](../../tools/assetcheck).

Run `go test -short ./internal/arch -run 'TestFolder'` after moving files. Update examples, embedded paths, the package guide, API snapshots and affected callers together. See [the full checks](modules.md#choose-what-to-test).
