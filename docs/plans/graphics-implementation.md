# Graphics implementation and verification

This follows the two audits of `feat/spectral-caustics` at `20989712` including the existing local changes. All 82 entries have implementation and local test evidence. A check records the work exercised in this workspace. The [hardware checks](#hardware-validation) separate live output from cross-compilation, input readback and simulated SDK calls. The main noise measurements are in P2-01, P2-02 and G01–G04.

The [next 200 improvements](rendering-progress.md) have a separate progress record.

## Reproducing the local build

Start at the engine repository root. `go.mod` pins [GPU `a3128e3e`](https://github.com/TrogonEngine/gpu/commit/a3128e3e6c803c32942dac0b360a0cc9d0bd5e71) for timestamp capture, native ray queries, NGX and XeSS-FG, [shader `0667a318`](https://github.com/TrogonEngine/shader/commit/0667a3184d7bb7529d6ee8d582a8abe0ed4db33e) for DXIL and MSL, and [platform `cede00e0`](https://github.com/TrogonEngine/platform/commit/cede00e0428f77e00cab450b15e3349cb4403325) for HDR10 surfaces. The checks below use those revisions directly.

```sh
export GOWORK=off
go test -short ./graphics/render/media/film ./foundation/core/contracts/gfx ./graphics/render/backend/wgpu ./graphics/render/window
go test -timeout 35m -short -tags trogon_framegen,trogon_rayquery ./graphics/render
go test -short github.com/trogonengine/gpu/temporalsr github.com/trogonengine/gpu/xefg github.com/trogonengine/gpu/internal/encoder
GOD3_GFX_BACKEND=vulkan go test -count=1 -tags trogon_framegen,trogon_rayquery ./graphics/render \
  -run '^Test(ReferenceAdaptive|ReferenceSources|ReferenceCausticFocus|CausticSources|PhysicalLens|MovingRayHistory|NativeMovingRayHistory|NativeRayBuildTimings|XeSSFrameInputs|VulkanFramePacing|VulkanSurfaceLevels)$'
GOD3_GFX_BACKEND=vulkan go test -count=1 -tags trogon_rayquery ./graphics/render/media/film -run '^Test(VulkanBatch|VulkanFilmLayers)$'
```

Run the Vulkan commands once per device, selecting its ICD with `VK_DRIVER_FILES`. SDK runtimes are separate. See [provider setup and tests](../../graphics/render/docs/high-end-rendering.md#dlss-xess-and-metalfx). The NVIDIA test build used SDK revision `9981c635`, runtime 310.9.16 and a local test GUID. Supply your own project GUID for distribution. The Intel bindings target SDK revision `de0fb9c1`.

## Original twelve

- [x] **P2-01 · Adaptive path tracing**
  [Sampling and counts](../../graphics/render/media/film/README.md#reducing-noise) in the reference shader, Prism and EXR. `TestReferenceAdaptive` on the RTX 3070 Ti and UHD 770 reduced the spectral budget on 14,399 of 16,384 pixels. Full-budget edges matched exactly. On the 800×640 prism with 131,072 photons, a 3% target used 254.06 of 256 paths on average. Both filtered images measured 3.454 RGB RMS on the 0–255 scale against the existing 3,072-path reference. Fixed mode matched both original PNGs byte for byte. This scene has little room for savings.

- [x] **P2-02 · Temporal denoising for film**
  [Two-frame indirect filter](../../graphics/render/media/film/temporal.go) uses the previous pose's predicted depth and bilinear reprojection. `TestTemporalDenoise` checks variance, moving surfaces, rejection, clipping and raw preservation. `TestVulkanBatch` reproduced damaged temporal frames exactly on both GPUs and rejected history on cuts. The first shutter sample supplies motion for the exposure.

- [x] **P2-03 · Moving-object history in real-time ray tracing**
  [Opaque motion before tracing](../../graphics/render/raytrace.go) feeds the [history projection](../../graphics/render/shaders/rt_hybrid.wgsl) for reflected hits, rough receivers and light reservoirs. `TestMovingRayHistory` on both GPUs and `TestNativeMovingRayHistory` on RTX measured green 0.5312 for both rigid and skinned motion, 0.35 on a new identity or cut. `TestReservoirMean`, `TestReservoirReflection`, `TestMotionDeformation` and `TestHybridReflectionPixels` passed on both, as did all shader targets.

- [x] **P2-04 · DLSS Ray Reconstruction**
  [NGX reconstruction](../../graphics/render/tools/temporalsr/dlss.cpp) with [material guides](../../graphics/render/shaders/fidelity.wgsl) from the opaque pass and the nearest visible blended PBR layer. `TestNativeSuperResolution/DLSSD` passed with the 310.9.16 runtime on the RTX 3070 Ti, including diffuse, specular and packed normal/roughness readback, object motion, cut, resize, independent second view (201.19 nits in the HDR10 buffer) and detach. `DLSS` also passed. A second readback with half-opacity blue metal in front of red dielectric verified diffuse red 0.508, specular blue 0.504 and roughness 0.622. The guides are composited before native dispatch. After moving the pane behind the opaque cube, all three guide texels matched the original eight bytes each in the first frame.

- [x] **P2-05 · DLSS and XeSS frame generation**
  [DLSS-G and XeSS-FG setup](../../graphics/render/docs/high-end-rendering.md#frame-generation), [NVIDIA bridge](../../graphics/render/tools/temporalsr/dlss.cpp), [Intel input pass](../../graphics/render/xess_framegen.go), `gpu/xefg` proxy and XeLL markers. `TestGenerationProjection`, `TestGenerationDispatch` and the SDK build passed. The dispatch test uses an instrumented provider to check resource order, per-view state and release on failure. NGX on the RTX 3070 Ti reported generation unavailable. `TestNativeSuperResolution/DLSSG` confirmed successful SR recovery and skipped native interpolation. `TestXeSSFrameInputs` on both Vulkan devices read a green HUD over a red pre-UI pixel, depth 0.96667 and negative horizontal motion. `TestFrameTimeline` verified frame IDs, marker order, resets and failure recovery with a test driver. Windows AMD64 builds passed. Native generation and display pacing on both vendors are **unverified**.

- [x] **P2-06 · Caustics from area lights, emissive meshes and the sky**
  [Extended photon sources](../../graphics/render/docs/caustics.md) on the reference and real-time paths. `TestCausticSources` on RTX and Intel produced zero floor contribution in the dark control and peaks 5.36, 5.86, 7.43, 4.81 and 1.02 from rectangular, disc, tube, emissive and HDR sky sources in isolation. Mesh and sky real-time dispatches were active. The tube uses projected capsule area.

- [x] **P2-07 · Rough and frosted glass**
  [Visible GGX glass facets](../../graphics/render/shaders/reference_glass.wgsl) shared by reference, real-time path and photon tracing. `TestReferenceGlassFrost` swept roughness 0, 0.3 and 0.55 on a pane and a solid. On RTX the dark-side edge rose from 0 to 0.252 and 0.282 respectively, with crop energy ratios 0.918 and 0.796. Intel and RTX also passed absorption, dispersion, caustic energy and real-time glass comparisons. The model uses single scattering and a smooth back face for sheets.

- [x] **P2-08 · Traced reflections of particles and blended surfaces**
  [Particle BVH](../../graphics/render/ray_particles.go) merges analytic card and streak hits with forward-blended mesh layers. `TestParticleMirror` on RTX hardware queries and Intel compute measured red/blue 0.5/0.25 in front and 0.25/0.5 behind, then green 0.706 for an additive burst and zero after expiry. [Scope](../../graphics/render/docs/high-end-rendering.md#reflected-particles-and-moving-hits).

- [x] **P2-09 · Compressed neural material channels**
  [Resident five-map sets](../../graphics/render/neural_material.go) bind packed words directly in all five texture slots. Visibility, picking, motion and projectors reconstruct them on demand. Rays share a compressed copy in the scene buffer. `TestNeuralMaterialPixels` measured 112,080 bytes versus 436,900 expanded, with shaded RMS 0.252 on RTX and 0.200 on Intel. `TestResidentNeuralCoverage` measured 350,192 bytes for a 512² cutout versus 1,398,100 expanded. `TestResidentNeuralVisibility` checks ray header sharing, masks, blended shadows and motion.

- [x] **P2-10 · Physical multi-element lenses**
  [Spherical lens prescriptions](../../graphics/render/media/film/README.md#physical-lens) trace physical interfaces from the sensor, with aperture clipping, dispersion and Fresnel transmission. `TestLensPrescription` solves an analytical focus and rejects invalid layouts. `TestPhysicalLens` on both GPUs measured 0.8358 axial throughput and 215 partially covered pixels at focus versus 1,203 defocused at f/4 and 463 defocused at f/12. `TestSpectralReference` and shader target tests also passed.

- [x] **P2-11 · Authored spectral materials**
  [Sixteen-band curves](../../graphics/render/docs/high-end-rendering.md#authored-spectra) pass through the baker and compact ray coverage records. `TestMeasuredSpectra` checks all curves and bad bands. `TestSpectrumStorage` checks size and ownership. `TestSpectralAuthored` measured 0.5000 per channel on both GPUs for half tint and half transmission of a two-unit emitter, then separated red reflectance from blue emission while preserving RGB mode.

- [x] **P2-12 · Packed and compressed Gaussian splats**
  [Compressed PLY codec](../../graphics/render/gaussian_packed.go) and `splats -pack`. `TestPackedPLY` round-trips 521 splats across three chunks for all supported SH degrees. `TestPackedPLYWords` checks independent bit fields and malformed files. `TestGaussianTwoViews` compared the packed and original images on both GPUs with RMS below 0.33 on the 0–255 scale. `AppendCompressedPLY` keeps the chunk table, vertex words and SH bytes in VRAM. `TestVulkanPackedGaussian` compares 300 degree-three splats against the decoded path and verifies a four-byte order stream per visible instance. It also compares a regular splat sorted between two runs of compressed splats with the fully decoded image.

## Path tracing and indirect light

- [x] **G01 · Direct sampling of emissive meshes**
  [Direct triangle sampling](../../graphics/render/reference_sources.go) with [balanced diffuse contributions](../../graphics/render/shaders/reference_sources.wgsl). At 32 samples and two bounces `TestReferenceSources` on RTX and Intel measured RMS 1.5194 → 0.0919 on a receiver illuminated by a sign. Mean radiance 0.8911 → 0.8760. [Skinned emitters](../../graphics/render/media/film/README.md#small-bright-sources) use the current vertex buffer for positions and density. With translation and nonuniform joint scale RMS fell from 1.4395 to 0.0835 on both GPUs.

- [x] **G02 · Importance sampling for HDR skies**
  [Cubemap importance sampling](../../graphics/render/reference_sources.go) integrates texel solid angle, filtering and the directional PDF. In `TestReferenceSources` a small HDR patch behind a window measured RMS 0.9208 → 0.2007 on both GPUs at 32 samples, with mean 0.5900 → 0.5856. These are independent-seed estimates. Both shader targets passed with and without volumes.

- [x] **G03 · Scattering inside volumes in the offline path tracer**
  [Reference volume integration](../../graphics/render/shaders/ray_medium.wgsl) adds emission and single scattering from the sun and the volume light grid to indirect radiance at each path segment, including portals. `TestVulkanVolumeTransport` measured red 4 → 1.471 → 0.541 through optical depths 0, 1 and 2. Blue sunlight added 0.303 on both GPUs and on native RTX traversal. The SPIR-V and DXIL variants compiled.

- [x] **G04 · Noise reduction for caustics in mirrors and through glass**
  [Secondary receivers](../../graphics/render/reference_photon_filter.go) preserve raw samples. `TestReferenceCausticSecondaryNoise` compares 2,048 and 131,072 photons. Filtered/raw RMS ratios for direct, window and mirror views were 0.264, 0.234 and 0.214 on RTX, 0.279, 0.241 and 0.114 on Intel with the narrower sparse-map filter. Total energy matched within 0.01%. The 800×640 prism glass crop fell from 5.722 to 5.109 RMS at 256 paths with an unchanged raw PNG. The RMS uses RGB values from 0 to 255 against the existing filtered 3,072-path reference, in the crop (360,55)–(680,380). A separate RTX quality render with `-single -width 800 -samples 512 -passes 8 -photons 262144 -abbe 9` measured 3.303 on glass and 2.460 across the image. This second run uses more samples and photons.

- [x] **G05 · Glossy metal bounces in per-pixel GI**
  [Per-pixel paths](../../graphics/render/shaders/pixel_gi.wgsl) sample the GGX lobe and avoid reusing diffuse history on metal. Turning the steel reflector in `TestPixelGIMetal` changed the dominant channel from blue to red on both GPUs. The opposite channel stayed below 0.00002.

- [x] **G06 · Faster indirect lighting response to lamp changes**
  [Local history invalidation](../../graphics/render/pixel_gi.go) also covers the previous location of a moved light. `TestPixelGIHistory` measured 0.000000 residual in each of the first six frames after switch-off with TAA on both GPUs. `TestPixelGILampRegions` checks rebasing and overflow. The room's mean block error in `TestPixelGIReference` was 4.0% on RTX and 4.1% on Intel.

- [x] **G07 · Per-pixel bounced light for transparent receivers**
  [Separate depth and history](../../graphics/render/docs/pixel-gi.md#transparent-receivers) for the nearest translucent PBR surface. In `TestPixelGITransparent` a sheet received 0.88776 red on RTX and 0.88782 on Intel. Both readings fell to zero after it moved behind a wall. Deeper layers and particles retain ambient lighting.

## Light sources and shadows

- [x] **G08 · Shadows sampled along tube lights**
  [Tube shadow sampling](../../graphics/render/docs/lighting.md#tube-lights) supports two mapped origins and samples the projected capsule in ray tracing. `TestReferenceTubeShadow` measured 71.48% transmission for a strip blocking 30% of the projected tube, then 100% after rotation, on both GPUs. Regular and paged maps in `TestTubeShadowSpan` gave 199 open, 154 partially covered and 198 rotated. Intel's cold pipeline exceeded the test timeout on the first run and passed on repeat. The test now prewarms its lighting variant.

- [x] **G09 · Light-channel masks for ray-traced shadow blockers**
  [Ordered shadow hits](../../graphics/render/shaders/rt.wgsl) skip excluded objects before sampling opacity or glass. `TestTracedBlockerChannels` measured 0.2003–0.2023 with two excluded blockers for a lamp, sun and moon on both GPUs. Either included blocker reduced the reading to zero. `TestLightChannelShadows` and `TestReferenceGlassShadows` also passed.

- [x] **G10 · Light channels for dynamic GI probes**
  [Mesh probes](../../graphics/render/lighting/dynamicgi/probes.wgsl) and CPU proxies respect receiver and blocker masks. `TestProbeChannels` found no coefficient change when adding an excluded lamp. `TestVulkanMeshProbes` compared all CPU and GPU coefficients to within 0.001 for mask changes including bit 7 on both GPUs. Large probe trees and filtered history passed too.

- [x] **G11 · Full IES light profiles in traced shading**
  [Shared projector lookup](../../graphics/render/shaders/projector.wgsl) reads the scalar distribution through the existing ray storage binding. In `TestTracedProjectors` the asymmetric profile gave left and right mirror readings of 0.939 and 0.051 on both GPUs. `TestProjectorDistribution` checks polar data and peak normalization.

- [x] **G12 · Spatially varying projector colors in reflections**
  [Traced pictures](../../graphics/render/shaders/rt_lighting.wgsl) share filtering with raster lights. `TestTracedProjectors` on both GPUs saw blue on one half of a mirror and red on the other, with zero cross-channel leakage. The halves swapped on playback and returned after a live upload. Both reference modes, spot, point, panel, playback and fog tests passed.

- [x] **G13 · Ray-traced moon shadows**
  [Two directional visibility samples](../../graphics/render/shaders/rt.wgsl) share the existing shadow word for opaque surfaces. In `TestTracedMoon` on both GPUs moving the cascade limit across a fixed floor sample gave 0.0000 moonlight inside and beyond the limit. Moving the blocker, excluding it or disabling shadows restored 0.6196. Sunlight stayed at 0.6196. `TestMoon`, `TestMoonReflection` and `TestTracedBlockerChannels` passed.

- [x] **G14 · Volumetric fog lit by rectangular and disc lights**
  [Fog integration](../../graphics/render/shaders/weather_fog.wgsl) uses four patches and the surface shadow map. `TestPanelFog` on both GPUs measured red values 181/0/181 for a rectangle facing the camera ray, facing away and emitting on both sides, and 180/0/180 for a disc. `TestShadowedFogBeams` retained 100/0/100 on the ninth spot.

## Materials and surface detail

- [x] **G15 · Thin-film interference in traced reflections and reference renders**
  [RGB and wavelength-dependent reflectance](../../graphics/render/shaders/thin_film.wgsl) read uniform material coatings. `TestTracedThinFilm` kept the bare control within 0.003 of 0.3 on both GPUs. At 420 nm thickness, tilting the plate changed the spectral green value from 0.080 to 0.138. The card in a mirror changed from red-dominant at 280 nm to green-dominant at 420 nm. Raster film, glass Fresnel and spectral materials also passed. Surface graph modulation remains raster-only.

- [x] **G16 · Glints under area lights and sky illumination**
  [Extended glints](../../graphics/render/shaders/glints.wgsl) vary with the projected source angle. On both GPUs `TestExtendedGlints` measured 98.1% of smooth-panel power and 100.2% of smooth-sky power, with relative spreads of 1.72 and 0.21. The sunlight, camera tracking and mixed graph tests passed.

- [x] **G17 · Displaced geometry in ray tracing**
  [Displaced ray geometry](../../graphics/render/displace.go) uses the submitted cut, including tracks and seam welds. `TestDisplacementTraced` on both GPUs measured the step at 1.000 m, direct light 0.6963 falling to zero in shadow, a matching side silhouette and reuse on a stationary frame. A changed cut incurs readback and a synchronous BVH build when tracing.

- [x] **G18 · Displacement on skinned and morphing meshes**
  [Pose before subdivision](../../graphics/render/displace_pose.go) applies morph weights, baked motion and joint palettes. `TestDisplacementPose` on both GPUs measured height pairs 0.2/0.5, 0.7/1.0, 0.3/0.6 and 0/0.3 m, preserving relief and the caller's packet. `TestMorphPixels` passed. Changed poses rebuild their welds on CPU.

- [x] **G19 · World-space displacement mapping**
  [Triplanar and stochastic heights](../../graphics/render/shaders/displace.wgsl) share the color projection's lattice and normal weighting. `TestDisplacementHasNoCracks` checked every triangle edge in all four mapping combinations on both GPUs. Shader targets and both DXIL models passed.

- [x] **G20 · Procedural opacity in runtime material graphs**
  [Graph opacity](../../graphics/render/surface_opacity.go) compiles the UV-driven mask into color, depth, shadow, motion and picking programs. `TestSurfaceOpacity` returned IDs 1 and 2 on both GPUs and changed the floor from 238 to zero in the cutout's shadow. `TestPixelGraphRoundTrip` preserved the expression. Ray hits retain texture alpha.

- [x] **G21 · Independent decal texture sets**
  [Independent decal sets](../../graphics/render/decal_sheet.go) pack the five PBR channels on GPU with tile-safe mip chains. In `TestAnimatedGraphDecals` 16×16 and 3×3 maps produced RGB 245/0/0 and 0/0/245 on both GPUs. A joint change reused the atlas. Limits and recovery tests passed.

## Characters, cloth and hair

- [x] **G22 · Subsurface scattering from outside the frame**
  [Padded skin views](../../graphics/render/targets.go) render a 24-pixel margin at native resolution and crop after scattering. Temporal, upscaled, traced and subviews keep in-frame filtering. `TestSkinOffscreen` on NVIDIA and Intel matched the red channel at the edge and centre (141), fell to 11 without the external patch, and verified picking.

- [x] **G23 · Fiber shading under area lights**
  [Fiber lobes](../../graphics/render/shaders/pbr.wgsl) integrate four samples across rectangles, discs and tubes. In `TestPanelStrand` rotating the fibers changed the red channel from 32 to 115–116 on both GPUs. `TestHairIsLit` also passed.

- [x] **G24 · Shadows cast by facial fuzz**
  [Fuzz caster](../../graphics/render/shaders/shadow.wgsl) uses analytic coverage of the tapered light-space ribbon. Enable `appearance.FuzzStyle.CastShadows`. Both GPUs measured 220 clear, 215 covered twice in `TestFuzzShadows`. Cable sun, spot and point shadow tests passed.

- [x] **G25 · Hair self-shadowing for larger crowds**
  [Growing hair tables](../../graphics/render/hair.go) reserve four cell grids initially and grow to 16 as storage permits. `TestHairCrowd` read shadow density in all 1, 8 and 16 volumes on both GPUs. `TestHairVolumeCounts` and `TestHairIsLit` passed.

- [x] **G26 · Contact shading for GPU-animated skeletons**
  [Capsule playback](../../graphics/render/capsule_shadow.go) samples the same track for bound capsules without reading GPU joints. Both GPUs swapped left and right ambient values from 137/207 to 207/139 in `TestCapsulePlayback`. The packet stayed unchanged. `TestAddCapsules` and `TestVulkanPosePlaybackShadow` passed.

- [x] **G27 · Current cloth poses in portable ray tracing**
  [Portable ray streams](../../graphics/render/ray_stream.go) read the submitted GPU cloth draw buffer once per changed pose when portable rays need it. `TestClothPortablePose` traced heights 0, −0.0248 and −0.0816 m on both GPUs with matching vertex heights. GPU readback adds a synchronization point.

- [x] **G28 · Continuous collision detection for cloth**
  [Swept cloth contacts](../../graphics/render/cloth_solver.go) use conservative advancement in the processor and compute solvers. `TestClothSweptCollider` crossed 0.5 m in one step. Both GPUs and CPU moved the sheet 0.28 m for a sphere and capsule, 0.29 m for a rounded box. Rotation, slower draping, moving-body, draw and backend agreement tests passed. Particle self-collisions remain discrete.

## Atmosphere, smoke and clouds

- [x] **G29 · Mountain shadows in atmospheric haze**
  [Atmosphere veil](../../graphics/render/shaders/sky_air_veil.wgsl) integrates sun occlusion along opaque sight lines within the shadow cascades. The high-altitude path and translucent materials keep the precomputed veil. `TestSkyAirRidge` on both GPUs measured blue 78 → 69 → 78 and 78 with shadows disabled.

- [x] **G30 · Physical atmosphere with image-based lighting**
  [Air and environment](../../graphics/render/sky_air.go) preserve the baked lighting map when enabling atmospheric scattering. `TestSkyAirWithIBL` kept the cube and reduced red excess from 179 to 5 at distance on both GPUs. `TestSkyAirRefresh` checked changing light.

- [x] **G31 · Virtual shadow maps for fog beams**
  [Shared volume shadow lookup](../../graphics/render/shaders/volume_shadow.wgsl) samples regular and paged faces, including the face border. `TestShadowedFogBeams` measured the ninth beam at 100 → 0 → 100 across both modes on NVIDIA and Intel.

- [x] **G32 · Solid-object shadows from local lights inside smoke**
  [Volume lighting](../../graphics/render/shaders/plume_light.wgsl) evaluates the current view’s point and spot maps in the smoke grid. `TestVulkanVolumeLampShadow` measured green radiance 0.292 → 0 → 0.292 as a wall crossed the beam on both GPUs in both shadow modes. `TestVulkanVolumesLightEachOther` and `TestVulkanSmokeVolumes` passed.

- [x] **G33 · Depth slicing for GPU particle emitters inside volumes**
  [GPU emitter sort](../../graphics/render/shaders/effect_compute.wgsl) produces indirect draw ranges at nine boundaries across the visible volumes. The ordered pass interleaves them with up to eight smoke slabs. Devices without indirect first-instance keep whole emitters. `TestVulkanVolumeSparks` on both GPUs measured red excess 0.974 → 0.353 → 0.127 and checked a complete, non-overlapping partition of 256 particles. `TestVulkanComputeParity/GPUEmitters` and `/ParticleLighting` passed.

- [x] **G34 · Emissive fire lighting on solid surfaces**
  [Glowing volume lights](../../graphics/render/shaders/plume_light.wgsl) reduce 64 blocks of live emission to a coloured point light at the luminance centroid on the GPU, after authored lights. A GPU pass caches transmittance in eight radial intervals per direction. Both smoke cells and solid receivers test scene triangles. `TestVulkanFireVisibility` measured 0.577 on the lit floor, zero behind a moving wall, 0.00025 through smoke and 0.577 after moving the smoke away on both GPUs. `TestVulkanFireOnSolids` measured 0 → 0.144 → 0.577 → 0.091 → 0 on a matte floor while changing intensity, moving and extinguishing the source, with no packet lights. Both GPUs passed, including smoke and mirror regressions.

- [x] **G35 · Orthographic volumetric cloud rendering**
  [Cloud rays](../../graphics/render/shaders/cloud_draw.wgsl) use independent near-plane origins, a parallel direction, constant pixel footprint and matching reprojection. `TestCloudOrtho` measured red west/east 0.050/0.031, swapping to 0.032/0.050 after wind and 0.050/0.050 with a short far plane on both GPUs. The cold Intel pipeline timed out once and passed on a warm rerun. Perspective, moon, reflection and steady-camera checks passed.

## Water and particle liquids

- [x] **G36 · Offscreen reflections in rain puddles**
  [Puddle reflections](../../graphics/render/shaders/puddles.wgsl) use a lazy 512 × 256 planar capture of marked instances near WaterLevel where screen-space confidence falls. `TestVulkanPuddleOffscreen` lit 2,418 pixels on both GPUs, with the sign above the frame. Unmarking it restored identical bytes. The off, FXAA and TAA cases in `TestPuddleReflectionPixels` passed.

- [x] **G37 · Local lamp shadows in planar ocean reflections**
  [Water light lists](../../graphics/render/ocean_mirror.go) reuse the view’s allocated regular and virtual shadow faces by packet index. Lamps without a resident face remain unshadowed. `TestVulkanOceanLampShadows` read the reflected hull’s red sum at about 1,966, then 0 with a post in the way and 1,966 with shadows off, on both GPUs. `TestChannelReflection` and `TestVulkanOceanMirror` passed.

- [x] **G38 · Reflections that follow a sloping river**
  [Channel planes](../../graphics/render/ocean_mirror.go) fit the reaches at the lowest and highest cross sections. Both clipping and projection use their slopes. `TestRiverPlaneContact` checked pillar contact and submerged clipping at three elevations from three camera positions. `TestChannelReflection` checked the transition back to flat water on both GPUs. Winding rivers with more than two distinct slopes interpolate the two captures.

- [x] **G39 · Underwater cameras for particle liquids**
  [Immersion and exit](../../graphics/render/shaders/liquid_shade.wgsl) use near-plane particle density, integrated chord length, attenuation and the water-to-air index ratio. `TestVulkanUnderwaterCamera` measured wall red 1 → 0.056–0.061 → 0.434–0.439 above, inside and near the exit on NVIDIA and Intel. Multiple disconnected bodies along a sight line share one estimated exit.

- [x] **G40 · Nearby objects reflected on particle liquids**
  [Liquid reflections](../../graphics/render/shaders/liquid_shade.wgsl) march against the saved scene, then query the [world-space hierarchy](../../graphics/render/world_trace.go) before falling back to the environment. `TestVulkanLiquidReflection` tracked 69 left / 0 right then 0 left / 66 right red pixels on both GPUs. `TestVulkanLiquidOffscreen` measured 0 red pixels without water, then 43 left and 44 right for a moving panel above the frustum. The auxiliary hierarchy currently accepts up to 16,384 opaque rigid triangles.

  [Reflected flames](../../graphics/render/docs/liquids.md#reflected-flames) use the volume integrator instead of a specular highlight at the emission centroid. In `TestVulkanLiquidFireReflection` both GPUs measured 32 / 0 / 42 bright red pixels in the left, centre and right strips. Occluding one emitter gave 0 / 0 / 42. Removing the volume restored 0 / 0 / 0.

- [x] **G41 · Shadows cast by particle liquids**
  [Particle light map](../../graphics/render/shaders/liquid_spheres.wgsl) captures thickness and its first depth moment in sun space. The shader estimates the direct share of lit scene colour. `TestVulkanLiquidShadow` measured red about 0.99 → 0.37 → 1.52 on the floor for a thin, deep and moved column. Both GPUs passed. Separate streams along the light ray share an interval.

- [x] **G42 · Thin liquid sheets without visible particle outlines**
  [Thin sheet filtering](../../graphics/render/shaders/liquid_shade.wgsl) uses the chord-weighted centre and filters over a projected particle spacing. `TestVulkanLiquidSheet` at 40 / 65 mm reduced spatial red deviation from 0.0242 / 0.0402 to 0.0068 / 0.0064 on NVIDIA, with 0.0068 / 0.0063 on Intel. `TestVulkanLiquidDrawn` and `TestVulkanLiquidInMirror` passed.

## Transparency, mirrors and portals

- [x] **G43 · Depth-ordered transparency at intersections**
  [Per-pixel sheet resolve](../../graphics/render/shaders/pane_resolve.wgsl) sorts the front sample of up to six mesh instances before compositing. `TestVulkanCrossingSheets` verified 0.750 / 0.1875 and the reverse across the intersection, unchanged under packet reversal, with AA off and 4× MSAA on both GPUs. Particle mixtures retain optical accumulation.

- [x] **G44 · Depth of field for transparent layers**
  [Pane depth of field](../../graphics/render/pane_resolve.go) resolves a bounded stack after opaque defocus using each pane’s depth and iris. `TestVulkanPaneFocus` on both GPUs shifted the front red edge 0.750 → 0.215 and rear blue 0.386 → 0.562. `TestVulkanSheetSmoke` checked the mixed fallback.

- [x] **G45 · Separate motion history for five or more transparent layers**
  [Six transparent histories](../../graphics/render/temporal_layers.go) merge and recompose three pairs in one pass. `TestTemporalSixMovingPanes` read independent motion, depth and owner IDs over three frames. The full `TestTemporalTransparent*` suite passed on both GPUs, including mixed particles and a return to zero layers. Additional draws share the rear group.

- [x] **G46 · Ray and bounce-light transport through portals**
  [Portal traversal](../../graphics/render/shaders/ray_openings.wgsl) intersects up to 16 one-sided rectangular or elliptical openings. Reflections, pixel GI, paths and reference rays can cross four openings per segment with tint. Straight shadow queries and photon emission retain local geometry. `TestVulkanPortalTransport` measured red 0 → 3.996 in a reflection, 0 → 1.990 on diffuse material and 2.0 offline on both GPUs. `TestReferenceAdaptive` and `TestPixelGIMetal` passed.

- [x] **G47 · Distance-dependent blur in rough mirrors**
  [Mirror resolve](../../graphics/render/shaders/portal.wgsl) reconstructs the subject behind an oblique clip plane and scales the blur footprint by the reflected distance fraction. `TestVulkanRoughMirrorDistance` measured near/far edge slopes 0.249 / 0.113 at matched projected sizes on both GPUs. Plain and fogged `TestMirrorShowsTwin` passed.

- [x] **G48 · Motion reprojection within mirror views**
  [Motion within mirrors](../../graphics/render/portals.go) projects static subjects at reflected depth and maps tracked solid velocities out of a first-level cropped mirror into root NDC. `TestVulkanReflectedMotion` read +0.0314 from a camera pan and −0.0314 from the object on both GPUs. Animated mirror transforms, distorted normals and nested images are approximate.

- [x] **G49 · Ray-traced reflections of smoke and sparse volumes**
  [Sparse smoke in reflections](../../graphics/render/ray_volume.go) integrates overlapping media before the first glossy hit. `TestVulkanVolumeTransport` measured 3.197 → 1.175 → 0.432 with identical swapped-order results on RTX and Intel, including native RTX traversal. `TestVulkanVolumeInMirror`, `TestHybridReflectionPixels`, `TestReflectedLightPixels`, `TestVulkanPortalTransport` and `TestVulkanFireOnSolids` passed on both GPUs.

## Large scenes, foliage and streaming

- [x] **G50 · Smooth transitions between impostor views**
  [Interpolated views](../../graphics/render/shaders/impostor.wgsl) project the view grid into four atlas cells and rotate normals into a common basis. `TestImpostorViewBoundary` measured minimum silhouette overlap 0.9968 (NVIDIA) and 0.9965 (Intel) across seven former transitions. `TestImpostorMatchesMesh` passed all nine angles and transforms. Pipeline variants compiled for SPIR-V and DXIL.

- [x] **G51 · Depth-aware impostor intersections**
  [BakeImpostor](../../graphics/render/impostor.go) packs signed relief into normal alpha. Depth, colour, shadow, picking and motion share an 8 × 8 subdivided grid. `TestImpostorIntersection` measured 0, 54, 120 visible pole pixels versus 0, 52, 120 for the original geometry on both GPUs. `TestImpostorShadow`, `TestImpostorPasses` and `TestImpostorCell` passed.

- [x] **G52 · Wind animation for distant foliage impostors**
  [Baked wind settings](../../graphics/render/docs/impostors.md) drive the same scene wind and prior wind field as the source. `TestImpostorWind` measured 10.44 px displacement on the mesh at 2 s and 10.45 px (NVIDIA) or 10.48 px (Intel) on the grid. Each of three phases agreed within 0.2 px. Per-part wind is approximated by the strongest bend of each kind.

- [x] **G53 · Persistent terrain tracks across streamed cells**
  [Optional archive](../../graphics/render/trail_cache.go) exchanges loaded and evicted 16 × 16 blocks directly on the GPU. Wind and fill accumulate offscreen. `TestTrailStreaming` visited 0, 80 km and −100 km with rebasing on both GPUs. Restored depths −0.06611 and −0.02887 m matched accumulated weather within 0.1 mm. Reset removed both. Existing `TestTrail*` checks passed with the cache disabled.

- [x] **G54 · Height-aware grass interaction**
  [Grass contact heights](../../graphics/render/grass.go) are interpolated along each swept path. The grass shader masks each spring by the contact band before interpolation and tracks previous heights for motion. One spring layer is stored per cell. `TestGrassBridge` on both GPUs measured a blade centre of 63.50 px at rest and under a 5 m bridge and 68.55 px on contact. The existing grass frame rate, recovery, rebasing, shadow and velocity tests passed.

- [x] **G55 · Per-fragment virtual texture mip selection**
  [Per-fragment virtual texture filtering](../../graphics/render/resources/virtualtexture/tiles.wgsl) derives a footprint from unwrapped UVs, samples two resident levels and blends their colour and material detail. Scene streaming requests ancestors with `UpdatePyramid`. `TestVirtualRoad` on both GPUs resolved red, red/green, green, blue over one quad. `TestReflectedLightPixels`, the virtualtexture and scenerender CPU suites and SPIR-V/DXIL variants passed.

- [x] **G56 · Material-table batching for animated characters**
  [Animated material tables](../../graphics/render/material_table.go) retain the skin palette and morph offsets in each instance. `TestMaterialTableCrowd` rendered 18 different materials in 3 draws, with 15 joins and byte-identical images to separate draws in both poses. `TestMaterialTablePicture` and `TestMaterialTableSource` also passed on both GPUs.

## GPU features, presentation and Studio

- [x] **G57 · Native hardware ray queries outside Vulkan**
  [Native queries](../../graphics/render/backend/wgpu/rays.go) on capable DX12 and Metal devices use the GPU and shader modules pinned in `go.mod`. `TestNativeRayTargets` compiled hardware traversal for five renderer programs to MSL 3.2 and validated SM 6.5 DXIL bitcode. Tagged render tests cross-built for Windows AMD64 and Darwin ARM64. Metal instance, GPU device, DXIL and MSL unit checks passed. Actual DX12 and Metal execution and image comparison remain pending.

- [x] **G58 · Gaze-driven foveated shading**
  [Gaze protection](../../graphics/render/shaders/shading_rate.wgsl) keeps tiles on the gaze path at full rate, with a gradual content-aware falloff. `TestVulkanGaze` read back the RTX rate map. Coarse tiles in the left region changed 0 → 0 → 4 and the right 3 → 0 → 0 with no gap during the sweep. `TestVulkanAdaptiveShading` passed all three modes. The Intel device lacks the feature and skipped the GPU checks.

- [x] **G59 · HDR support in the FSR 3 provider**
  [FSR 3 display output](../../graphics/render/docs/animated-motion.md) carries peak-relative values through perceptual processing. HDR midpoints return the same scRGB or PQ format as the view. `TestFidelityFXHDR` on offscreen Vulkan attachments measured 198.2, 580.6 and 799.0 nits at both endpoints and midpoints with a 120.5 nit HUD. Native FSR 3 optical flow ran on NVIDIA. Intel ran native upscaling and engine interpolation. `TestFidelityFXNative`, `TestPlatformDelivery` and `TestTemporalAdapterOutput` passed. These tests did not exercise a physical HDR display.

- [x] **G60 · Automatic pacing of generated frames**
  [FramePacer.Present](../../graphics/render/pacing.go) schedules ready temporal views on the render thread. Each output invokes the application's HUD and presentation callback. `TestVulkanFramePacing` on RTX and Intel used GPU textures with a deterministic clock. A 10 ms interval, 26 ms stall and camera cut produced callbacks at 0, 10, 20, 30, 40, 66, 76, 86 and 96 ms with no duplicate midpoint. `TestDisplayWaitCancelled` passed. Physical swap timing remains display-dependent.

- [x] **G61 · GPU timings for acceleration-structure builds**
  [Capture timing](../../graphics/render/profile.go) uses `CreateRaySceneTimed` in the pinned GPU module. Without the driver extension the normal passes still profile. `TestNativeRayBuildTimings` on RTX timed the initial BLAS at 222.208 µs, its animated refit at 68.608 µs, and both TLAS builds at 48.128 and 31.744 µs in one run. The third, unchanged frame only recorded normal passes. Driver ray-scene and timestamp tests, wgpu short tests and `TestNativeRayShadowPixels` passed.

- [x] **G62 · Selection outlines for custom vertex deformation**
  [RegisterVertexMaterial](../../graphics/render/vertex_material.go) shares a WGSL deformation with visibility passes. `TestOutlineDeformedBanner` on RTX and Intel reproduced a CPU-deformed mesh with 246 ring pixels and zero ID or ring mismatches. [Usage and raster limits](../../graphics/render/docs/outlines-and-debug-lines.md).

- [x] **G63 · Texture transforms in Studio’s character preview**
  [Studio atlas coordinates](../../authoring/editor/studio/character_mesh_texture.go) use the same KHR_texture_transform parser and math as the importer. `TestMeshTextureTransform` checks selection of UV1, 90-degree rotation, non-uniform scaling and offset in the submitted GPU vertex data and software texels. It also covers detail maps without a base map. Studio mesh texture and asset GLTF tests passed. No interactive session was required.

## Cinema, color and compositing

- [x] **G64 · Independent focus and iris animation in film tracks**
  [Focus and Aperture](../../graphics/render/media/film/sequence.go) interpolate independently of Aim and Focal. `TestFocusAndAperture` checks the stationary camera, rack focus, f-stop gain, cuts and invalid keys.

- [x] **G65 · Rolling-shutter exposure**
  [Rolling shutter](../../graphics/render/media/film/batch.go) samples the scene per row or band. `TestReadout` verifies timing. In `TestVulkanBatch` the silhouette skew during a lateral pan was 0 pixels globally, −7 scanning down and +7 scanning up on both GPUs.

- [x] **G66 · Camera-log color grading before tone mapping**
  [Log C3 scene table](../../graphics/render/docs/camera-looks.md) before tone mapping. `TestCameraLogGrade` matched the CPU within 0.625 nit on both GPUs through 998.75 nits. The 18% grey read 117.42 nits on both. `TestColorTablesHDR`, `TestColorTablesImage` and short gfx contract, bake and Studio tests passed.

- [x] **G67 · HDR-preserving photo-mode captures**
  [Photo mode HDR](../../graphics/render/docs/photo-mode.md) saves tagged PQ PNGs from retained HDR10 and scRGB views on the existing file worker. `TestPhotoModeHDR` decoded both file variants on NVIDIA and Intel at 198.2, 580.6 and 799.0 nits. `TestHighEndPixels` preserved every packed code. The photo package, SDR photo-mode and retained view tests passed.

- [x] **G68 · Per-light-group EXR passes**
  [Named light groups](../../graphics/render/media/film/README.md#light-groups-and-mattes) track celestial and local lighting at each bounce. `TestVulkanFilmLayers` re-read ZIP EXRs with three independent coloured lights, two passes and four shutter samples on both GPUs. Maximum error after recombining all four layers against raw RGB was zero.

- [x] **G69 · Coverage-weighted object and material mattes**
  [Cryptomatte](../../graphics/render/media/film/layers.go) ranks object and material coverage separately after adaptive sampling and shutter integration. `TestCryptomatte` checks published UTF-8 hashes, manifest, aggregation and ranking. `TestVulkanFilmLayers` found 2,151 pixels shared by two moving silhouettes on both GPUs with the expected identifiers and material weights. Checked channels programmatically. External compositor UI untested.

- [x] **G70 · Lossless compression for production EXR sequences**
  [OpenEXR ZIP](../../graphics/render/media/film/exr.go) writes 16-line blocks. `TestEXRZIP` checks every FLOAT and UINT bit, short final blocks, uncompressed fallback and receipt. In `TestVulkanBatch` a 64×48 temporal frame shrank from 382,679 bytes to 57,359 on the RTX and 57,025 on Intel with identical channels and deterministic repairs. FFmpeg decoded matching float RGB for an independent 131×47 fixture.

## Reproducing the updated demos

Use a new output directory. The prism comparison uses a single capture for both halves. The separate raw PNG contains one copy of the unfiltered capture. The two water views share the simulation time. The right view adds shadow casters and blue lights above the frustum.

```sh
export GOD3_GFX_BACKEND=vulkan
mkdir -p pictures
go run -tags trogon_rayquery ./examples/render/prism -demo -width 960 -samples 256 -photons 8192 -abbe 11 -raw pictures/raw.png -out pictures/comparison.png
go run -tags trogon_rayquery ./examples/render/water -scene afterglow -out pictures
go run -tags trogon_rayquery ./examples/render/splats -pack pictures/trefoil.ply -yaw 16 -width 1024 -height 820 -out pictures/packed.png
go run -tags trogon_rayquery ./examples/render/splats -resident=false -in pictures/trefoil.ply -yaw 16 -width 1024 -height 820 -out pictures/expanded.png
```

On the RTX 3070 Ti, the 46,080-splat trefoil occupied 1,165,080 bytes of packed GPU data and 184,320 bytes of sorted indices. The two images at 16° yaw differed by 0.0036% normalized RMS. A 320×256 prism run with 64 paths per pixel and 2,048 photons matched the left half of the comparison exactly.

`water -scene afterglow` captures two 2560×1440 views separated by 16 pixels. The [animated demo](../../graphics/render/docs/liquids.md#animated-afterglow) runs a 128³ fuel and heat simulation. `TestVulkanBrazierMotion` checks for changes in the flame and reflection with a stationary camera and pool, excluding the embers and coal light. For the frozen `-compare-reflections` benchmark, `TestBrazier` validated 3,966 occupied bricks out of 18,432, with 11,638,584 bytes of packed grid data. Adjacent bricks agree at every shared sample. The finer reflected march applies to emissive volumes in water. Other volume intervals retain their 48-step cap.

## Reflection, noise and smoke follow-up

The following checks extend the seven fixes above. Reproduce the rendered comparisons with the same camera and simulation tick.

```sh
export GOD3_GFX_BACKEND=vulkan
go run -tags trogon_rayquery ./examples/render/water -compare-reflections -reflection-samples 1 -out pictures/control
go run -tags trogon_rayquery ./examples/render/water -compare-reflections -reflection-samples 8 -out pictures/eight
go run -tags trogon_rayquery ./examples/render/water -scene afterglow -reflection-samples 8 -multiple-scattering -out pictures/scatter
go test -count=1 -v -tags trogon_framegen,trogon_rayquery ./graphics/render \
  -run '^Test(VulkanLiquidFire.*|VulkanVolumeMultipleScattering|ReferencePreviewSparsePhotons|ReferenceCausticSecondaryNoise)$'
```

**[Reflected fire](../../graphics/render/docs/liquids.md#reflected-flames).** A luminous strip moved by one projected pixel over 16 frames. On the RTX 3070 Ti, the standard deviation of reflected red excess fell from 0.643 at one ray to 0.146 at four and 0.080 at eight. Mean red excess rose from 0.516 to 0.543 and 0.562. The UHD 770 gave 0.643, 0.147 and 0.080 for the same deviation. Both GPUs kept the two flames separate and hid only the occluded flame at all three settings. Before live combustion, median 1080p GPU frame time for the right-hand Afterglow view on the RTX was 11.58, 23.38 and 35.51 ms respectively with default smoke lighting. The renderer defaults to one ray. Afterglow now defaults to [adaptive sampling](rendering-progress.md).

The still comparison reuses the same particle state and disables temporal anti-aliasing. The one-ray control had zero differing pixels across the 2560×1440 views on the RTX. Separate simulation runs can vary. The targeted suite passed 27 top-level tests on the RTX and 26 on the UHD 770, which skipped asynchronous liquids because there was no second compute queue. The target checks covered 447 shader entry points, including DXIL shader models 6.0 and 6.5.

**[Sparse caustics](../../graphics/render/docs/caustics.md#comparing-low-photon-counts).** The final unit-spacing pass reuses the coarse pass buffers. A synthetic painted edge test checks residual error, RGB energy and leakage. Against a 131,072-photon reference the RTX filtered/raw RMS ratios changed as follows. Each cell compares the previous filter to the revised filter with seed 71.

| Photons | Direct | Through glass | In a mirror |
| ---: | ---: | ---: | ---: |
| 512 | 0.1025 → 0.1008 | 0.1236 → 0.1178 | 0.2518 → 0.2400 |
| 2,048 | 0.2642 → 0.2564 | 0.2342 → 0.2270 | 0.2140 → 0.2132 |
| 8,192 | 0.3807 → 0.3361 | 0.3896 → 0.3441 | 0.2578 → 0.2266 |

The initial unit-spacing pass gave 0.1042 on the direct 512-photon case. The narrower footprint and gradient limit brought this down to 0.1008. On both GPUs all nine cases left the raw beauty pixels unchanged and kept total red energy within 0.01%. The measured region is the 14×16 centre of the 128×128 test scene.

**[Second scatter in smoke](../../graphics/render/docs/volumes.md#scattering-across-smoke-volumes).** On both GPUs a lamp outside the centre ray's range contributed 0.08112 green excess through scattering, 0.02028 with half green albedo, zero behind a moving wall and 0.08112 when clear. Turning off the lamp removed the signal. With a separate emissive volume, halving albedo changed the result from 0.09656 to 0.03171. The default approximation gave 0.10620 and 0.05310. Only fire and local lamps receive the optional extra event, along six grid directions inside each volume.

## Local qualification results

For the seven follow-up fixes, the untagged short software run covered 961 top-level tests after excluding the two shader target enumerations. The first invocation timed out at ten minutes. Running the remaining 140 separately gave a combined 710 passes, 251 skips and no failures. The shader target tests ran separately on 24 selected variants covering 53 entry points per target, including DXIL shader models 6.0 and 6.5. The short tests in render subpackages, film and the graphics contracts passed.

The selected Vulkan suite passed 37 tests on the RTX 3070 Ti and 36 on the UHD 770. The UHD 770 skipped `TestVulkanLiquidAsync` because it lacked a second queue. The NGX guide readbacks on the RTX are separate from these counts. The mixed-stride splat check passed on both devices.

The earlier 82-item Linux render binary listed 979 top-level tests with `trogon_framegen,trogon_rayquery`. Across the software suite, shader checks, selected physical GPU cases and targeted reruns, 732 passed and 247 skipped in this selection. No test was left failing after reruns. A top-level pass can include skipped hardware subtests. The device-specific observations above report which paths actually ran. Film, asset, window, editor and companion-module checks are separate from this count.

The initial all-in-one run reached Go's ten-minute timeout. The subsequent split run used a 35-minute limit, with shader targets and the physical timestamp capture checked separately. An extra allocation in the presentation path was removed and all 14 affected allocation tests passed again. The broad run still contained the old fog and fiber shader name `patch`. Renaming it to `emitting_area` cleared `TestShaderNamesInBrowsers` on the rebuilt binary. All shader targets and the area-light fog and strand GPU checks passed again.

## Hardware validation

Record real device results separately from compile checks and command recording.

- [ ] NVIDIA hardware with DLSS Frame Generation support. Check a generated image, pacing, cuts, recovery, HDR and resize.
- [ ] Windows with DirectX 12, XeSS-FG and XeLL. Check actual interpolation status and UI composition. Test XeSS-SR separately on Vulkan.
- [ ] Apple hardware with Metal and MetalFX
- [ ] Sustained physical HDR10 display output
