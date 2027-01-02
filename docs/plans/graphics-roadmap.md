# Trogon graphics roadmap

See the [graphics implementation checklist](graphics-implementation.md) for the two follow-up audits and test results.

This checklist tracks the graphics work for Trogon 0.1. The reference links describe the Unreal features that informed the goals. The check marks refer to Trogon's own implementation. Native DirectX 12 and Metal measurements are still pending.

## Existing foundations to keep

- GPU-resident scenes, incremental uploads, cached shadow pages, GPU light clustering, meshlets and occlusion culling.
- [Hierarchical mesh streaming](https://github.com/TrogonEngine/render/blob/a7f9d54550c3f658fc35670f8a77619ee50f5474/geometrypages/README.md), [virtual textures](https://github.com/TrogonEngine/render/blob/a7f9d54550c3f658fc35670f8a77619ee50f5474/virtualtexture/README.md), terrain streaming and procedural world tools.
- [Dynamic GI](https://github.com/TrogonEngine/render/blob/a7f9d54550c3f658fc35670f8a77619ee50f5474/dynamicgi/README.md), reflection probes, [animated ray geometry](https://github.com/TrogonEngine/render/blob/a7f9d54550c3f658fc35670f8a77619ee50f5474/docs/animated-rays.md), Vulkan ray queries and acceleration structure updates.
- Temporal AA, skin and morph motion vectors, dynamic resolution, FSR 1, intermediate frame generation, volumetric atmosphere, ocean rendering and post-processing.
- [Physical GPU regression suite](../../examples/lightroom/README.md) for the Intel UHD 770 and RTX 3070 Ti.

## P0 · Make scenes look consistent

### 1. Finish graphics features already in review

- [x] Integrate textured, animated and depth-faded particles and area lights across [Core #52](https://github.com/TrogonEngine/core/pull/52), [Effects #15](https://github.com/TrogonEngine/effects/pull/15) and [Renderer #73](https://github.com/TrogonEngine/render/pull/73).
- [x] Verify area-light shadows, indirect lighting and 2D particle textures from [Renderer #77](https://github.com/TrogonEngine/render/pull/77) in an SDK project.
- [x] Carry secondary UVs and vertex colors from [glTF import](https://github.com/TrogonEngine/assets/pull/22) through [drawing](https://github.com/TrogonEngine/render/pull/67) and [texture streaming](https://github.com/TrogonEngine/render/pull/66).
- [x] Verify [KTX2 and mobile texture baking](https://github.com/TrogonEngine/assets/pull/23) through [GPU texture sampling](https://github.com/TrogonEngine/render/pull/68) on devices that support each format.
- [x] Compare the same packed scene in Studio, the SDK player and a packaged game with matching exposure and quality settings.

### 2. Dynamic lighting and reflections

Reference · [Lumen global illumination and reflections](https://dev.epicgames.com/documentation/en-us/unreal-engine/lumen-global-illumination-and-reflections-in-unreal-engine)

- [x] Start with the red ball, a mirror, a point light and a moving wall. Lock exposure and compare direct, reflected and indirect lighting separately.
- [x] Shade ray hits with local lights, material textures, emission and room lighting. The [baseline reflection shader](https://github.com/TrogonEngine/render/blob/a7f9d54550c3f658fc35670f8a77619ee50f5474/shaders/rt.wgsl#L374-L414) used sunlight and environment irradiance.
- [x] Combine screen-space reflections, scene rays and probes. Preserve reflected objects when they leave the screen.
- [x] Reduce GI leaks around thin walls, corners, stairs and doors with better probe placement and visibility tests.
- [x] Prioritize changed GI regions, retain stable lighting elsewhere and stop probe work after convergence.
- [x] Add rough reflection sampling, temporal denoising and a bounded second bounce for mirrors.

### 3. Temporal image quality

Reference · [Temporal Super Resolution](https://dev.epicgames.com/documentation/en-us/unreal-engine/temporal-super-resolution-in-unreal-engine)

- [x] Extend [motion vectors](https://github.com/TrogonEngine/render/blob/a7f9d54550c3f658fc35670f8a77619ee50f5474/docs/animated-motion.md) to wind, custom deformation, particles and supported transparent surfaces.
- [x] Reject stale image history around moving silhouettes, newly revealed backgrounds, reflections and emissive effects.
- [x] Build a temporal upscaler that reconstructs output detail from lower-resolution frames, depth, motion and jitter.
- [x] Stabilize fine foliage, wires, hair, decals and distant specular highlights while moving.
- [x] Test camera cuts, teleports, view changes and dynamic-resolution transitions with HUD text excluded from reconstruction.

### 4. GPU residency, profiling and frame budgets

- [x] Show GPU time, draw and dispatch counts, upload bytes, VRAM, cache reuse and streaming stalls per pass in Studio.
- [x] Verify that a settled scene stops redundant uploads, shadow renders, GI updates and unnecessary presentation. Keep animation, input and time-dependent effects responsive.
- [x] Move large-scene light selection, visibility compaction and indirect draw preparation onto the GPU where profiling shows a bottleneck.
- [x] Persist shader and pipeline caches across launches with driver, shader, format and device invalidation.
- [x] Track median, 95th and 99th percentile frame times for camera travel, first use, teleports and crowds. Set separate quality budgets per GPU tier.

## P1 · Scale from a room to a playable world

### 5. Virtualized geometry and textures

Reference · [Nanite virtualized geometry](https://dev.epicgames.com/documentation/en-us/unreal-engine/nanite-virtualized-geometry-in-unreal-engine)

- [x] Bake reusable mesh hierarchies with geometric error bounds and seam-safe simplification.
- [x] Select visible clusters and request detail pages from the GPU using screen-space error and depth.
- [x] Stream geometry asynchronously with bounded decoding, upload time and memory. Keep a coarse surface visible during misses.
- [x] Extend streaming to repeated transforms, foliage and deforming meshes with conservative motion bounds.
- [x] Coordinate virtual texture, geometry and ray-structure residency under a shared VRAM budget. Visualize missing and evicted pages.

### 6. Shadows and dense local lights

References · [Virtual Shadow Maps](https://dev.epicgames.com/documentation/unreal-engine/virtual-shadow-maps-in-unreal-engine) · [MegaLights](https://dev.epicgames.com/documentation/en-us/unreal-engine/megalights-in-unreal-engine)

- [x] Extend existing local shadow pages to directional sun shadows across near and distant terrain.
- [x] Invalidate pages touched by moving casters, changing light bounds, wind and animated geometry.
- [x] Add soft contact shadows with penumbra width driven by light size and blocker distance.
- [x] Evaluate many overlapping lights with a predictable GPU time budget. Prevent visible flicker as light priorities change.
- [x] Add light profiles, projected light patterns and controls for volumetric scattering. Test a moving camera through a night street.

### 7. Materials, glass and transparency

Reference · [Substrate materials](https://dev.epicgames.com/documentation/en-us/unreal-engine/overview-of-substrate-materials-in-unreal-engine)

- [x] Bring the [material graph](https://github.com/TrogonEngine/trogon/blob/main/authoring/editor/docs/material-graph.md) into Studio with live engine shading, reusable functions, material instances and parameter overrides.
- [x] Support layered coatings, wetness, anisotropic metal, cloth sheen and physically based skin scattering.
- [x] Refract visible scene geometry through glass and water using thickness, absorption and surface normals.
- [x] Handle overlapping glass, hair and smoke with a bounded order-independent transparency technique.
- [x] Validate colored transmission, transparent shadows, depth of field and fog against a glass-and-smoke test scene.

### 8. World building, landscapes and procedural placement

References · [World Partition and HLOD](https://dev.epicgames.com/documentation/unreal-engine/world-partition-hierarchical-level-of-detail-in-unreal-engine) · [Procedural generation with streaming](https://dev.epicgames.com/documentation/unreal-engine/using-pcg-with-world-partition-in-unreal-engine)

- [x] Stream world cells around players and cameras with predictive loading, editable data layers and large-coordinate precision.
- [x] Generate distant proxies for buildings, forests and districts. Keep materials, shadows and collision aligned at transitions.
- [x] Add nondestructive terrain sculpting, spline roads and rivers, vegetation painting and terrain material blending.
- [x] Preview procedural placement rules in Studio. Regenerate only affected cells and preserve manual edits.
- [x] Validate a continuous trip from a room through a city into a forest, including fast travel and return.

## P2 · Characters, effects and environments

### 9. GPU visual effects

Reference · [Niagara effects](https://dev.epicgames.com/documentation/unreal-engine/overview-of-niagara-effects-for-unreal-engine)

- [x] Keep particle spawning, simulation, collision, sorting and culling in GPU buffers.
- [x] Support ribbons, mesh particles, trails, vector fields, event-driven emitters and depth collisions.
- [x] Give smoke and particles believable shadowing, lighting, fog interaction and depth of field.
- [x] Build a Studio effects graph with timeline scrubbing, parameter curves, deterministic replay and reusable emitters.
- [x] Measure overdraw and simulation cost. Apply distance and significance budgets to explosions, fire, sparks and rain.

### 10. Characters and crowds

Reference · [Hair rendering and simulation](https://dev.epicgames.com/documentation/unreal-engine/hair-rendering-and-simulation-in-unreal-engine)

- [x] Add strand hair, brows and fur with groom import, simulation and card-based distance levels.
- [x] Improve skin, eyes, teeth and facial materials under daylight, indoor lighting and close-up shots.
- [x] Add artist controls for facial poses, corrective deformation, cloth and secondary motion.
- [x] Coordinate animation frequency, mesh detail, shadows, hair and ray geometry across crowd distances.
- [x] Validate close-up to crowd transitions with moving lights, mirrors and captured VRAM usage.

### 11. Water, atmosphere and weather

- [x] Connect rivers, lakes and oceans with shore blending, depth-dependent wave behavior and continuous water levels.
- [x] Add underwater transitions, light absorption, caustics, local ripples, wakes and object interaction.
- [x] Synchronize clouds, sky radiance, fog, sunlight, GI and exposure through day-night and storm transitions.
- [x] Accumulate rain, snow, puddles and wetness on materials using shared weather and wind data.
- [x] Test sunrise, heavy rain, underwater entry and sunset as a continuous camera sequence.

## P3 · Cinematics and shipping quality

### 12. Cameras, post-processing and HDR

- [x] Author, save and blend [post-process volumes](https://github.com/TrogonEngine/trogon/blob/main/graphics/render/docs/post-processing.md) directly in Studio with visible boundaries and priorities.
- [x] Expose filmback, focal length, aperture, shutter speed, ISO, focus tracking and exposure metering.
- [x] Add cinematic depth of field, lens distortion, controlled glare, grading curves and LUT previews.
- [x] Deliver HDR10 or scRGB through the display surface with calibrated paper white, peak brightness, UI luminance and SDR capture.

### 13. Sequencing and offline rendering

References · [Movie Render Pipeline](https://dev.epicgames.com/documentation/unreal-engine/movie-render-pipeline-in-unreal-engine) · [Path Tracer](https://dev.epicgames.com/documentation/en-us/unreal-engine/path-tracer-in-unreal-engine)

- [x] Create a multitrack timeline for camera cuts, characters, lights, materials, sound and effects.
- [x] Support deterministic scrubbing, warm-up frames, subframe sampling and resumable batch rendering.
- [x] Export linear EXR sequences with depth, normals, motion, object IDs and separate lighting passes.
- [x] Build a GPU path tracer for offline stills and reference images that expose errors in real-time shading.

### 14. Studio diagnostics and platform delivery

- [x] Add viewport modes for lighting only, albedo, roughness, normals, depth, motion, overdraw, GI probes, shadows and residency.
- [x] Let artists select a pixel or object and inspect its material, contributing lights, reflection source and LOD.
- [ ] Run repeatable image and performance tests on Vulkan, DirectX 12 and Metal hardware. Record backend-specific feature support.
- [x] Add [AMD FSR 3 upscaling and frame generation](https://github.com/TrogonEngine/trogon/blob/main/graphics/render/docs/animated-motion.md#amd-fsr-3-on-vulkan) on Linux Vulkan. Verify moving images, cuts, resize and GPU synchronization.
- [x] Ship named quality presets with measured costs, explicit device requirements and a reproducible benchmark scene.

## Remaining acceptance checks

Run the [native qualification tests](https://github.com/TrogonEngine/trogon/tree/main/graphics/render/cmd/qualify) on a Windows x64 device with DirectX 12 and an Apple silicon Mac with Metal. Record the adapter, driver, revision, image results and frame timings for each device.

## Regression scenes

Keep the [packed room](../../examples/lightroom/README.md) and its four camera states in the suite. Compare Studio, the SDK and packaged playback on the same device. Separate regressions cover glass and smoke, GI leakage, temporal trails, idle rendering and the red ball in a mirror.

See the [camera guide](https://github.com/TrogonEngine/trogon/blob/main/graphics/render/docs/post-processing.md), [SDK sequencing and EXR export](../../graphics/render/media/film/README.md) and [Studio pixel inspector](https://github.com/TrogonEngine/trogon/blob/main/authoring/editor/docs/gpu-passes.md).
