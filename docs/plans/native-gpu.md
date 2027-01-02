# GPU-driven Vulkan rendering for Trogon

**Goal.** Keep every Harbor delivery interval at or below 16.667 ms with 20 normal-priority CPU competitors. Keep the full scene, lighting, simulation, shadow coverage, reflections, resolution and temporal quality. Measure input latency and presentation independently. A higher average alone cannot qualify a build.

**First priority.** Stop rebuilding visibility, binding state and draw commands for an unchanged scene. The first end-to-end implementation should take a moving camera, a moving offscreen caster and two lights from scene updates to a presented image, with GPU-generated draws and no visibility readback. Start with the depth and shadow passes. Extend to opaque materials after proving that slice.

## Current path and measured constraints

Linux already uses Vulkan. [Window integration](../../graphics/render/window/window.go) obtains a view from [platform](https://github.com/TrogonEngine/platform). The [device](../../graphics/render/backend/wgpu/device.go) adopts the window device. The renderer builds a portable command list and [replays it](../../graphics/render/backend/wgpu/submit.go) into [gpu](https://github.com/TrogonEngine/gpu). The Vulkan backend already batches held driver calls, tracks barriers and orders submissions. [Combined shadow culling](../../graphics/render/gpu_caster_layers.go) already uses one compute dispatch for eligible projections. [Packed geometry](../../graphics/render/shadow_pack.go) already enables counted draws for solid, rigid meshes.

The January 1 screen used Harbor 2dffae16, engine 8470dea1, GPU a328b4a4 and the shared Trogon Go fork d5c95745. The test machine had an i7-12700 and RTX 3070 Ti. These are short virtual-compositor runs. Diagnostics used independent launches.

| Measurement | Result | Implication |
| --- | --- | --- |
| Two loaded walks with GPU shadows and the opt-in Go order cache | 67.55 FPS, 222 of 1,351 late, p99 22.251 ms | Late frames averaged 2.298 ms beyond budget. P99 needs 5.585 ms of improvement. |
| CPU scheduling on 162 late frames | Mean 7.674 ms ready to run, including 3.178 ms in encoding and 3.245 ms in submission | Eliminate repeated CPU work on these two stages. Track descheduling separately. |
| Separate instrumented Vulkan walk, 123 late intervals with one acquire and present each | Median acquisition 0.025 ms, mean 6,703 held calls in 68 batches, mean 1.843 ms inside batch calls | Replacing one language boundary per pass leaves the driver processing thousands of commands. |
| Same probe without competitors | On 66 late intervals, the in-flight throttle averaged 12.971 ms and runnable wait averaged 0.008 ms | Track GPU completion and queue depth even when CPU contention is low. |
| Separate pass-timestamp run | 544 complete results, one unavailable, maximum summed passes 16.047 ms, zero measured pipeline compilations | GPU headroom is limited. Test the total GPU time of each offload. |
| Same executable, GPU shadows vs combined camera and shadow visibility | 66.47 vs 55.61 FPS, 33.32 vs 54.61 shadow layers per sample | Camera detail selection can invalidate every cached page. Preserve page reuse before expanding GPU work. |

The time through acquisition includes update and rendering work before the first request for a surface view. The Vulkan call itself is a small part of that interval. Runnable time is part of wall time. Pass timestamps can overlap CPU work and exclude work outside timed passes. Timestamp writes can also disable the held-pass path. Keep those numbers separate from scored runs.

## First implementation and its limits

The adaptive path keeps level selection on the CPU for casters using the virtual shadow cache. The camera and shadow passes still cull on the GPU. This reduces the population of the camera compute jobs. Explicit GPU levels, non-casters and GPU invalidation retain the original policy.

In the first four paired walks with combined culling, page reuse rose from nearly zero to about 21 pages per sample. Throughput rose from 57.49 to 65.74 FPS. The late rate fell from 60.43% to 20.68%, but p99 rose from 25.324 to 30.665 ms. Keep the shadow-only benchmark as a separate comparison. The full native recording path remains planned.

[The Vulkan regression test](../../graphics/render/camera_lod_test.go) moves a caster above the camera between spotlights. On the original renderer a small camera translation redrew all eight pages. The revised renderer reused the pages and matched the reference pixels while the caster moved. In the 601-frame Harbor comparison against shadow-only culling, the peak channel difference was 77/255 for the previous combined path, 3/255 for the revision and 3/255 for a shadow-only repeat. Pixel counts differed even when peaks matched.

## Integration sequence

### 1. Separate camera visibility from shadow validity

- Start in [camera level selection](../../graphics/render/camera_lod.go), [resident visibility](../../graphics/render/resident_instances.go) and the [shadow cache](../../graphics/render/shadow_cache.go). Keep adaptive camera culling active. Preserve the CPU's knowledge of which casters changed detail level where cached virtual pages depend on it. Keep explicit GPU instance selection available.
- For full GPU level selection, retain the previous and current mesh ranges, transforms, material generation and displacement bounds per stable caster. Compare the two on the GPU. Mark pages intersecting either footprint, using the light's projection and reach. Include disocclusion, removals, camera cuts, animated and masked geometry, wind, light motion and atlas relocation. A camera-hidden caster can still affect a light or a reflection.
- Feed that mask into the existing GPU shadow page and indirect command paths. A clean page must retain its depth contents. Skip clearing and drawing it. On overflow, missing history or an unbounded shader, conservatively redraw affected projections. Avoid same-frame CPU reads of GPU decisions.

**Exit.** Pan a view without changing levels, cross a level boundary, move a hidden caster between two lights, then remove it. Compare every frame with forced redraw. Require equivalent coverage, one eligible culling dispatch and page counts close to the shadow-only path. Prove camera dispatches were executed.

### 2. Record a native Vulkan frame on the existing device

- Let the GPU module own adapter selection, device creation, queues, pools, resource lifetime and swapchain synchronization. Keep window handles, input, resize and event delivery in platform. Initially adopt the current device and queue. Transfer creation behind the same interface in a separate change. Compare windowed and headless features on the same adapter.
- Add an optional typed recording interface at the renderer backend boundary. Compile pass resource uses, immutable draw state and layouts into a reusable plan when scene or pipeline generations change. Record compatible spans directly through the Vulkan backend. Keep opaque handles inside the GPU module. Keep one queue owner and the existing validation, upload and completion accounting.
- Record the first native slice from depth and shadow data to the normal lighting consumer. Declare each attachment, read, write and transition before the pass starts so barriers can be emitted before drawing. Generate explicit dependencies from upload to compute, compute writes to indirect reads and shader reads, and depth writes to sampling. Keep rendering and compute on the graphics queue until overlap is demonstrated.
- Check all capabilities and capacities before recording. Select the portable path for unsupported spans with explicit state transitions. If recording fails halfway, discard the unfinished buffer and restore tracked state. After a successful submit, never replay the frame to recover a diagnostic error.

**Exit.** Run the same scene on both paths with validation enabled. Check resource state, draw ranges, device loss and retry, including multiple windows and an offscreen submission between acquire and the first window draw. Record CPU time and native command counts per pass. The new path must bypass per-draw command-list translation for the migrated passes.

### 3. Keep scene data resident and generate draws on the GPU

- Extend [resident uploads](../../graphics/render/resident_upload.go) with stable slots and generations for meshes, instances, materials and lights. Reuse the existing mesh and texture storage. Upload changed ranges and tombstones through bounded frame-local staging. Retire slots, descriptor entries and storage after the last referencing submission completes. Keep current and previous transforms for motion vectors.
- Share source bounds across camera, reflection and shadow views. Generate separate visibility results, compact instance IDs and write indexed indirect arguments per compatible pipeline, mesh range and material class. Expand the shader in [caster_layers_compute.wgsl](../../graphics/render/shaders/caster_layers_compute.wgsl). Preserve layer ranges and the existing storage limit. Track overflow and make capacity checks conservative.
- Migrate rigid, displaced and alpha-tested casters in separate patches. Displaced draws require the actual vertex attributes, material and deformation parameters. Alpha-tested draws require identical UVs, textures and cutoff. Use texture arrays only within reported limits. Keep transparent ordering, skinning, morphs, unsupported shaders and special passes on their validated paths until each has parity.
- Use counted multi-draw and indirect first-instance only when supported. Keep bounded alternatives for devices lacking those features. Avoid per-object descriptor rebinding. Cache pipeline and geometry bindings across eligible draws. Keep command recording short as object counts grow.

**Exit.** Count submitted commands, batches, CPU-generated draws, visible IDs, upload bytes, high-water VRAM and GPU time. Aim to halve held calls and reduce loaded p99 by at least 2 ms in the first large slice. Reject a command-count win that makes frame delivery worse.

### 4. Control completion, presentation and latency

- Allocate command pools, mapped upload ranges, descriptors and timestamp queries per in-flight slot. Reclaim on the completion value of that slot. Start with the current two-frame bound. Track time waiting for the oldest submission, its queue depth and the GPU work immediately preceding it.
- Acquire the window image as late as its first use allows. Preserve [offscreen isolation](../../graphics/render/backend/wgpu/swapchain.go). The first relevant surface submission consumes the acquire semaphore. Presentation waits for all writes to that image. Preserve semaphore reuse checks, present transitions and platform pacing on timeout, resize, suboptimal or lost surfaces.
- Move independent CPU preparation ahead of a wait only when it cannot overwrite in-flight data. Test a dedicated compute queue only after a timeline demonstrates slack and ownership transfers are covered. Measure simulation-to-display latency before considering a deeper queue.
- Use delayed [whole-frame timestamps](../../graphics/render/backend/wgpu/timestamps.go) for low-overhead observation. Sample per-pass queries separately. Correlate packet, submission and present IDs. Include missing and replayed IDs explicitly. Test real display pacing in addition to the virtual compositor.

**Exit.** Repeatedly resize, minimize, restore, switch display modes, reload shaders and open two Studio views. Check image ownership and completion for every submission. Reject stale inputs, extra frame buffering, polling loops and device-wide waits in the steady frame path.

### 5. Recover GPU headroom and finish the shared path

- Profile opaque lighting, shadow projection, depth prepass, reflections and tonemapping on the new path. Prioritize hidden work, overdraw and redundant loads or stores. Use conservative hierarchical depth rejection only after testing disocclusion and cuts. Keep the existing lighting equations, shadow filters, temporal history and reflection resolution.
- Integrate through [Studio](../../authoring/editor/studio), Harbor, Canopy Flight and [Waterworks](https://trogonengine.github.io/docs/waterworks/). Retain editor picking, thumbnails, docking, previews, capture and readback. Keep WGSL as the shader source and compile through the existing SPIR-V path. Preserve WebGPU/browser, Metal, DX12, software and headless coverage.
- Use a single [Go fork](https://github.com/TrogonEngine/trogon-go) for all builds with cgo disabled. Reprofile after migrating the draw loops. Use compiler improvements for measured upload, extraction or simulation work that remains on the CPU. Keep GC, scheduler priority and production worker count unchanged during comparisons.

## Promotion and rollback

1. Freeze source revisions, compiler and flags, PGO profile, driver, stage and image settings. Use the [Harbor benchmark](https://github.com/TrogonEngine/trogon-go/blob/trogon/trogon/HARBOR_BENCHMARK.md) with the delivery route, 1920 × 1080, TAA, seed 0, 72 FPS cap, VSync off and adaptive resolution off. Alternate control, candidate, candidate, control. Run two blocks for screening and five for qualification, separately with zero and 20 competitors.
2. Keep every interval after the first present. Report count over 1/60 s, longest streak, cumulative excess, p50, p95, p99, worst, per-run FPS and input latency. Track shader compilation, allocations, GC, runnable wait, queue depth, uploads, GPU timings, page reuse and active dispatches. Verify actual hardware and reject software fallback. Keep diagnostics outside timing qualification.
3. Compare 601 matched moving frames against an independent reference and a repeat reference. Check maximum channel difference, changed pixels, worst tiles and temporal deltas. Inspect shadows, water, reflections, vegetation, motion vectors and camera cuts. Add exact small-scene pixel and object ID tests. Investigate local deviations even when aggregate error falls.
4. Enable by backend and supported capability only after those checks. Keep a portable override for bisection. Reject regressions in quality, p99, latency or device stability. Require **zero** late intervals across qualification runs before claiming a sustained 60 FPS minimum. Report any remaining misses and retain the previous default until the cause is understood.
