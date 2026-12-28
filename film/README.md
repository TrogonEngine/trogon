# Film sequences

Use this SDK package to drive an offscreen perspective or orthographic camera and render linear EXR files. Start with a populated frame packet, one view, a fixed scene revision and full-resolution scene targets. The renderer needs a Vulkan, DX12 or Metal device with compute and storage buffer readback. For reference work choose `render.AAOff` so the ray samples control their own pixel jitter. Prewarm the materials and built-ins before starting the job.

```go
shot := film.Sequence{
    FPS: 24,
    Lens: render.StandardCamera(),
    Tracks: []film.Track{
        {Kind: film.Camera, Keys: []film.Key{
            {Frame: 0, Value: mgl32.Vec4{0, 1, 5}},
            {Frame: 48, Value: mgl32.Vec4{2, 1, 4}},
            {Frame: 49, Value: mgl32.Vec4{-2, 2, 3}, Cut: true},
        }},
        {Kind: film.Aim, Keys: []film.Key{
            {Frame: 0, Value: mgl32.Vec4{0, 1, 0}},
        }},
    },
}
return shot.Run(ctx, renderer, packet, outputDir, film.Job{
    SceneKey: sceneDigest, First: 0, Last: 72,
    Warmup: 2, Subframes: 4, Samples: 8, Bounces: 3, Seed: 71,
})
```

Enable `Job.Spectral` for 16-band wavelength sampling. Use a multiple of 16 samples per pass, such as 64. Enable `Job.ThinLens` to trace rays through the camera iris. The depth, normal, motion and object channels continue to use the centre ray. Both options participate in resume checks.

For a closed glass mesh, set `AlphaBlend`, a positive `GlassIOR`, and `MaterialOptics.SolidGlass`. Set `MaterialOptics.AbbeNumber` to enable dispersion in spectral jobs. Zero keeps the index constant. Allow at least three bounces to see an emitter through both faces. The beauty channels include refracted light. Depth, normal, motion and ID describe the first opaque or masked surface. A separate optional set of EXR channels describes the nearest glass
interface on the centre ray. Use `Glass.ID`, `Glass.Z`, `Glass.N.X/Y/Z` and
`Glass.Motion.X/Y` for its identity, depth, normal and motion. The glass ID
is zero elsewhere. Physical and thin lenses require perspective projection.
Update `SceneKey` when editing material optics.

