# Repository ownership and future splits

The [feature queue](roadmap.md) links to the repository that can prove each result. Keep game rules in a game, shared behavior in the relevant module and integration tests at the boundary where a regression is visible. [Build instructions and import paths](modules.md) describe today's code.

## Product names and code locations

Use functional names for the modules. The product name identifies what developers use. The code location identifies where to contribute today.

| Product | Purpose | Code today |
| --- | --- | --- |
| Trogon Procedural | Execute reusable generation graphs | [procedural](https://github.com/TrogonEngine/procedural) |
| Trogon Worlds | Generate terrain and placement data | [worlds](https://github.com/TrogonEngine/worlds) |
| Trogon Game UI | Lay out screens and route player input | [gameui](https://github.com/TrogonEngine/gameui) |
| Trogon Characters | Assemble characters and play facial tracks | [characters](https://github.com/TrogonEngine/characters) |
| Trogon Studio | Edit scenes and projects | [editor](https://github.com/TrogonEngine/editor) |
| Trogon Mods | Manage game extensions and run bounded gameplay scripts | [mods](https://github.com/TrogonEngine/mods) |
| Trogon Physics | Simulate movement and collisions | [physics](https://github.com/TrogonEngine/physics) |
| Trogon Render | Render scenes | [render](https://github.com/TrogonEngine/render) |
| Trogon Agents | Connect assistants to projects | [agents](https://github.com/TrogonEngine/agents) |

Waterworks remains a playable example. Its scenarios exercise the engine from a consumer project.

## Current ownership

| Repository | Owns | Example of a change to route elsewhere |
| --- | --- | --- |
| [trogon](https://github.com/TrogonEngine/trogon) | SDK composition, tested pins, release matrix and headless host | A pump puzzle belongs in Waterworks |
| [core](https://github.com/TrogonEngine/core) | Runtime, contracts, world, scheduler, scripts, replay and engine schema | A game-specific component stays in its project |
| [render](https://github.com/TrogonEngine/render) | Platform integration, scene extraction, shadows, materials, window surfaces, null and GPU backends | Reproducible device faults go through the fork process below |
| [assets](https://github.com/TrogonEngine/assets) | Source formats, import, baking, dependency tracking and hot reload | The browser and drag interactions live in editor |
| [mods](https://github.com/TrogonEngine/mods) | Mod discovery, load order, scripting, runtime and F1 menu | Pack decoding belongs in Assets. Games define their own events and fields. |
| [physics](https://github.com/TrogonEngine/physics) | Collision, character movement, sweeps and support queries | A particular staircase belongs to its game |
| [navigation](https://github.com/TrogonEngine/navigation) | Grid baking, regional connectivity, pathfinding and invalidation | Patrol objectives belong to gameplay |
| [animation](https://github.com/TrogonEngine/animation) | Pose sampling, clips and blending | Import in assets, GPU joint buffers in render |
| [mixer](https://github.com/TrogonEngine/mixer) | Voices, buses, streaming and playback adapters | Device drivers live in audio |
| [diagnostics](https://github.com/TrogonEngine/diagnostics) | Frame metrics, watchdogs and crash reports | Metric contracts live in core |
| [effects](https://github.com/TrogonEngine/effects) | Deterministic particle emitters | Billboard rendering lives in render |
| [text](https://github.com/TrogonEngine/text) | Localization, shaping and bundled fonts | Widgets belong in Game UI or Studio |
| [audio3d](https://github.com/TrogonEngine/audio3d) | Device-independent spatial processing, surround and binaural sound | Playback and device recovery use the audio backend |
| [editor](https://github.com/TrogonEngine/editor) | Generic authoring, document recovery, inspectors, browser, reusable UI and minimal project | Reference-game level tools live in Waterworks |
| [playtest](https://github.com/TrogonEngine/playtest) | Deterministic reports, sweeps, comparisons and fault checks | Project actions and assertions stay in their adapter |
| [agents](https://github.com/TrogonEngine/agents) | Provider adapters, proposals, optional agent API and MCP bridge | User approval and edit previews live in the host editor |
| [procedural](https://github.com/TrogonEngine/procedural) | Seeded fields, layout graphs, points, instances and incremental evaluation by cell | Terrain rules belong in Worlds |
| [worlds](https://github.com/TrogonEngine/worlds) | Terrain generation and streaming, roads, interiors and the terrain plugin | Shared graph evaluation lives in Procedural |
| [gameui](https://github.com/TrogonEngine/gameui) | Runtime widget trees, layout, clipping, focus, input events and the optional RGBA painter | Studio owns the visual designer. The UI fork owns shared styles |
| [characters](https://github.com/TrogonEngine/characters) | Part compatibility, character presets and facial animation tracks | Mesh import belongs in assets, skeletal playback in animation and shading in render |
| [waterworks](https://github.com/TrogonEngine/waterworks) | Playable example, project editor, sample content, player actions and regression scenarios | General fixes move to the smallest module with a reproducer |
| [docs](https://github.com/TrogonEngine/docs) | The [engine guide](https://trogonengine.github.io/docs/guide/), site generator, navigation and search | Edit module pages in the owning repository and [preview the site](https://github.com/TrogonEngine/docs#build-and-preview) |

### Seven upstream forks

Issues are disabled on these forks. Track the impact in the consuming project. Link a minimal reproducer, upstream thread, carried revision, exit condition and verification after removing the patch. Check the [upstream ledger](upstream/README.md) first.

| Fork | First place to investigate |
| --- | --- |
| [platform](https://github.com/TrogonEngine/platform) | Window input, IME and presentation in render |
| [gpu](https://github.com/TrogonEngine/gpu) | Backend submission, bindings and validation in render. Check the [Metal CI PR](https://github.com/TrogonEngine/gpu/pull/1) |
| [shader](https://github.com/TrogonEngine/shader) | Minimized shader translation failure in render |
| [canvas](https://github.com/TrogonEngine/canvas) | 2D drawing and glyph output reproduced without a window |
| [goffi](https://github.com/TrogonEngine/goffi) | A platform call reproduced independently of the host |
| [ui](https://github.com/TrogonEngine/ui) | Desktop widgets and the separate [style module](https://github.com/TrogonEngine/ui/tree/main/style) for Studio and games |
| [audio](https://github.com/TrogonEngine/audio) | Stream format, backend and device lifecycle in the mixer module |

For moving-source processing, see [Doppler in Audio3D](https://github.com/TrogonEngine/audio3d/blob/main/doppler.md).

## When another repository earns its cost

Start in the owner listed below. Extract when a second consumer can use a small API independently, or when distribution or access needs a separate boundary. Demonstrate a standalone build and a consumer test first. Avoid reverse imports into the SDK or a game. These names are proposals, not reserved repositories.

| Candidate | Start here | Split when |
| --- | --- | --- |
| `examples`, `templates` | editor minimal project and SDK examples | A second playable sample needs separate assets and downloads, or project starters need independent testing against multiple SDK revisions |
| `cli` | [SDK commands and packaging](../packaging/README.md) | Two projects share create, doctor, test, export and rollback commands with the same manifest |
| `scene2d`, `physics2d` | render, editor and physics | A playable tile project proves which sprite, collision and map APIs differ from 3D. Preserve shared input, world, replay and audio |
| `netcode` | [SDK multiplayer packages](multiplayer.md) | Another game needs independent releases of the transport or rollback code |
| `benchmarks` | SDK and game regression tests | Several projects need the same recorded workloads, licensed data and hardware baselines |
| `extensions` | editor and agents | Third-party integrations need a separately tested extension API, permission model and discovery process |
| `.github` | SDK guides and reusable workflow | Shared issue forms require organization-wide maintenance |
| `distribution` | Trogon SDK and editor tooling | Multiple products need shared signing, provenance, channel promotion and rollback. Keep private keys outside source control |

## Release order

1. Test a component independently with `GOWORK=off`. Keep the reusable public CI workflow pinned by commit. Update that pin deliberately after validating changes in a consumer.
2. Validate the affected dependants, then the SDK, then example consumers. The editor depends on assets and rendering. Agents can depend on editor utilities. Check the selected graph with `GOWORK=off go list -m all` in each consumer. Verify [fork paths](modules.md#fork-dependencies) at the application root.
3. Record the SDK revision, module pins and tool digests. Use Waterworks as a source-level integration test. It has no release channel. Applications built with Trogon manage their own deployment.
4. Use [independent plugin versions](versions.md) and keep every SDK release pinned to a tested matrix. Before 1.0 the scene and save formats can still change in place.
