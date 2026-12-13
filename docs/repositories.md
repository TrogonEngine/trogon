# Repository ownership and future splits

The [feature queue](roadmap.md) links to the repository that can prove each result. Keep game rules in a game, shared behavior in the relevant module and integration tests at the boundary where a regression is visible. [Build instructions and import paths](modules.md) describe today's code.

## Current ownership

| Repository | Owns | Example of a change to route elsewhere |
| --- | --- | --- |
| [trogon](https://github.com/TrogonEngine/trogon) | SDK composition, tested pins, headless host, diagnostics, particles, audio mixer, text plugins and the [Switchyard graph prototype](../switchyard/graph.go) | A pump puzzle belongs in Waterworks |
| [core](https://github.com/TrogonEngine/core) | Runtime, contracts, world, scheduler, scripts, replay and engine schema | A game-specific component stays in its project |
| [render](https://github.com/TrogonEngine/render) | GoGPU integration, scene extraction, shadows, materials, window surfaces, null and GPU backends | Reproducible device faults go through the fork process below |
| [assets](https://github.com/TrogonEngine/assets) | Source formats, import, baking, dependency tracking and hot reload | The browser and drag interactions live in editor |
| [physics](https://github.com/TrogonEngine/physics) | Collision, character movement, sweeps and support queries | A particular staircase belongs to its game |
| [navigation](https://github.com/TrogonEngine/navigation) | Grid baking, regional connectivity, pathfinding and invalidation | Patrol objectives belong to gameplay |
| [animation](https://github.com/TrogonEngine/animation) | Pose sampling, clips and blending | Import in assets, GPU joint buffers in render |
| [audio3d](https://github.com/TrogonEngine/audio3d) | Device-independent spatial processing, surround and binaural sound | Playback and device recovery use the audio backend |
| [editor](https://github.com/TrogonEngine/editor) | Generic authoring, document recovery, inspectors, browser, reusable UI and minimal project | Reference-game level tools live in Waterworks |
| [playtest](https://github.com/TrogonEngine/playtest) | Deterministic reports, sweeps, comparisons and fault checks | Project actions and assertions stay in their adapter |
| [agents](https://github.com/TrogonEngine/agents) | Provider adapters, proposals, optional agent API and MCP bridge | User approval and edit previews live in the host editor |
| [waterworks](https://github.com/TrogonEngine/waterworks) | Playable example, project editor, sample content, player actions and regression scenarios | General fixes move to the smallest module with a reproducer |

### Six upstream forks

Issues are disabled on these forks. Track the impact in the consuming project. Link a minimal reproducer, upstream thread, carried revision, exit condition and verification after removing the patch. Check the [upstream ledger](upstream/README.md) first.

| Fork | First place to investigate |
| --- | --- |
| [gogpu](https://github.com/TrogonEngine/gogpu) | Window input, IME and presentation in render |
| [wgpu](https://github.com/TrogonEngine/wgpu) | Backend submission, bindings and validation in render. Check the [Metal CI PR](https://github.com/TrogonEngine/wgpu/pull/1) |
| [naga](https://github.com/TrogonEngine/naga) | Minimized shader translation failure in render |
| [goffi](https://github.com/TrogonEngine/goffi) | A platform call reproduced independently of the host |
| [ui](https://github.com/TrogonEngine/ui) | Generic widget behavior isolated from the editor |
| [audio](https://github.com/TrogonEngine/audio) | Stream format, backend and device lifecycle in the SDK audio plugin |

Moving-source processing already has a [Doppler PR](https://github.com/TrogonEngine/audio3d/pull/4). Check it before planning related work.

## When another repository earns its cost

Start in the owner listed below. Extract when a second consumer can use a small API independently, or when distribution or access needs a separate boundary. Demonstrate a standalone build and a consumer test first. Avoid reverse imports into the SDK or a game. These names are proposals, not reserved repositories.

| Candidate | Start here | Split when |
| --- | --- | --- |
| `switchyard` | [SDK scalar graph](../switchyard/graph.go) | A second spatial tool reuses the graph independently of terrain, rendering and the editor |
| `ridgeline` | SDK, render and navigation | Terrain, road and room rules consume a stable Switchyard API and export both tile and prefab layouts |
| `bezel` | Core UI contracts, editor and render | A standalone game loads widget trees and handles input without linking the authoring tools. Keep the existing UI fork for upstream fixes |
| `marrow` | Assets, animation, render and editor | A shared character definition drives independent authoring and runtime consumers. Keep licensed content separately distributable |
| `examples`, `templates` | editor minimal project and SDK examples | A second playable sample needs separate assets and downloads, or project starters need independent testing against multiple SDK revisions |
| `cli` | [SDK commands and packaging](../packaging/README.md) | Two projects share create, doctor, test, export and rollback commands with the same manifest |
| `platform` | render/window | A second surface or headless input client needs windowing without the 3D renderer |
| `text` | SDK text plugin | Bezel and the editor share shaping, font fallback and text measurement independently of their widget systems |
| `mixer` | SDK audio plugin | A second game needs buses, streaming and voice limits independently of the device backend and audio3d |
| `effects` | SDK particles and render | An effect asset, preview and runtime can be tested independently against two render consumers |
| `scene2d`, `physics2d` | render, editor and physics | A playable tile project proves which sprite, collision and map APIs differ from 3D. Preserve shared input, world, replay and audio |
| `netcode` | An experimental co-op sample | Two peers can recover after a delayed command and converge on the same simulation hash |
| `benchmarks` | SDK and game regression tests | Several projects need the same recorded workloads, licensed data and hardware baselines |
| `extensions` | editor and agents | Third-party integrations need a separately tested extension API, permission model and discovery process |
| `docs`, `.github` | SDK guides and reusable workflow | Shared onboarding, issue forms or a documentation site require organization-wide maintenance |
| `distribution` | Trogon SDK and editor tooling | Multiple products need shared signing, provenance, channel promotion and rollback. Keep private keys outside source control |

## Release order

1. Test a component independently with `GOWORK=off`. Keep the reusable public CI workflow pinned by commit. Update that pin deliberately after validating changes in a consumer.
2. Validate the affected dependants, then the SDK, then example consumers. The editor depends on assets and rendering. Agents can depend on editor utilities. Check the actual selected graph with `go list -m all` in each standalone consumer. Verify fork replacements at the application root.
3. Record the SDK revision, module pins and tool digests. Use Waterworks as a source-level integration test. It has no release channel. Applications built with Trogon manage their own deployment.
4. Until the first stable release, retain exact revision pins without promising format compatibility. At release time, version independently distributed modules and editor tools separately. Publish a tested component matrix alongside each SDK release. Keep release approval and physical platform checks explicit.
