# Who owns what

The engine is one repository and one Go module. Games, the documentation site and seven forks have their own. Keep game rules in a game, shared behavior in the engine folder that owns it and integration tests where a regression is visible. [Working with the engine folders](modules.md) has the build instructions and import paths.

## Product names and code locations

The product name identifies what developers use. The code location identifies where to contribute today.

| Product | Purpose | Code today |
| --- | --- | --- |
| Trogon Procedural | Execute reusable generation graphs | [procedural](https://github.com/TrogonEngine/trogon/tree/main/procedural) |
| Trogon Worlds | Generate terrain and placement data | [worlds](https://github.com/TrogonEngine/trogon/tree/main/worlds) |
| Trogon Game UI | Lay out screens and route player input | [gameui](https://github.com/TrogonEngine/trogon/tree/main/gameui) |
| Trogon Characters | Assemble characters and play facial tracks | [characters](https://github.com/TrogonEngine/trogon/tree/main/characters) |
| Trogon Studio | Edit scenes and projects | [editor](https://github.com/TrogonEngine/trogon/tree/main/editor) |
| Trogon Mods | Manage game extensions and run bounded gameplay scripts | [mods](https://github.com/TrogonEngine/trogon/tree/main/mods) |
| Trogon Physics | Simulate movement and collisions | [physics](https://github.com/TrogonEngine/trogon/tree/main/physics) |
| Trogon Render | Render scenes | [render](https://github.com/TrogonEngine/trogon/tree/main/render) |
| Trogon Agents | Connect assistants to projects | [agents](https://github.com/TrogonEngine/trogon/tree/main/agents) |

Waterworks remains a playable example. Its scenarios exercise the engine from a consumer project.

## Current ownership

| Folder or repository | Owns | Example of a change to route elsewhere |
| --- | --- | --- |
| [trogon](https://github.com/TrogonEngine/trogon) | The engine folders below, their composition in the root packages, multiplayer in `netcode`, the optional Steam connection in `steam`, packaging and the headless host | A pump puzzle belongs in Waterworks |
| [core](https://github.com/TrogonEngine/trogon/tree/main/core) | Runtime, contracts, world, scheduler, scripts, replay and engine schema | A game-specific component stays in its project |
| [render](https://github.com/TrogonEngine/trogon/tree/main/render) | Platform integration, scene extraction, shadows, materials, window surfaces, null and GPU backends | Reproducible device faults go through the fork process below |
| [assets](https://github.com/TrogonEngine/trogon/tree/main/assets) | Source formats, import, baking, dependency tracking and hot reload | The browser and drag interactions live in editor |
| [mods](https://github.com/TrogonEngine/trogon/tree/main/mods) | Mod discovery, load order, scripting, runtime and F1 menu | Pack decoding belongs in Assets. Games define their own events and fields. |
| [physics](https://github.com/TrogonEngine/trogon/tree/main/physics) | Collision, character movement, sweeps and support queries | A particular staircase belongs to its game |
| [navigation](https://github.com/TrogonEngine/trogon/tree/main/navigation) | Grid baking, regional connectivity, pathfinding and invalidation | Patrol objectives belong to gameplay |
| [ai](https://github.com/TrogonEngine/trogon/tree/main/ai) | Behaviour trees, sight, hearing and the walking actions of agents | Routes and crowds live in navigation. What an enemy does belongs to its game |
| [animation](https://github.com/TrogonEngine/trogon/tree/main/animation) | Pose sampling, clips and blending | Import in assets, GPU joint buffers in render |
| [mixer](https://github.com/TrogonEngine/trogon/tree/main/mixer) | Voices, buses, streaming and playback adapters | Device drivers live in audio |
| [diagnostics](https://github.com/TrogonEngine/trogon/tree/main/diagnostics) | Frame metrics, watchdogs and crash reports | Metric contracts live in core |
| [effects](https://github.com/TrogonEngine/trogon/tree/main/effects) | Deterministic particle emitters | Billboard rendering lives in render |
| [text](https://github.com/TrogonEngine/trogon/tree/main/text) | Localization, shaping and bundled fonts | Widgets belong in Game UI or Studio |
| [audio3d](https://github.com/TrogonEngine/trogon/tree/main/mixer/audio3d) | Device-independent spatial processing, surround and binaural sound | Playback and device recovery use the audio backend |
| [editor](https://github.com/TrogonEngine/trogon/tree/main/editor) | Generic authoring, document recovery, inspectors, browser, reusable UI and minimal project | Reference-game level tools live in Waterworks |
| [playtest](https://github.com/TrogonEngine/trogon/tree/main/playtest) | Deterministic reports, sweeps, comparisons and fault checks | Project actions and assertions stay in their adapter |
| [agents](https://github.com/TrogonEngine/trogon/tree/main/agents) | Provider adapters, proposals, optional agent API and MCP bridge | User approval and edit previews live in the host editor |
| [procedural](https://github.com/TrogonEngine/trogon/tree/main/procedural) | Seeded fields, layout graphs, points, instances and incremental evaluation by cell | Terrain rules belong in Worlds |
| [worlds](https://github.com/TrogonEngine/trogon/tree/main/worlds) | Terrain generation and streaming, roads, interiors and the terrain plugin | Shared graph evaluation lives in Procedural |
| [gameui](https://github.com/TrogonEngine/trogon/tree/main/gameui) | Runtime widget trees, layout, clipping, focus, input events and the optional RGBA painter | Studio owns the visual designer. The UI fork owns shared styles |
| [characters](https://github.com/TrogonEngine/trogon/tree/main/characters) | Part compatibility, character presets and facial animation tracks | Mesh import belongs in assets, skeletal playback in animation and shading in render |
| [waterworks](https://github.com/TrogonEngine/waterworks) | Playable example, project editor, sample content, player actions and regression scenarios | General fixes move to the engine folder that owns the code, with a reproducer |
| [docs](https://github.com/TrogonEngine/docs) | The [engine guide](https://trogonengine.github.io/docs/guide/), site generator, navigation and search | Edit a page next to the code it describes and [preview the site](https://github.com/TrogonEngine/docs#build-and-preview) |

### Seven upstream forks

Issues are disabled on these forks. Track the impact here or in the game. Link a minimal reproducer, upstream thread, carried revision, exit condition and verification after removing the patch. Check the [upstream ledger](../upstream/README.md) first.

| Fork | First place to investigate |
| --- | --- |
| [platform](https://github.com/TrogonEngine/platform) | Window input, IME and presentation in render |
| [gpu](https://github.com/TrogonEngine/gpu) | Backend submission, bindings and validation in render. Check the [Metal CI PR](https://github.com/TrogonEngine/gpu/pull/1) |
| [shader](https://github.com/TrogonEngine/shader) | Minimized shader translation failure in render |
| [canvas](https://github.com/TrogonEngine/canvas) | 2D drawing and glyph output reproduced without a window |
| [goffi](https://github.com/TrogonEngine/goffi) | A platform call reproduced independently of the host |
| [ui](https://github.com/TrogonEngine/ui) | Desktop widgets and the separate [style module](https://github.com/TrogonEngine/ui/tree/main/style) for Studio and games |
| [audio](https://github.com/TrogonEngine/audio) | Stream format, backend and device lifecycle in mixer |

For moving-source processing, see [Doppler in Audio3D](https://github.com/TrogonEngine/trogon/blob/main/mixer/audio3d/doppler.md).

## When a repository of its own earns its cost

Start in this repository. Separate repositories need a pin, a release and a pull request each for one change, so split only when distribution or access requires it, or when something has a life outside Trogon, as the forks have. A folder already has a [boundary that a test enforces](modules.md#folder-boundaries).

## Release order

1. Merge changes to a fork first, then [update its version here](versions.md#update-a-fork).
2. Merge to `main` and let CI [open the release](versions.md#automatic-releases).
3. Update the games. Waterworks is the source-level integration test and has no release channel. Games built with Trogon manage their own deployment.
