# Trogon Engine · Engineering and validation plan

**17 December 2026 · Revision 3 · Proposal for technical decision**

[Interactive dashboard](index.html) · [Catalogue with all 244 tasks](CATALOGO.md) · [Source matrix](RASTREABILIDADE.md) · [CSV for planning](backlog.csv)

## 1. Recommended decision

**Start with [E01](CATALOGO.md#e01).** There are three workspaces that resolve different combinations of modules. A test that succeeds in the experimental environment can disappear when the SDK is installed. The first useful result is being able to rebuild the same version outside the development machine. In parallel, prepare the Waterworks route, the editing cases and the test machines.

**Proposed first playable delivery** — on Linux amd64, a person opens the Studio, changes the visual environment of a room, records a route, tests the game, undoes the edit and generates a package that someone else can run. The second project is a 2D map that makes it possible to repeat a failure without depending on Waterworks. For each example, preserve the saved state, reproduce the result and explain divergences. Assess Windows, macOS, ARM64 and browser in separate rows.

**What complete coverage means here.** The [SDK queue](../m13-m16/trogon/docs/roadmap.md) has **58 results and all 58 are mapped**. The matrix also covers **82 historical packages** from M3 to M7 and **38 schedule rows** associated with 30 external dependency identifiers. These sources overlap. Coverage says which questions have a verification plan. It does not measure the percentage of the engine that is ready, the state of all the remote repositories or full parity with another engine.

The name M11 follows the [local rendering documentation](../m11-m12/README.md). The term “Electro” does not identify a distinct milestone in the sources used. The comparison with Unreal guides product proposals. Delivery dates, team, budget and available hardware have not been confirmed yet. The historical milestones M1 and M2 come in through the pending items transferred to later stages.

| Starting status | Total | In M11 | Next decision |
|---|---:|---:|---|
| Validate | 73 | 13 | Reproduce on the candidate version. Accept if it passes or open the specific defect. |
| Integrate | 38 | 4 | Connect what already exists and show it working in the final consumer. |
| Partial | 57 | 21 | Complete the described behaviour and protect the path already supported. |
| Proposal | 62 | 25 | Confirm the use case and select a useful first version. |
| Investigate | 14 | 6 | Run an experiment with a cost limit and decide whether it is worth continuing. |
| **Total** | **244** | **69** | **30 areas. The 76 proposal or research items can be declined or postponed.** |

Each record contains suggested team, priority, size, initial file or directory, available evidence, work, acceptance criterion, dependencies and unblocked tasks. The prefixes R, A, W, E and B organise the data by source. Use **Area** to find everything that belongs to a milestone. M11 includes R01–R66 and B25, B26 and B45.

## 2. What already exists and what still needs to be proven

| Front | Local evidence available | What prevents closure |
|---|---|---|
| Integration | The [root workspace](../go.work) uses its own copies. [M11–M12](../m11-m12/go.work) starts from editor ee48d05 and render 139ff36. [M13–M16](../m13-m16/go.work) reuses those copies and includes SDK b263ee3 with local changes. | Keep revisions, new files, differences and the module graph. Check the version that reaches the consumer with the workspace turned off. E01–E06. |
| Validation | The [existing report](../m13-m16/validation.json) records 41 groups with 134 occurrences of required tests on Linux amd64. Names repeat in different contexts. The [build report](../m13-m16/builds.json) lists seven targets. | Rerun on the same candidate that will be distributed. A compiled binary can fail when opening a window, playing audio or creating a device. |
| M11 | There are [volumes](../m11-m12/render/docs/post-processing.md), [dynamic scaling](../m11-m12/render/docs/dynamic-resolution.md), [adapter limits](../m11-m12/render/docs/limits.md) and [native Vulkan shaders](../m11-m12/render/docs/native-shaders.md). There are images on lavapipe and RTX 3070 Ti. | Integrate scene, Studio and application, measure on a physical display and repeat historical comparisons. DX12 and Metal require their own tests. |
| M12 | The [2D map](../m11-m12/editor/docs/2d.md) allows inputs to be recorded and edited. The report includes one-way platforms, convex polygons, rigid bodies and replay. | Isolate 2D colliders from 3D, edit outlines and layers, adjust movement per character and locate the first divergence. A06–A12. |
| M13 | The [experimental Studio](../m13-m16/README.md) includes rig, offsets, motion import, keys, light preview and speech. | Edit the hierarchy and the weights, reimport without losing identity, check the GPU and measure dialogue at the physical output. A13–A21 and B21. |
| M14 | The [multiplayer trial](../m13-m16/trogon/docs/multiplayer.md) used two local processes and an emulated ARM64 guest. There are 120 confirmed equal hashes up to tick 480. | Repeat on two computers, limit the host's history, prove reconnection and avoid duplicate events during correction. E14–E22 and B22–B24. |
| M15 | The [AT-SPI integration](../m11-m12/editor/docs/accessibility.md) has a trial on a private bus. Actions are enabled separately. | Test with Orca in a real session, open a modal, edit and cancel from the keyboard and check the reading of the canvas. Handle Windows and macOS separately. A38–A42. |
| M16 | The [checker](../m13-m16/check/main.go) requires an explicit pass from the selected tests. | Keep output, version and environment for each target. Distinguish failure, missing test and unavailable environment. Close per platform with E35. |

The numbers above came from the existing files. Pineford and worlds/life have additional local tests described in section 3. Full qualification of the engine remains pending.

## 3. How to carry it out in order

### Priority criterion and estimation

- **P0 · 7 tasks.** E01, E02, E03, R01 and R02 are the basis of the recommendation. R08 blocks certifying physical DX12 and R09 blocks certifying physical Metal. Both can proceed in parallel with Linux. Neither of the two replaces the tests of the complete application.
- **P1 · 151 tasks.** Reliability and priority improvements to the chosen workflows. The P1 set includes work for several deliveries. Define the selection for the next version before estimating a deadline.
- **P2 · 74 tasks.** Production extensions or additional targets. To promise one of these features, promote the corresponding tests to mandatory in that version.
- **P3 · 12 tasks.** Research and longer-term investment. Stop when the existing alternative meets the case or the cost exceeds the defined limit.

Sizes are relative. **M** indicates a bounded change or reproducible trial. **L** calls for systems integration or an execution matrix. **XL** calls for decomposition and technical proof before accepting production cost. There are 104 M, 120 L and 20 XL. For an L, separate contract, first run, failure handling and integration evidence. For an XL, first define a scene, a simple alternative and an abandonment criterion. Measure capacity after two cycles by size and by team. Divide the selected volume by the observed throughput and add the hardware waits in the dependent chain. Publish a forecast range, with a review date, when this data exists.

### First two proposed cycles

| Front | Initial cycle | Next cycle | Artefact that unblocks the next stage |
|---|---|---|---|
| Integration | E01, then E02 in clean copies. Survey fork differences in B33. | E03, E04, E06 and E05 after W05. | Two consumers resolve the intended versions and can roll back. |
| Render | R01 after E01. Prepare R02, B25 and B26. Reserve the machines for R08 and R09. | Run the performance pairs, R03 and R04. Fix the first confirmed deviation. | Reproducible reference, cost per room and record of the image cases. |
| Studio | B01, B03, A01 and A06. Prepare a minimal 2D project. | B02, B04, A12 and W04 according to the dependencies. | Saved scene intact after interruption, conflict and leaving the game. Route identifies the error. |
| Game and lab | W01, W02, W05 and W34. Prepare the M8 and M9 cases. | W06 and W08 after W03. B07 and W40 after R01. | Another person reproduces the failure through the CLI and through the editor. The tour preserves the hashes. |
| Platform and QA | Check availability of physical Linux, ARM64, Windows, Mac, audio and screen reader. | E23, A38 and the native evidence unblocked by the candidate. | One row per combination of version, system, device, input and output. |

The cycles represent the order in which work is pulled. There is no promise to finish every column in two weeks. For one person, follow E01 → R01 → E02 → E03, interleaving R02 as soon as a monitor and a controlled environment are available. For several people, separate changes to shared contracts from implementation changes. Each revision needs someone responsible for integration.

### Waves and passing criteria

| Wave | Demonstrable result | Entry and work path | Exit condition |
|---|---|---|---|
| 0 · Base | A version can be rebuilt. | E01–E06, B33 and R01. | Module graph and commands reproduced in a clean copy. Divergences classified. |
| 1 · Confidence | A game failure is located, fixed and undone. | M3, M4 and M5. W01–W08, B01–B06, B38 and B40–B44. | A second operator repeats the first error. The scene loses no edits. Cancelling does not publish results. |
| 2 · Focused beta | Studio and Linux package run the 3D and 2D examples. | Base M11, selected A06–A12, E07–E12, E23 and M15 Linux. | Pass the release checklist in section 8 for the promised configuration. Demonstrate the 2D route and the editable volumes. |
| 3 · Inhabited world | The same world supports a tour, a crowd and a shared match. | B07–B24, W15–W29, W38, W40, R66 and E14–E20. | M8 preserves hashes, M9 has visual and speech review, M10 and M14 converge between machines. |
| 4 · Content production | An artist creates a character, material, screen, movement and sequence without editing the file by hand. | A01–A05, A13–A37, W09–W14, B27–B36. Develop by end-to-end example. | A second project imports the assets, edits, plays, packages and reverts a change. |
| 5 · Scale and quality | Graphics profiles and simulation adapt cost to the scene. | Selected R25–R65, W18–W37, B37 and B49. | Image and cost comparison accepted per profile. Each optional extension has an alternative and a memory limit. |
| 6 · Expanded distribution | Each target has an installable version and a recovery procedure. | E13, E21–E35, A40–A42, B39, B47 and B48 depending on the product. | E35 decision per platform. Repeat for each candidate, including in wave 2. |

The ranges indicate task families and can overlap. The detailed technical order is in the **Depends on** and **Directly unblocks** fields. The dashboard level is the greatest distance to a task with no recorded prerequisite. Level zero does not guarantee that a device, budget or responsible person is available.

### Life in the world as a project option

The [Pineford 3D example](../village/README.md) uses the worlds/life simulation. Run `go run . -all` inside village to try the four features. All of them start turned off. The project can ignore the entire package. Do not enable these options just because the game uses terrain, characters, M11 rendering or a high quality level.

| Choice | Behaviour available in the module | Pending integration |
|---|---|---|
| Routines | Daily shifts, work destination and rest. Events can interrupt the routine for a defined period. | [L02](CATALOGO.md#l02), L04 and L05. Connect perception, animation and contested resources. |
| Strolls | Trips along roads between reachable points, with a 15-second pause. They work even without schedules. | [L03](CATALOGO.md#l03) and L07. Handle blockages, local avoidance and loading of distant regions. |
| Dynamic requests | An errand uses two people present in the world. The recipient can move elsewhere. Delivery and waiting are recorded. | [L06](CATALOGO.md#l06). Add a journal, refusal and other types of objective. |
| Persistent objects | The position and rotation of each stack outdoors survive a reload. The object can be collected only once. | [L08](CATALOGO.md#l08) to L11. Add collision between items, interiors and permissions. |

The [L12](CATALOGO.md#l12) test in two processes recovered the delivery and two objects. Only one object remained on the ground after collection. The window opened in Xvfb with software Vulkan. The Studio and running on a physical machine still need validation. This line of work is independent of M11 acceptance. A campaign created with other options must remain available without having its data overwritten. Changing options during an existing playthrough is not supported yet.

## 4. M11 in depth

**Optional graphics features.** The proposal keeps virtualized geometry and dynamic global illumination independent and turned off by default. Test all four combinations. The basic profile must keep using the existing levels of detail and probes, without reserving memory for the alternatives that are turned off. Both techniques are still future work.

**First product goal** — a room with two editable colour volumes, a game camera and a preview camera, text at native resolution and measurement that explains why the frame became slow. The artist must be able to change the environment and recover the previous scene. The player needs to be able to reduce the cost without losing interface legibility.

| Technical sequence | Implementation and trial | Decision to move forward |
|---|---|---|
| [R01](CATALOGO.md#r01) → [R02](CATALOGO.md#r02) and R03–R05 | Freeze revision, route, resolution, monitor, driver version and preset. Relate input, tick, preparation, submission, GPU and presentation by frame identifier. | Where actual presentation cannot be observed, declare the last stage measured. Never estimate physical latency from CPU time alone. |
| B25, B26 and R06–R15 | Isolate image and lifecycle differences. Check device ownership, queues, limits and surface loss. Run the two shader variants separately. | Keep the portable path on DX12 and Metal until there is an equivalent image, native execution and leak-free recovery. |
| R16–R20 and R64 | Measure cold compilation, prepare variants ahead of time, control eviction, mips and temporary targets. Connect the measured time to the per-renderer controller. | Switch between 100%, 75% and 50% of each dimension. UI and pointer coordinates stay at output resolution. An invalid sample must not induce scale oscillation. |
| R21 → R22 → [R23](CATALOGO.md#r23) → R24 | Serialize the volume's shape, extent, priority, transition and parameters. Extract per world and camera. Edit handles, duplicate, cancel, undo and reopen. | Compare [cool](../m11-m12/looks/cool.png), [neutral](../m11-m12/looks/neutral.png) and [warm](../m11-m12/looks/warm.png). Test overlap, ties and a camera outside the region. |
| R25–R28, R62 and R65 | Add reusable profiles, colour table, exposure metering, lens-aware capture and optional HDR output. | Select the colour space of each stage. Measure on a compatible monitor and exercise an SDR monitor, display switching and comfort preferences. |
| R29 → R30 → R31/R32 → R33 → [R34](CATALOGO.md#r34) | Reserve history per view and generate velocities. Start with rigid geometry, add skinning and vegetation, resolve disocclusions and transparency and only then upscale the resolution. R35 uses the same motion. | Show a fence cutout, hair, particles and text in motion. Cuts, teleports and scale changes do not reuse invalid pixels. Compare sharpness, ghosting and cost with the simple option. |
| R36–R42 | Validate current culling before creating hierarchies, pages and a distant representation. Check deformation limits with extreme animations and test a fast camera. | Do not accept holes in the geometry. Memory budget and read queue must remain bounded when the camera crosses cells in sequence. |
| R43–R51, B45 | Material reference, dynamic irradiance, reflections, characters in rays, stable shadows and research into pages. | Measure with a still scene, a door opening and a moving light. Show leaking, update cost and the effect of the optional capabilities. |
| R52–R61, R63 and R66 | Fog, solar cycle, weather, water, hair, skin, decals and particles. Prioritise R55 and R59, which address limitations documented today. | Keep one control scene per effect. Approve the details in motion and check a crowd on the economy profile. |

### Performance and image protocol

1. **Fix the experiment.** Build both versions beforehand. Record processor, graphics card, memory, driver, power mode, monitor, refresh rate, synchronisation, window size, preset, scene, seed and commands. Separate cold start, warm run and resource shortage.
2. **Run comparable pairs.** Initially adopt the [historical method](../migration/god3-final/docs/blueprint/13-roadmap.md) of 10 seconds of warm-up and 30 seconds of route for the interval test. I propose six pairs alternating A/B and B/A order per configuration. Report the maximum delays even when other activity invalidates a session. Repeat the affected pair.
3. **Distinguish the metrics.** Report p50, p95, p99, p99.9 and maximum of the displayed interval, as well as CPU cost, GPU per pass, waiting, ticks per frame, bytes allocated, graphics memory and call count. The p99 marks the point below which about 99% of the samples lie. 16.67 ms at 60 Hz and 33.33 ms at 30 Hz are illustrative budgets. Define the target per profile before measuring.
4. **Compare with the correct reference.** For simulation, match ticks and commands. For images, match camera, instant, exposure and resolution. Differentiate exact pixel comparisons, declared tolerance and human assessment. Record old and new hashes, justification and reviewer before replacing a reference.
5. **Decide.** Functional failure, corruption or unbounded memory blocks the configuration. If noise prevents a conclusion about speed, keep the result as inconclusive. For an optional change, keep the previous version until benefit and cost have been measured with the same content.

| Existing measurement | How to interpret and repeat it |
|---|---|
| [Waterworks in Xvfb](../m11-m12/render/docs/native-shaders.md) · median p99 of 57.906 ms on the base and 59.275 ms on M11, with one run at 239.838 ms | The series have different load conditions and tick counts. Do not attribute the difference to the new renderer without R02. Compare the state at the same tick. |
| [Corridor 6](../m11-m12/README.md) · 1,977 of 42,074 triangle clusters visible, 95.3% culled | Repeat R36 with culling turned off as the reference. The 70% minimum belongs to this specific case and requires visual equivalence. |
| [Four references and Vulkan cycle](../m13-m16/trogon/docs/upstream/README.md) | B25 compares 72, 79, 137 and 62 historical pixels above error 8 with the limit of 36. The last reference had an SSIM of 0.98352, below 0.990. B26 repeats 32 creations to investigate the historical failure on the 19th request. |
| [M9 crowd](../m13-m16/trogon/docs/roadmap.md) · RTX 3070 Ti at 1080p, windowless | Three series of 250 frames, median p99 of 7.12 ms in the crowd and 6.55 ms on the face. The reported GPU heap was 380 MiB. Identify what the counter includes before comparing it with total VRAM or the process heap. |

## 5. Unreal references and decisions for Trogon

The links in the first column point to Epic's functional references. Virtualized geometry and dynamic global illumination have descriptive names and are optional proposals, disabled by default and independent of each other. The proposed deliveries have their own architecture and tests. The plan does not assume compatibility of projects, files, interfaces or internal implementation.

| Functional reference | First useful delivery in Trogon | Later work and limit |
|---|---|---|
| [Post-processing effects](https://dev.epicgames.com/documentation/en-us/unreal-engine/post-process-effects-in-unreal-engine) | R21–R24, edit in the level and check the result in the game. | R25–R28, share profiles and calibrate colour and camera. |
| [Dynamic resolution](https://dev.epicgames.com/documentation/en-us/unreal-engine/dynamic-resolution-in-unreal-engine) and [temporal reconstruction](https://dev.epicgames.com/documentation/en-us/unreal-engine/temporal-super-resolution-in-unreal-engine) | R04 and R20, control scale with observed cost. | R29–R34, handle motion, transparency and history changes. Disable if it causes ghosting that harms the game. |
| Virtualized geometry | R36–R38, test deformed clusters and prepare hierarchical levels. | R39–R42, compare on-demand pages with conventional LOD on a slow disk and limited memory. |
| Dynamic global illumination | R43–R46, update a room's indirect light and resolve reflection failures. | R47–R48, compare proxies and accelerated rays. Keep offering probes and portable mode. |
| [Virtual shadow maps](https://dev.epicgames.com/documentation/en-us/unreal-engine/virtual-shadow-maps-in-unreal-engine) | R49–R50, explain selection and stabilise cascades. | R51, measure pages in a dense district before replacing the simple approach. |
| [World Partition](https://dev.epicgames.com/documentation/en-us/unreal-engine/world-partition-in-unreal-engine) | W16–W19, B07 and B08, control loading sources and preserve changes per region. | W20, B34, B36 and R41, distant coordinates, collaboration, brushes and distant detail. |
| [Blueprints](https://dev.epicgames.com/documentation/en-us/unreal-engine/blueprints-visual-scripting-in-unreal-engine) | W11 and A04, draw a door's rule and debug its execution tick by tick. | W10 and W14, hot reload and abilities. Guarantee the same events in the game and in the replay. |
| [Control Rig](https://dev.epicgames.com/documentation/en-us/unreal-engine/control-rig-in-unreal-engine) | A13–A16, edit the hierarchy and check the actual deformation. | A22–A26, states, inverse kinematics and motion transfer. Do not change the physics result just to correct the pose. |
| [Sequencer and cinematic production](https://dev.epicgames.com/documentation/en-us/unreal-engine/cinematics-and-movie-making-in-unreal-engine) | A27–A29, assemble dialogue with cuts, subtitles and a return to the game. | A30 and R62, render frames and audio with a controlled clock. |
| [Niagara](https://dev.epicgames.com/documentation/en-us/unreal-engine/creating-visual-effects-in-niagara-for-unreal-engine) | A31–A33, compose emitters and soften contact. | A34 and R61, complex trails, GPU cost and interaction with the lens. |
| [Unreal Insights](https://dev.epicgames.com/documentation/en-us/unreal-engine/unreal-insights-in-unreal-engine) | R03–R05 and E30, locate a hitch in a frame. | R64 and E29, cross-reference memory cycles, GPU, garbage collection and asynchronous work. |

Other investments were separated in the catalogue. They include vehicle physics and destruction, AI memory, spatial queries, adaptive music, layered maps, translation, extensions, differential updates and a dedicated server. To assess a new request, record the creator's or player's problem, a minimal example, the alternative that already works and the expected measurable change. Mobile platforms, consoles, XR, virtual production and commercial services have no delivery commitment in this revision. They would need their own target, use case and test matrix.

## 6. Demonstrations that close each workflow

| Workflow | Acceptance sequence | Failure that needs to be detected |
|---|---|---|
| Waterworks and lab | Run the recorded session, locate the first deviation and export a case to another copy. In the fuse example, show the change at tick 529 before the objective failure at 729. | Missing capture, different seed or output with private data. W01–W08 and W39. |
| Studio and agents | Interrupt an edit in two rooms, recover the history, compare two proposals and undo by author. Go through 4–6 and check 7–8 with local proposals. | Silent conflict, duplicate command or simulated state written to the document. B01–B05, B40–B42 and W04. |
| Terrain and interiors | With the same seed, leave the centre, reach each landmark and restore halfway through the tour. Compare windowed, windowless and restored runs. Run one hundred seeds for the roads. | Gap, impossible step, key behind its own door or terrain rebuilt without the change. B07–B15 and W40. |
| Character and crowd | Reimport a preset, drive body, gaze and mouth, walk over a ramp, start speech at ten seconds and resume movement. Repeat for one hundred agents. | Improper identity swap, legs passing through the floor, out-of-sync speech or sudden visual drop in detail. B18–B21, R66 and W38. |
| Network | Put physical amd64 and ARM64 machines on a network. Fix the definition of delay in the report, distinguishing round trip from one-way delay. Test 100 ms and 5% loss, disconnection, rejoining and delay beyond the history window. | First divergent tick, repeated effect, unbounded history growth or client with no way back. B22–B24 and E14–E20. |
| M12 | Play the side-view and top-down maps, insert an obstacle only in 3D and repeat 15 seeds. Compare integer and fractional scale, overlap and click. Record, cancel, save, reopen and change an input. | Ghost collider, different position after reloading or error shown only at the end of the route. A06–A12 and B15. |
| UI and audio | Draw health and inventory, navigate with controller and keyboard, test long text at 16:9, 21:9 and 4:3. Listen to a line of speech, disconnect the physical output and record ten minutes of continuity. | Lost focus, duplicate action, clipped text, failure to resume or audio loss without a diagnostic. B16, B17, B29–B31 and W34–W38. |
| Accessibility | Use Orca to open a scene, select, edit a field, cancel a modal window and return to the scene. Repeat on the corresponding adapter of the promised systems. | Unnamed control, exposed private value, action without consent or trapped focus. A38–A42. |
| Distribution | Create a project in a clean folder, convert assets, package, install, play, save and roll back an update with the profile preserved. | Hidden workspace dependency, stale asset in the cache, inconsistent package or inaccessible save. E05, E07–E13, B39 and B48. |

## 7. Machine matrix and commands

Consult the [SDK platform matrix](../m13-m16/trogon/docs/platforms.md) as an initial reference. In each cell indicate **compiled**, **run in a virtual environment**, **measured on target**, **failed** or **no trial**, with a link to the report for the same revision. Library results and application tests must remain separate.

| Target | Conditions needed to declare support in the plan |
|---|---|
| Linux amd64 · software and lavapipe | Windowless tests, allocation and control images. Record the selected adapter. Xvfb serves for the functional window test. |
| Linux amd64 · physical Vulkan | RTX as the reference, extend to AMD and Intel with R10. X11, Wayland and XWayland in separate sessions. Check startup on GNOME, pointer at 150%, focus, presentation, audio and screen reader. |
| Physical Linux ARM64 | Run without the emulation variable, compare hashes with amd64 and test a network connection. Declare graphics and input support separately. |
| Windows amd64 and ARM64 | One report per architecture. Physical DX12, clean startup, DPI, keyboard, audio, installation, window recovery and assistive control when offered. Identify WARP separately. |
| macOS Apple Silicon and Intel | Physical Metal for the advertised chip, sizing, queues, resource release, audio and distribution. A virtual run does not certify both chips. |
| Web js/wasm | Open in an identified browser, observe first gesture and audio, persistence, loss of focus, restoration and loading cost. Keep the backend limitations explicit. |

### Recipes to run during implementation

From the root, in a prepared working copy, use the commands below as entry points for the trials. They were not run to generate this plan. Consult the instructions for [M11–M12](../m11-m12/README.md) and for [M13–M16](../m13-m16/README.md) for graphical session, Go and device requirements.

```sh
# Module selection with and without the workspace
(cd m13-m16/trogon && go env GOWORK && go list -m all)
(cd m13-m16/trogon && GOWORK=off go list -m all)

# Integrated checker and cross-compilation, in separate runs
(cd m13-m16 && go test ./check)
(cd m13-m16 && go run ./check)
(cd m13-m16 && go run ./check -builds-only)

# Vulkan, camera sample and 2D overlay
(cd m13-m16 && go run ./check -vulkan -matrix)
(cd m11-m12/render && CGO_ENABLED=0 go run ./cmd/looks)
(cd m11-m12/render && CGO_ENABLED=0 go test -count=1 -v ./scene2d)
(cd m11-m12/render && CGO_ENABLED=0 go run ./cmd/scene2d -integer -3d)

# Studio and public network example
(cd m11-m12/editor && CGO_ENABLED=0 go run ./cmd/editor -scene scenes/platform.scene)
(cd m13-m16 && CGO_ENABLED=0 go run ./trogon/examples/multiplayer)
```

In **m13-m16**, run `go run ./check -dx12` on Windows, `go run ./check -metal` on macOS and `go run ./check -arm64 -udp` on native ARM64 with `TROGON_QEMU_AARCH64` absent. The `-udp` parameter starts local processes. E15 also requires a real connection between machines. The `-atspi` parameter requires the private bus and the [accessibility dependencies](../m11-m12/editor/docs/accessibility.md). Keep standard output, errors, version and exit code separately. A skipped mandatory check remains pending.

## 8. Rules for closing work and releasing

### Minimum record of a run

| Field | Content to attach to the task |
|---|---|
| Identity | ID, source result, revision per module, relevant local changes, person responsible and reviewer. |
| Environment | System, architecture, Go, graphics card, driver, display, actual backend, resolution, preset and physical or emulated condition. |
| Preparation | Project, asset and its hash, seed, route, command, configuration and success rule defined before the test. |
| Result | Expected and observed value, unit, raw series, image or capture, first differing frame or tick, log without private data. |
| Control | Negative case that must fail, test of the previous version, effect of disabling the feature and evidence that the existing path remains operational. |
| Decision | Accepted, failed, blocked, postponed or discarded with reason. Attach next person responsible, rollback procedure and condition for reopening. |

### Risks that change the decision

| Risk signal | Operational response | Condition for release |
|---|---|---|
| Works only in the experimental copy | Repeat in an isolated module and keep the effective graph. Review E01–E05. | Two external consumers resolve the correct versions. |
| Data lost when saving, importing or interrupting | Suspend the affected workflow, reproduce in a disposable copy and protect the last valid document. | B01–B04 pass after induced failures and restart. |
| Performance changes between runs | Separate warm-up, compilation, driver and presentation wait. Preserve all observations. | R02 and E29 with an agreed budget, comparable samples and an explanation of the extremes. |
| New image masks a defect | Freeze the reference, compare the first divergent pass and request visual review. | B25 or corresponding case with hashes and human assessment. |
| Client diverges or accumulates memory | Locate the first differing state, limit history and trial a return from a checkpoint. | E16–E18 and B24 repeated with an intentional failure detected. |
| Hardware or external integration unavailable | Record the target as having no evidence and keep the alternative already validated. | Native evidence or explicit withdrawal of the support claim. |
| Advanced solution exceeds cost | Confine the experiment to an option turned off by default and compare it with the simple method. | Observable gain in the usage scene, cost within the profile and tested rollback. |

### Release checklist per platform

- [ ] The candidate can be rebuilt and each external dependency has an identified version and provenance.
- [ ] The required tests pass explicitly. The negative tests detect the introduced defect. The changed images have been reviewed.
- [ ] The selected examples open outside the repository and user data survives interruption and rollback.
- [ ] The matrix has device evidence for each claim made. Input, presentation, audio and accessibility are itemised.
- [ ] The E28 extended trial and the E29 budgets have results. The proposal restores the historical minimum of ten thousand steps per world windowless and four hours windowed on each reference graphics configuration.
- [ ] Package, guide, revision, incompatibility notes and rollback procedure agree. Check the [version policy](../m13-m16/trogon/docs/versions.md).
- [ ] The person responsible for E35 records a decision per target, with blockers and the reason for each exclusion. A cell without a test remains without a test.

## 9. Use and maintenance

1. Open the [dashboard](index.html) and select **Só M11** (M11 only) or search for an ID such as **M8-03**. Click the dependencies to navigate. **Sem bloqueio registrado** (no recorded blocker) considers only the relationships in the plan and the local evidence.
2. The dashboard starts with no execution marks. When recording evidence, include revision, environment, result and a reference to the report. The records stay in the browser and can be exported and imported as JSON. There is no data upload, login or synchronisation. The count records notes and does not grant automatic approval.
3. To review coverage, open the [matrix](RASTREABILIDADE.md). A result can require several tasks and a task can serve several sources. A suggested extension enters the release only by explicit decision.
4. The source of the tasks is in [data](dados/). The JSONL files have one object per line. The mapping tables use a source ID followed by the work IDs and a description. After editing, run `python3 plano-trogon/gerar.py` at the root and `python3 plano-trogon/gerar.py --check` to check the artefacts. Generation requires Python 3.10 or later and markdown-it-py 4.0.0. Reading requires no installation. Manually review the totals in this document when changing the scope.
5. The catalogue and the CSV are generated. The CSV uses UTF-8 and a semicolon separator. The links to repository evidence assume that the plan folder is at the Trogon root. The dashboard and the planning texts are readable offline. External references require internet access.
