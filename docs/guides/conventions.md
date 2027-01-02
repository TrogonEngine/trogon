# Finding and organizing SDK code

Choose a folder by the work it owns. Every subsystem lives in a physical area directory. Import its full path under `github.com/trogonengine/trogon`. For example, use `github.com/trogonengine/trogon/simulation/navigation` to find a path.

| Work | Folders | Where the boundary falls |
| --- | --- | --- |
| `foundation/` Runtime and diagnostics | [core](../../foundation/core/README.md), [diagnostics](../../foundation/diagnostics/README.md) | Core owns the lifecycle and contracts. Diagnostics observes the running game. |
| `content/` Assets and extensions | [assets](../../content/assets/README.md), [mods](../../content/mods/README.md), [plugin](../../content/plugin/README.md) | Separate loading assets, applying data mods and hosting executable extensions. |
| `simulation/` Movement and decisions | [physics](../../simulation/physics/README.md), [navigation](../../simulation/navigation/README.md), [ai](../../simulation/ai/README.md) | AI actions can use pathfinding. A game can request a path independently of a behavior tree. |
| `actors/` Characters and animation | [characters](../../actors/characters/README.md), [animation](../../actors/animation/README.md), [posegraph](../../actors/posegraph/README.md) | Characters use skeletal animation. Posegraph connects animation to rendering. |
| `environment/` Generated worlds | [procedural](../../environment/procedural/README.md), [worlds](../../environment/worlds/README.md) | Studio and agents share [graph nodes](../../environment/procedural/graphfile). Worlds owns the terrain. |
| `graphics/` Rendering and scenes | [render](../../graphics/render/README.md), [scene3d](../../graphics/scene3d/README.md), [effects](../../graphics/effects/README.md) | Scene3D composes a scene. Effects simulates particles. Render draws the result. |
| `presentation/` Screens and typography | [ui](../../presentation/ui/README.md), [text](../../presentation/text/README.md), [motion](../../presentation/motion/README.md) | Text owns [plural rules](../../presentation/text/locale) and shaping. UI owns widgets and screen files. Motion plays title cards and overlays. |
| `audio/` Audio | [mixer](../../audio/mixer/README.md), [audio3d](../../audio/audio3d/README.md), [drivers](../../audio/drivers/README.md) | Spatial processing and device drivers have separate packages so offline mixing works independently. |
| `network/` Networking and services | [netcode](../../network/netcode/README.md), [steam](../../network/steam/README.md) | Games can run network sessions without Steam. |
| `authoring/` Studio and automation | [editor](../../authoring/editor/README.md), [agents](../../authoring/agents/README.md) | Studio owns project state, undo and approval UI. Agents own proposals and tool adapters. |
| `testing/` Tests and unattended runs | [playtest](../../testing/playtest/README.md), [headless](../../testing/headless/README.md), [trogontest](../../testing/trogontest/README.md) | Choose a scenario runner, an offscreen game host or helpers for Go tests. |

## Inside a subsystem

The subsystem root owns its public package, overview and guide. Keep the files of a single Go package together, including its tests. Add a feature directory when several packages belong together. A directory that just groups packages needs no Go file or forwarding API.

| Subsystem | Feature directories |
| --- | --- |
| Studio | `workspace/` handles documents, checkout, projects and merging. `design/` contains screen, graph and world editing. `panels/` contains asset browsing, inspectors and previews. The application starts in `cmd/studio/`. |
| Renderer | `backend/` contains the GPU and null implementations. `pipeline/` handles shader translation. `resources/` handles loading, geometry and textures. `scene/`, `lighting/` and `media/` group drawing, light transport and media packages. |
| UI | `input/` groups focus, gestures, events and dragging. `drawing/` groups drawing primitives, composition and text effects. `motion/` groups animation and transitions. |
| Networking | `transport/` contains relays, traversal and WebSockets. `services/` contains discovery, lobby and voice packages. |
| Mods | `gameplay/` groups content types such as quests, actors and skills. Pack management, scripting and the runtime stay at the subsystem level. |

For example, import the camera from `github.com/trogonengine/trogon/graphics/render/scene/camera`. From the repository root, run the editor or test the whole graphics area with these commands.

```sh
go run ./authoring/editor/cmd/studio -project authoring/editor/examples/minimal
go test -short ./graphics/...
```

## Files and dependencies

- Start in `README.md` for the scope and package map. Link to `GUIDE.md` for a runnable walkthrough. Put additional topics under `docs/`. Keep licenses beside the code they cover.
- Use one Go package for code that shares private state. Group files by feature, as in `light_plan.go`, `light_plan_test.go` and `light_plan_bench_test.go`. Keep Go platform suffixes last, before `_test` when applicable. Put fixtures in the owning package's `testdata/`.
- Use a subpackage when callers can use a capability independently. Use a local `internal/` package for details confined to its parent tree. A folder such as `ai` can group packages without a root Go file.
- When two packages implement the same rule, put it with the type or domain that owns it. The [screen file](../../presentation/ui/screen/edit.go) owns tree mutations. The [designer](../../presentation/ui/screen/designer/scope.go) chooses which conditional properties to edit. Studio manages multi-selection and the project journal.
- Keep reusable logic independent of the command or editor that calls it. Follow [the import rules](modules.md#folder-boundaries) when changing a dependency.

## Commands and examples

Run general commands from `cmd/<name>` and put new standalone demos in `examples/<area>/<name>`. See the [demo index](../../examples/README.md). The [UI screen command](../../cmd/uiscreen) and [HUD](../../examples/ui/hud/README.md) can be tried together from the SDK root.

```sh
go run ./cmd/uiscreen run ./examples/ui/hud
```

Studio owns its [commands](../../authoring/editor/cmd) and [embedded projects](../../authoring/editor/examples/examples.go). The [MCP bridge](../../authoring/agents/cmd/mcp-bridge) needs agent internals. The [qualification tool](../../graphics/render/cmd/qualify) belongs to the renderer. The [schema generator fixture](../../foundation/core/tools/schemagen/example) tests generated code. The [lamps project](../../testing/playtest/example/lamps) is a release verification fixture. Keep these paths stable. Data-only examples shipped with a format can stay beside it.

## Files shared across platforms

- W1. Format scenes and prefabs with [scenefmt](../../cmd/scenefmt).
- W6. Save by writing a temporary file alongside the target, syncing, renaming and syncing the directory as in [the scene writer](../../tools/scenefmt/scenefmt.go).
- W9. Given the same inputs and settings, a bake must produce identical bytes across machines.
- W10. Check [asset limits](../../foundation/core/contracts/assets/limits.go) before allocating.
- W12. Use LF line endings, NFC filenames and paths that remain distinct after case folding.
- W13. Commit each source's metadata alongside it. Check for missing references and duplicate identifiers with [assetcheck](../../tools/assetcheck).

Run `go test -short ./internal/arch -run 'TestFolder'` after moving files. Update examples, embedded paths, the package guide, API snapshots and affected callers together. See [the full checks](modules.md#choose-what-to-test).
