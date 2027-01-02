# Studio settings roadmap

**S01–S04 are implemented on Studio main.** The first [module settings](https://trogonengine.github.io/docs/editor/project-settings/#module-settings) control the game renderer. In Studio, press **Ctrl+.**, open **Modules**, select **GPU resources** and set **Memory ceiling**. Apply the draft, then run a host that reads the project configuration.

This [feature queue](roadmap.md#studio-settings) tracks 44 outcomes. The remaining 40 include partial work. Each row needs a demonstration in a consumer before it can close.

## Starting point

Studio already separates personal preferences from shared project configuration. The [first project panel](https://github.com/TrogonEngine/editor/pull/39) includes startup files, player window and rendering defaults, plus inheritable workspace settings. Player defaults require host integration. The renderer can layer a device profile over a named editing setup when the host supplies device facts.

Epic's [Project Settings overview](https://dev.epicgames.com/documentation/en-us/unreal-engine/project-settings-in-unreal-engine) informed the split between common settings, platform overrides and pages contributed by plugins. [Editor Preferences](https://dev.epicgames.com/documentation/unreal-engine/unreal-editor-preferences?lang=en-US) and [Play In Editor](https://dev.epicgames.com/documentation/unreal-engine/play-in-editor-settings-in-unreal-engine?lang=en-US) provide comparison points for authoring workflows. This queue groups missing workflows by Trogon owner. It does not promise an equivalent for every Unreal feature.

## Where a setting belongs

| Destination | Put it here when | Example |
| --- | --- | --- |
| Studio user preferences | It follows one developer across projects. | Shortcut chords, autosave warnings, desktop notifications |
| Studio project settings | A project needs it even when optional modules are absent. | Default maps, launch roles, packaged locales |
| Module or plugin | A subsystem owns the behavior, defaults, validation or resource cost. | Physics layers, mixer voices, pathfinding budgets |
| SDK and platform tools | The build target or actual hardware decides the effective value. | Device tiers, texture formats, packaging, signing references |
| Game host | The game defines the meaning. Studio can select a registered identifier. | Player class, rules, save slots, spawn policies |

Use the [repository map](../guides/repositories.md) to choose the owner. Start with an adapter in the consuming host. A subsystem that already exists does not need another repository just to expose its settings.

## 1. Common infrastructure

[Studio PR #41](https://github.com/TrogonEngine/editor/pull/41) connects registration, storage and the [renderer adapter](https://github.com/TrogonEngine/trogon/blob/main/authoring/editor/workspace/project/launch/modules.go). The [Studio tests](https://github.com/TrogonEngine/trogon/blob/main/authoring/editor/studio/module_settings_test.go) remove the provider, save an unrelated change and restore the original ceiling. Project values, a named setup, target OS, optional device settings and launch arguments apply in that order after module defaults. Personal settings stay separate.

Run the [headless example](https://github.com/TrogonEngine/trogon/tree/main/authoring/editor/examples/module-settings) from the `editor` folder of a checkout to reproduce S03.

```sh
go run ./examples/module-settings
go run ./examples/module-settings -profile Compact
```

| Setup | Ceiling | Texture bytes allocated | Mip levels dropped |
| --- | --- | --- | --- |
| Project | 128 MiB | 44,739,232 | 0 |
| Compact | 16 MiB | 10,398,368 | 14 |

Both runs upload the same eight textures. These measurements exercise the renderer’s mip selection on the null device. Physical GPU performance and hardware tier selection remain separate work.

For S04, open Project settings, star a field and try **Modified**. [Export one group](https://trogonengine.github.io/docs/editor/project-settings/#transfer-settings-between-projects) and preview it in another project. **Discard** keeps the old draft. **Use in draft** lets you revert individual changes before applying. The [preset tests](https://github.com/TrogonEngine/trogon/blob/main/authoring/editor/studio/presets_test.go) exercise validation, cancellation and reopening.

See [workspace verification](#workspace-verification) for the current S05 and S06 coverage.

| ID | Lead | Work | Acceptance test |
| --- | --- | --- | --- |
| S01 | editor | **Implemented** · Register settings alongside the existing [extension commands](https://github.com/TrogonEngine/trogon/blob/main/authoring/editor/extension/extension.go). Define stable module and field IDs, type, unit, range, labels, scope, default, dependencies and when a change takes effect. | Two independent plugins register pages in either order. Search, reset, keyboard navigation and Review work in both. Duplicate keys fail with the owning module named. |
| S02 | editor | **Implemented** · Store module data under a dedicated namespace. Keep unknown module payloads opaque. Separate personal, shared, platform and transient values. | Open without one plugin, save a different field and restore the plugin. Its data survives. Invalid values and conflicting writes leave the prior state intact. |
| S03 | render | **Implemented** · Build the first adapter around a real renderer option such as the texture budget. Let a host compose it without importing desktop UI into the runtime. | A minimal host receives the saved budget and reports an observable change in texture residency under load. Check headless loading separately. |
| S04 | editor | **Implemented** · Show effective value and source, dependencies, modified-only filter, favorites, per-field reset, scoped import and export. | Preview an import from a second project. Reject incompatible paths, show exactly what changes, cancel without writes, then apply and reopen. |
| S05 | trogon | Resolve target defaults, profile overrides and forced launch options. Add a headless configuration report. | CLI, Studio preview and packaged sample agree on each resolved value, its source and unsupported options. Omit credentials and local paths from reports. |
| S06 | editor | Add plugin inventory, enablement, dependency checks, missing-provider notices and restart requirements. | Disable an optional provider, reopen safely and re-enable it. A required dependency prevents an invalid combination and explains the fix. |

**Proposed application rules.** Validate the full draft before commit. At a safe point, apply live values or label them for the next Play, launch, import or build. If activation fails, retain the previous working setup and explain what failed. A project file can select known providers. It cannot install packages, run arbitrary commands, enable external connections or change personal save and update controls.

For project-owned runtime fields, resolve module defaults, shared project data, the chosen setup, platform, device tier and explicit launch overrides in that order. A later layer wins only for fields that declare it legal. User preferences have their own path. An inheritable editor field can use the user's value when the project leaves it unset. A game can layer its own player preferences over permitted runtime defaults.

## 2. Studio and project workflows

Use Epic's [project section](https://dev.epicgames.com/documentation/unreal-engine/project-section-of-the-unreal-engine-project-settings?lang=en-US) as a comparison point for project identity, startup, asset management and packaging. Keep these workflows usable in a minimal project.

| ID | Lead and scope | Missing controls to add | What proves completion |
| --- | --- | --- | --- |
| S07 | editor · personal | Layout presets, dock visibility, per-monitor scale, toolbar density, tooltips, reduced motion, contrast and focus indicators | Restore a keyboard-accessible layout after disconnecting a monitor. |
| S08 | editor · personal | Full command bindings, modifier chords, alternate keys, context conflicts, keyboard layouts and text composition | Rebind a command, detect conflicts, type accented text and restore defaults. Coordinate with M4-06. |
| S09 | editor · personal | Fly camera, pan inversion, camera acceleration, orbit pivot, orthographic zoom, field-of-view axis and hover highlight | Navigate the same target via mouse and keyboard and verify picking at viewport edges. |
| S10 | editor · project override | Rotation and scale increments, surface and vertex snapping, pivot policy, local and world transform modes, units and precision | Transform a parented object, undo it and confirm that changing display units leaves source coordinates intact. |
| S11 | editor · personal | Autosave countdown, backup count, retention budget, restore browser, undo memory and startup recovery prompts | Recover a multi-document session after interruption and preserve the last usable backup on disk-full errors. Coordinate with M4-02. |
| S12 | editor · personal | Asset browser filters, thumbnail cache, collections, external editor choice, source control provider and checkout prompts | Two checkouts share source assets while local paths and provider credentials remain private. |
| S13 | editor · project | Play from camera or spawn point, dedicated preview window, resolution, pause on focus loss, input capture, audio focus and time scale | Stop and failed launch both restore the scene, selection and input focus. Coordinate with M4-04. |
| S14 | trogon · host | Default game mode, map overrides, startup role, player and controller factories, transition map and split-screen layout | Load two maps with different registered rules. Unavailable IDs fail before creating a partial world. |
| S15 | core · runtime | Fixed tick, catch-up limit, pause rules, background throttling, simulation seed and replay metadata | Replaying a recorded session reproduces each tick. A conflicting clock setting produces a clear mismatch. |
| S16 | core · runtime | Gameplay tag dictionaries, redirects, collision-free identifiers and validation of missing references | Rename a tag with an explicit redirect and find all unresolved uses in a headless check. |

## 3. Module settings

Start with input, physics, rendering, audio and asset imports. Use the S01–S03 registration and host pattern for later providers. The [rendering](https://dev.epicgames.com/documentation/unreal-engine/rendering-settings-in-the-unreal-engine-project-settings), [audio](https://dev.epicgames.com/documentation/en-us/unreal-engine/audio-settings-in-the-unreal-engine-project-settings), [input](https://dev.epicgames.com/documentation/en-us/unreal-engine/input-overview-in-unreal-engine) and [navigation](https://dev.epicgames.com/documentation/unreal-engine/navigation-mesh-settings-in-the-unreal-engine-project-settings) references suggest questions to test. Trogon's runtime determines which controls it can actually honor.

| ID | Lead provider | Planned controls | Demonstration |
| --- | --- | --- | --- |
| S17 | core · input | Action maps, contexts, axis response, dead zones, inversion, repeat, gamepad assignment and remap conflicts | Replay a keyboard and controller action in a game without capturing Studio shortcuts. |
| S18 | physics · simulation | 2D and 3D gravity, solver iterations, substeps, sleep, continuous collision and contact tolerances | Repeat a stack and fast-body fixture at two render rates with matching simulation ticks. |
| S19 | physics · collision | Object and query channels, response matrix, reusable presets, physical materials, friction and restitution | Check block, overlap and ignore against the same pair in preview and a game. |
| S20 | render · scalability | Quality groups, dynamic resolution limits, texture streaming, LOD bias, anisotropy, occlusion and shader warm-up | Compare frame timing, memory and a fixed camera image on two supported device tiers. |
| S21 | render · lighting | Shadow filtering, probe resolution, fog, exposure, tone mapping, bloom, color grading and lens defaults | Show a reference scene before and after, with unsupported passes identified on each backend. |
| S22 | mixer · audio | Bus routing, voice budgets, priority, concurrency, ducking, output layout and streaming buffers | Exceed a voice limit and verify which sound survives. Coordinate output-device changes with audio. |
| S23 | audio3d · sound | Attenuation, listener selection, spatialization, distance units, Doppler and surround fallback | Compare a moving source through headphones and stereo fallback. |
| S24 | assets · imports | Watched roots, ignore patterns, texture color space, mesh units and axes, compression, reimport and cache budgets | Reimport one source, rebuild only dependants and reproduce the pack on a clean checkout. |
| S25 | navigation · agents | Agent classes, clearance, grid resolution, area costs, avoidance, path budgets, dynamic rebuilds and debug layers | Two agents choose different valid routes after a door closes. Use grid controls until a mesh provider exists. |
| S26 | ui · interface | DPI curve, safe zones, focus navigation, cursor policy, accessibility scaling and default screen | Check pointer targets, wrapping, focus and gamepad navigation at three resolutions. |
| S27 | text · language | Supported languages, fallback chain, font coverage, shaping, bidirectional layout and packaged catalogues | Open a right-to-left sample and a missing-glyph fixture in Studio and in a packaged build. |
| S28 | animation · motion | Sampling rates, blending, update budgets, root motion, retarget defaults and compression | Compare poses and root travel at two quality levels and across replay. |
| S29 | characters · assembly | Rig selection, slot compatibility, morph budgets, facial curves and fallback parts | Assemble a preset, reject an incompatible part and keep the previous character usable. |
| S30 | worlds · streaming | Terrain detail, cell size, view and physics radii, streaming limits, origin shifts and debug overlays | Cross a cell boundary without losing collision or creating duplicate instances. |
| S31 | procedural · generation | Seed policy, generation bounds, cache, dependency invalidation and worker budgets | Change a field and regenerate only affected cells with matching output across worker counts. |
| S32 | effects · particles | Spawn caps, simulation space, collision policy, bounds, LOD and per-view quality | Run an overloaded effect and verify predictable culling and repeatable output. |
| S33 | diagnostics · profiling | Log filters, trace channels, frame thresholds, report retention, redaction and consent | Produce a useful local report without uploading it or including credentials. |
| S34 | playtest · automation | Scenario sets, timeouts, fixed seeds, recording limits, mismatch policy and report locations | Replay a failure in a clean checkout with the same first failing tick. |

## 4. Build targets and features that need runtime work

Epic's [device profiles](https://dev.epicgames.com/documentation/unreal-engine/setting-up-device-profiles-in-unreal-engine) distinguish machine capabilities from author choices. S35–S38 depend on a reproducible target configuration report from S05. S39–S44 require a working provider or host first. Keep unavailable capabilities out of editable panels.

| ID | Lead | Planned scope | Evidence needed |
| --- | --- | --- | --- |
| S35 | trogon | Build profiles, supported desktop targets, architecture, debug symbols, app icon and identifiers | Inspect two build manifests and start both supported artifacts. |
| S36 | assets | Cook roots, explicit maps, exclusions, bundles, compression, incremental packaging and patch manifests | A clean build matches the incremental output. Excluded assets stay absent and referenced assets resolve. |
| S37 | trogon | Platform and device matching, inheritance, fallback tiers, per-target rendering, audio and texture choices | Resolve desktop and constrained-device fixtures. Reject cycles and explain unknown-device fallback. |
| S38 | trogon | Distribution metadata, signing identity references, store settings and validation of missing credentials | Produce a dry-run report with no secret material. Perform signing only in an authorized release workflow. |
| S39 | core | Multiplayer roles, replication limits, prediction, reconnect and session timing | Connect two clients with simulated latency, then replay a disconnect and rejoin. Coordinate with M10. |
| S40 | editor | Multiplayer Play, local client count, separate server, packet loss simulation and per-client windows | After S39, stop a test session and verify all clients exit without changing authored data. |
| S41 | trogon | Optional online services, matchmaking, achievements, cloud saves and provider selection | Use an offline test provider, handle cancellation and show a clear fallback when disconnected. |
| S42 | render | Optional advanced lighting, virtual textures, geometry streaming and hardware ray tracing | Expose each field only after its rendering path, capability probe, cost measurement and fallback exist. |
| S43 | trogon | Mobile and XR targets, orientation, touch layouts, permissions, stereo modes and tracking origin | Test on supported hardware with denied permissions and a documented fallback. |
| S44 | editor | Optional team collaboration, workspace locking, conflict presentation and shared review | Two workspaces edit one project without overwriting unrelated changes or leaking personal configuration. |

## How to close an item

1. Link the provider change and the first consuming host. Record units, legal values, defaults, scope, precedence, reset behavior and activation time.
2. Exercise keyboard search, dependency hints, invalid input, cancel, apply, reopen, missing providers and simultaneous edits. Verify that personal updates and autosave stay unchanged.
3. Include a headless fixture and a visible or measurable result from the target. Record hardware evidence separately from simulated and software-rendered results.
4. Update the owning module's guide and version changelog. Mark the row complete only after a compatible consumer uses the change. Follow the [triage guide](../../CONTRIBUTING.md) for issues that span repositories.

## Workspace verification

The editor includes [renderer configuration reports](https://github.com/TrogonEngine/trogon/blob/main/authoring/editor/docs/project-settings.md#inspect-the-effective-renderer-configuration) for S05. The editor and sample accept the same profile, target and transient renderer flags. This covers configured renderer values before runtime device selection. Other providers still need adapters.

S06 now allows embedded hosts to supply optional plugins. Studio checks capabilities before saving, indicates the restart requirement and preserves data when a plugin is disabled. The Distribute example supplies one optional command. A host with no optional providers has no plugin selector.

The [desktop packager](../../packaging/README.md#desktop-game-archives) covers parts of S35, S36 and S38. It builds debug and release profiles for Linux amd64, Windows amd64 and macOS arm64. It verifies target and dependency information in the game binary and file digests in a staged asset tree. The demo builds Debian, Windows and macOS packages with icons and launcher metadata. The release status command checks the checksum list and reports signing readiness. Native platform validation, store submission and macOS notarization remain open.

For S36, [map bundles](../guides/asset-checks.md#build-a-map-bundle) follow references from selected entries. [Content specs](../../packaging/README.md#select-content-for-a-build) support multiple roots, filters and required paths. Asset-only rebuilds retain a verified executable. File patches reconstruct the clean ZIP and account for removals. Games must declare runtime-only dependencies. Studio controls for the packaging workflow remain open.

For S22 and S37, the editor launch adapter accepts simulated facts or probes the host graphics adapter. It matches the target, device class and reported memory budget. The sample exercises texture residency, voice limits, channel layout, sample rate and unknown-device fallback. Studio exposes the mixer controls under **Modules → Audio mixer**. Bus routing, ducking, stream buffers and switching live sound devices remain open.

S41 has cloud saves and achievements in [foundation/core/online](../../foundation/core/online/README.md), with an offline provider for tests. Matchmaking, provider selection in Studio and adapters for real stores are still open.