Set `job.Caustics = render.ReferenceCaustics{Photons: 1 << 18, Radius: .05}` to gather [focused light](../render/docs/caustics.md#offline-captures) in the indirect and beauty channels. Each pass builds its own photon map using its sample seed. Both settings participate in resume checks.

## Reducing noise

Set `Job.Adaptive` or `render.ReferenceSettings.Adaptive` to a relative RGB error target such as `0.03`. The range is 0 to 1 and zero keeps a fixed budget. Use `-adaptive .03` in `render/cmd/prism` to report average work. The estimator measures a pilot of 6–16 RGB paths or complete spectra, then sets a production budget with a minimum of four observations and at least one quarter of the cap. The pilot keeps a fixed weight. The target is an estimate and can miss rare bright paths. Fewer than twelve observations and glass pixels with split Fresnel paths use the full budget. Adaptive EXRs include the UINT channel `Samples` summed over all passes and shutter times.

Enable `Job.TemporalDenoise` to combine indirect light with the preceding frame after shutter integration. This can be used with or without spatial filtering. Reprojection uses the first shutter sample, so large motion blur or fast reflections can limit reuse. History is rejected across cuts, mismatched surfaces and disocclusions. The filter keeps direct light, emission and the original raw channels. Repairing a frame can retrace its immediate predecessor once. No previously published frame needs to be rewritten.

Set `DenoisePasses` to 1 for a filtered EXR at the existing path and photon budget. Each shutter sample needs at least two RGB paths or 32 spectral paths to measure variation. The default of zero renders one unfiltered pass.

For glass highlights, try at least 8 RGB paths or 128 spectral paths per pass. At that budget the [glass sampler](../render/docs/high-end-rendering.md#glass-and-dispersion) divides paths between reflection and transmission. This also applies to unfiltered captures. When resuming a sequence made with a different sampler, start a fresh job directory to keep the frames consistent.

For a single pass with a photon map, the renderer filters [caustics](../render/docs/caustics.md#offline-captures) separately from other indirect light, including light seen through glass and polished mirrors. The EXR keeps the original `Indirect` pass and the unfiltered `Raw` layer.

For an estimate across independent photon maps, use 2–64 passes. To give a moving shot 512 paths per pixel, try this job.

```go
job := film.Job{
    SceneKey: sceneDigest, First: 0, Last: 72, Seed: 71,
    Spectral: true, Subframes: 2, DenoisePasses: 4, Samples: 64, Bounces: 6,
}
```

At each of the two shutter times, the camera and scene stay fixed for four independent passes of 64 paths. The filter measures how much indirect light varies between passes and smooths noisy areas. The renderer then averages the two filtered images for motion blur. Direct light and emission stay unfiltered. Fine indirect detail can soften. Increase the sample count for cleaner reflections and shadows.

Both the sample count and photon budget apply to each pass. Changing the pass count requires a separate job directory. To keep a fixed path budget when enabling denoising, divide `Samples` by the pass count and round up to a multiple of 16 for spectral shots.

## Tracks and playback

For a rolling shutter, set `Job.Readout` to the signed sensor readout time in seconds, up to one frame. A positive value scans down and a negative value scans up. Zero keeps a global shutter. At 24 fps, `Readout: 1.0/48` spreads the row start times over half a frame. The camera, objects and lights are sampled at each band's centre time plus the shutter sample offset. Long exposures can extend into the next frame. Audio follows the frame clock.

The default rolling shutter renders one pose per row, including a raster pass and any photon map. Set `BandRows: 16` for a faster approximation. Wide bands can make motion look stepped. The spatial filter reads extra neighbouring rows to avoid cutting off its kernel.

Call `shot.Sample(packet, 12.5)` to seek directly to a fractional output frame. Each seek starts from the same packet. Keys have increasing nonnegative integer frame numbers. Values interpolate linearly, hold before a cut and hold after the final key. Camera cuts reset history. A camera aim also sets focus. A character animation system can provide the base pose.

| Kind | Target | Key value |
| --- | --- | --- |
| Camera, Aim | 0 | World XYZ |
| Focal | 0 | Lens length in mm in X |
| Focus | 0 | Focus distance in metres in X, overriding aim from the first key |
| Aperture | 0 | Positive f-number in X, also controls exposure gain |
| Actor | Instance index | Translation XYZ |
| Joint | Index in `FramePacket.Joints` | Mesh-local translation XYZ, preserving rotation and scale |
| Morph | Morph index | Weight in X |
| Tint | Instance index | RGBA multiplier |
| Lamp | Light index | XYZ and intensity |
| FX | GPU emitter index | XYZ and opacity, inactive before the first key |
| Sound | Mixer channel 0–255 | Gain in X, clip identifier in Name |

Sound cues carry the asset name, gain and seek offset in seconds. Route them to the game mixer during playback. Batch receipts store cues for the first shutter sample. Audio mixing and video encoding are separate steps.

## Resuming work

Use a dedicated directory for each job. Change `SceneKey` when any scene input or rendering configuration changes. The inclusive frame range, dimensions, tracks, camera and job settings form part of each receipt. After cancellation or interruption rerun the same job. It checks each EXR digest, repairs missing or damaged frames and leaves intact frames in place. A different job or an untracked file at the same path causes an error.

## Small bright sources

Set `job.Sources = render.ReferenceSources{Emissive: true, Sky: true}` for the radiometric reference. The same fields are available on `render.ReferenceSettings`. Emissive samples select triangles by estimated world area and emitted luminance. The shader fetches the current pose when sampling and computing the complementary hit density. GPU-only deformation uses rest area for selection and live area for the density. Sky samples use the solid-angle-weighted luminance of the full-resolution IBL cube. The shader combines those proposals with cosine-weighted diffuse directions and balances overlapping hits. The number of rays per path stays bounded by the same bounce limit. Procedural skies still contribute through surface sampling.

These settings target scenes dominated by small bright sources. Leave an option off when little light comes from that source. Allocating more directions to a dim emitter can increase variance elsewhere. Both the guided and unguided reference use the IBL radiance map when present. The raster-matching `Scene` integrator uses its own GGX sampler and rejects these options.

## Physical lens

Set `job.Lens = render.Doublet()` for an air-spaced pair of positive elements, or supply 2–24 `render.LensSurface` records. Leave `ThinLens` off. List interfaces from sensor to scene, starting after the rear aperture stop. Distances, signed curvature radii and clear radii are millimetres. Give the refractive index and optional Abbe number after each interface. The last interface exits to air. The last vertex sits at the camera origin. Positive curvature locates the sphere centre towards the scene. A zero radius denotes a plane.

The solver adjusts the sensor position for focus and fits the film gate to the view's paraxial framing. The f-stop sets the rear stop radius using the prescription's effective focal length. Rays crossing the glass undergo refraction, Fresnel transmission, cosine-fourth falloff and mechanical clipping. Spectral mode also models dispersion. Exposure is relative to the sampled pupil area. Internal ghost reflections, lens coatings and diffraction are excluded. Centre guides stay pinhole sharp. Increase samples for partially clipped pupils.

## Light groups and mattes

```go
job.LightGroups = []render.ReferenceLightGroup{
    {Name: "Key", Lights: []int{0}},
    {Name: "Fill", Lights: []int{1, 2}},
    {Name: "Rim", Sun: true},
}
job.Mattes = true
```

Assign any packet light by zero-based index, the sun or the moon to at most one group. Use up to 32 groups with unique names starting with a letter and containing up to 22 ASCII letters, digits or underscores. `Other` is reserved. The `Light.Key`, `Light.Fill` and `Light.Rim` layers include the source's explicitly sampled contribution at every bounce. `Light.Other` carries unassigned lighting, image-based lighting, emission, volume scattering, photon gathers and any spectral clipping correction. Sum all the light layers in linear space to recover the unfiltered image. A spectral layer can be signed. Use `Raw` for comparison when the main image is denoised.

`Mattes` exports [Cryptomatte](https://raw.githubusercontent.com/Psyop/Cryptomatte/master/specification/cryptomatte_specification.pdf) object and material layers with embedded manifests. Select the `CryptoObject` or `CryptoMaterial` layer in the compositor. Each retains the four strongest identities per pixel across lens, anti-aliasing and shutter samples. Coverage uses the first accepted camera hit, including the near surface of glass. Misses leave background uncovered. Objects use the entity UUID, then motion ID, then one-based packet index. Materials use the packet material handle. Keep handles and fallback indices stable across a sequence. Memory for primary hits on the GPU grows by four bytes per sample per pixel of the current strip. CPU storage retains distinct hits until export.

## Reading the image

Set `Job.CompressEXR` for lossless ZIP compression or call `film.EXRZIP` on a fresh seekable output. The writer uses [OpenEXR scanline blocks](https://openexr.com/en/latest/OpenEXRFileLayout.html) and fills in the offsets after compressing the image. Receipts hash the complete file. Compression preserves all float bits, integer IDs and sample counts.

The default EXR uses uncompressed scanlines and 27 channels. Linear RGB sums Direct, Indirect and Emission. With denoising enabled, the main RGB channels hold the filtered image. Three extra channels, `Raw.R`, `Raw.G` and `Raw.B`, hold the original sum. Both images are scene-linear and use exactly the same samples.

Raster holds the pre-tone-map real-time scene, including raster-only effects. Additional passes are Albedo, Roughness, Sun visibility, view depth Z in metres, world normal N, Motion and integer ID. ID zero is background. Other IDs are packet instance indices plus one. Motion points to the previous frame in pixels, with positive Y down. Give each moving part a stable, unique `MotionID`. The motion pass projects the hit on the previous frame’s triangle using its morph weights, joint palette and model transform. Cuts and unmatched parts have zero motion.

Lighting and Raster are averaged over the shutter interval. Geometric passes use the first subframe. The GPU integrator uses the scene's ray geometry and coverage tests, diffuse sampling and approximate glossy metal bounces. Transparent layers, particles and full raster shading can differ from the reference. Sampling is bounded to 1–1,024 samples, 1–12 bounces and 1–256 subframes. The [example test](sequence_test.go) renders a three-frame job and proves that a damaged frame is reproducible.

Set `GOD3_GFX_BACKEND` to `vulkan`, `dx12` or `metal` and run the matching batch test on the target machine. Native ray queries are optional on Vulkan with `-tags trogon_rayquery`.

```sh
GOD3_GFX_BACKEND=vulkan go test -count=1 -v -run '^Test(Scrub|VulkanBatch)$' ./film
GOD3_GFX_BACKEND=metal go test -count=1 -v -run '^Test(Scrub|MetalBatch)$' ./film
```

```powershell
$env:GOD3_GFX_BACKEND = "dx12"
go test -count=1 -v -run '^Test(Scrub|DX12Batch)$' ./film
```
