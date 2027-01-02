# Film sequences

Use this SDK package to drive an offscreen perspective or panoramic camera and render linear EXR files. Start with a populated frame packet, one view, a fixed scene revision and full-resolution scene targets. The renderer needs a Vulkan, DX12 or Metal device with compute and storage buffer readback. For reference work choose `render.AAOff` so the ray samples control their own pixel jitter. Prewarm the materials and built-ins before starting the job.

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

Enable `Job.Spectral` for 16-band wavelength sampling. Use a multiple of 16 samples per pass, such as 64. Enable `Job.ThinLens` to trace rays through the camera iris. The depth, normal, motion and object channels continue to use the centre ray. Both options participate in resume checks. Single spectral captures can hold negative light. A frame averages it over all passes and shutter samples and only then removes what is still negative.

For a closed glass mesh, set `AlphaBlend`, a positive `GlassIOR`, and `MaterialOptics.SolidGlass`. Set `MaterialOptics.AbbeNumber` to enable dispersion in spectral jobs. Zero keeps the index constant. Allow at least three bounces to see an emitter through both faces. The beauty channels include refracted light. Depth, normal, motion and ID describe the first opaque or masked surface. Update `SceneKey` when editing material optics.

Set `job.Caustics = render.ReferenceCaustics{Photons: 1 << 18, Radius: .05}` to gather [focused light](../../docs/caustics.md#offline-captures) in the indirect and beauty channels. Each pass builds its own photon map using its sample seed. Both settings participate in resume checks.

## Spectral lights and metals

Set `Job.Spectral` and add `gfx.Spectrum` values to `FramePacket.LightSpectra`. Each spectrum contains 16 linear samples from 400 to 700 nm in 20 nm steps. The `Spectrum` field on each light, sun or moon and `Environment.SkySpectrum` select a one-based index. Zero keeps the standard RGB spectrum. Use white RGB to apply an authored spectrum directly. Otherwise the curve multiplies the RGB response. Local lights retain their assignments when shadow selection changes their order. Surface paths, analytic lights visible to the camera, diffuse connections and spectral photon launches use these values. Volume lighting remains RGB.

`Job.AdaptiveWavelengths` redistributes each 16-path batch toward emission peaks and steep changes in material curves. One quarter of the proposal is uniform. The inverse density is applied to lighting and masks. This can reduce noise from narrow bands and can increase error on smooth spectra. Photon launches still cover the original observer bands.

For metals, pass a table of `gfx.OpticalSample` values ordered by wavelength to `gfx.NewConductorSpectrum`. Assign the result to `MaterialOptics.Conductor` and set metallic to one. The table must cover the whole wavelength grid. Baked materials store the resampled real index and nonnegative extinction coefficient as `optics.conductor.n` and `optics.conductor.k`. The radiometric spectral reference evaluates complex Fresnel at the view angle. The GGX scene and photon paths use the wavelength-dependent normal reflectance with their usual angular approximation. The test tables come from [Johnson and Christy for copper](https://refractiveindex.info/?shelf=main&book=Cu&page=Johnson) and [Rakić for aluminium](https://refractiveindex.info/?shelf=main&book=Al&page=Rakic).

## Polarized glass

Enable `Job.Polarized` to propagate normalized Stokes weights through dielectric interfaces. Use `job.Polarizer = &angle` for an ideal linear analyzer, where angle is a float32 in radians measured from camera right toward camera up. This also enables polarized transport. A linear analyzer halves unpolarized intensity. Two orthogonal captures sum to the unfiltered intensity. The settings are also available on `render.ReferenceSettings`.

The model resolves the two Fresnel components and the relative phase of total internal reflection. It treats opaque shading, emitters and volume scattering as unpolarized. Rough glass applies polarization at the sampled entry facet. Additional microsurface scattering, coatings and the lens train retain their scalar response.

## Reducing noise

For lens captures with denoising enabled, set `Job.ApertureGuides` or `render.ReferenceSettings.ApertureGuides`. The path tracer measures the first two moments of reciprocal depth over the aperture, weighted by pupil visibility and sampling density. A changing depth distribution limits light exchange across blurred silhouettes even when adjacent pinhole rays hit the same surface. The centre-ray Z and ID channels are unchanged.

Use `Job.Sobol`, `render.ReferenceSettings.Sobol` or Prism's `-sobol` to select scrambled Sobol samples. Pixel position, lens, wavelength jitter, light selection, facets and bounce directions use separate dimensions. With uniform wavelengths each spectral cycle visits all 16 bands. Pixel coordinates stay relative to the full image when rendering strips. The table uses 396 bytes per RGB sample or complete spectrum, up to 396 KiB. The default sampler uses independent hashes.

For a fixed total use `Job.PathBudget`, `render.ReferenceSettings.PathBudget` or Prism's `-path-budget`. This counts camera paths across the frame, including all denoise passes and nonzero shutter samples. Each capture charges four independent pilot cycles per pixel and keeps at least two production cycles. One cycle is one RGB path or 16 wavelength paths. Keep the total divisible by the cycle size. `Samples` caps each pixel per pass including the pilot. Do not combine with adaptive stopping or deep output.

The allocator measures RGB deviations per 8×8 tile and distributes whole production cycles according to the standard deviation. A floor preserves some sampling in apparently clean regions. Probe light never enters beauty or masks. The EXR `Samples` channel includes probe costs. Rolling shutter apportions the budget by band height including filter padding, so the visible channel omits costs for discarded padding. Photon tracing is budgeted separately. The path count is exact, while GPU time varies with path length, scene complexity and readback cost.

Set `Job.Adaptive` or `render.ReferenceSettings.Adaptive` to a relative RGB error target such as `0.03`. The range is 0 to 1 and zero keeps a fixed budget. Use `-adaptive .03` in `examples/render/prism` to report average work. The estimator measures 6–16 RGB paths or complete spectra, then checks another 2–8 independent observations. A bright outlier more than four standard deviations above the initial estimate, with the target error as a floor, restores the full budget. Otherwise the combined pilot determines the production budget. At least four observations remain for production. Validation and production together use at least one quarter of the cap. The pilot keeps a fixed weight for beauty, light layers and matte coverage. Adaptive Sobol captures use separate scrambles for the three groups, so their samples can differ from a fixed Sobol capture even at the cap. The target is an estimate and can miss rare bright paths. Fewer than twelve observations and glass pixels with split Fresnel paths use the full budget. Adaptive EXRs include the UINT channel `Samples` summed over all passes and shutter times.

For spectral denoising set `DenoiseSpectral` with `Spectral` and a positive `DenoisePasses`. The filter compares hue changes against RGB covariance across independent passes or groups of complete spectra. It can smooth brightness fluctuations along a narrow spectral band without borrowing a neighbouring hue. It operates on indirect radiance and preserves raw channels.

With at least two independent denoise passes, set `Job.Confidence` or `render.ReferenceSettings.Confidence` to report the sampling uncertainty of raw beauty. `Variance.R/G/B` estimates each mean's squared standard error. `EffectiveSamples` estimates independent RGB paths or complete spectra, after allowing for shared light and photon-map variation. For equally weighted groups the estimator subtracts the expected independent variance from the measured variance of group means. Any positive remainder is attributed to shared sampling. Shutter integration uses squared exposure weights.

Use fixed sampling or `PathBudget` with confidence. An error estimate can miss rare events. It describes random sampling error and excludes model bias, reconstruction errors and blur from a finite photon radius.

Set `DenoiseDirect` on the job or reference settings with `DenoisePasses` enabled to isolate stochastic direct illumination. The filter estimates noise across independent spectra or repeated passes. It targets soft sun and moon shadows, tubes, and finite lamp shadow samples in scene lighting mode. Deterministic direct light, raw layers and temporal indirect history stay separate.

For offline shots enable `Job.FutureDenoise` to combine the forward estimate with a backward pass. The job automatically enables temporal filtering and holds one frame until the next exposure completes. Each later shutter sample projects its spatial estimate back using its own motion and predicted depth. Incompatible surfaces, low visibility and cuts reject the contribution. The final frame uses only past data. Recovering a damaged frame can recapture both neighbours. Previously published neighbours keep their original files.

Enable `Job.TemporalDenoise` to reproject indirect light at every shutter sample before exposure integration, with or without spatial filtering. Each pixel retains one exposure-weighted surface estimate for the next frame. Conflicting surfaces reduce its visibility, and a balanced foreground and background leave no history. Fast reflections may still limit reuse. History is rejected across cuts, mismatched surfaces and disocclusions. The filter keeps direct light, emission and the original raw channels. Repairing a frame can retrace its immediate predecessor once. No previously published frame needs to be rewritten.

Set `DenoisePasses` to 1 for a filtered EXR at the existing path and photon budget. Each shutter sample needs at least two RGB paths or 32 spectral paths to measure variation. The default of zero renders one unfiltered pass.

For glass highlights, try at least 8 RGB paths or 128 spectral paths per pass. At that budget the [glass sampler](../../docs/high-end-rendering.md#glass-and-dispersion) divides paths between reflection and transmission. This also applies to unfiltered captures. When resuming a sequence made with a different sampler, start a fresh job directory to keep the frames consistent.

For a single pass with a photon map, the renderer filters [caustics](../../docs/caustics.md#offline-captures) separately from other indirect light, including light seen through glass and polished mirrors. The EXR keeps the original `Indirect` pass and the unfiltered `Raw` layer.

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

Set `Track.Interpolation` to `film.Ease` to come to rest at each key, or `film.Smooth` for cubic Hermite interpolation with automatic slopes. For manual control, set `Tangents` to one `*film.Tangent` per key. Nil entries keep automatic slopes. `In` and `Out` are derivatives per frame. Focal length, focus, aperture and source time stay within each interval's keyed range.

Rotation tracks take XYZW quaternions and use the shorter arc with linear or eased angular progress. Provide one signed `Turns` entry per interval for extra turns. Identical orientations use `SpinAxis` in local space, defaulting to Y. These tracks replace the rotation of a translation, rotation and scale transform. They retain translation, scale magnitudes and handedness. They do not preserve shear.

A single `film.Retime` track maps output frames to fractional source frames. Its first key must be at frame zero. Equal values hold the shot and decreasing values play it backwards. Every shutter time and its preceding pose use this map. The packet frame number remains on the output clock. Animation, ticks and cue offsets use source time.

Set `Job.ShutterResponse` to equally spaced sensitivity values over the open interval. For example, `[]float64{0, 1}` favours the end. Each subframe samples the weighted centre of its interval and contributes according to the integrated response. Zero-weight intervals skip tracing. Exposure is normalized and sample counts report actual paths. `ShutterPhase` moves the opening by up to one exposure in either direction. Zero opens at the frame boundary and `-.5` centres it there. Samples before frame zero use the starting pose.

For a rolling shutter, set `Job.Readout` to the signed sensor readout time in seconds, up to one frame. A positive value scans down and a negative value scans up. Zero keeps a global shutter. At 24 fps, `Readout: 1.0/48` spreads the row start times over half a frame. The camera, objects and lights are sampled at each band's centre time plus the shutter sample offset. Long exposures can extend into the next frame. A camera or time cut keeps each sample on the same side of the cut as the frame boundary, even during reverse playback. Audio follows the frame clock.

The default rolling shutter renders one pose per row, including a raster pass and any photon map. Set `BandRows: 16` for a faster approximation. Wide bands can make motion look stepped. The spatial filter reads extra neighbouring rows to avoid cutting off its kernel.

For adaptive rolling shutter set `BandPixels` to a positive projected motion tolerance, for example `0.25`. The renderer compares each row's projected rigid mesh bounds with the shared pose at every shutter time. It halves a band when the error exceeds the tolerance. `BandRows` caps the height and defaults to 32 in adaptive mode. Deformation, active particle systems, animated focus and moving lights can force single rows. The bound measures projected geometry. Indirect effects such as a moving offscreen shadow can still change inside a band.

Call `shot.Sample(packet, 12.5)` to seek directly to a fractional output frame. Each seek starts from the same packet. Keys have increasing nonnegative integer frame numbers. The default interpolation is linear. Values hold before a cut and after the final key. Camera cuts reset history. A camera aim also sets focus. A character animation system can provide the base pose.

| Kind | Target | Key value |
| --- | --- | --- |
| Camera, Aim | 0 | World XYZ |
| Focal | 0 | Lens length in mm in X |
| Focus | 0 | Focus distance in metres in X, overriding aim from the first key |
| Aperture | 0 | Positive f-number in X, also controls exposure gain |
| Actor | Instance index | Translation XYZ |
| Joint | Index in `FramePacket.Joints` | Mesh-local translation XYZ, preserving rotation and scale |
| ActorRotation | Instance index | Quaternion XYZW |
| JointRotation | Joint index | Quaternion XYZW |
| Retime | 0 | Source frame in X |
| Morph | Morph index | Weight in X |
| Tint | Instance index | RGBA multiplier |
| Lamp | Light index | XYZ and intensity |
| FX | GPU emitter index | XYZ and opacity, inactive before the first key |
| Sound | Mixer channel 0–255 | Gain in X, clip identifier in Name |

Sound cues carry the asset name, gain and seek offset in seconds. Route them to the game mixer during playback. Batch receipts store cues for the first shutter sample. Audio mixing and video encoding are separate steps.

## Resuming work

Use a dedicated directory for each job. Change `SceneKey` when any scene input or rendering configuration changes. The inclusive frame range, dimensions, tracks, camera and job settings form part of each receipt. After cancellation or interruption rerun the same job. It checks each EXR digest, repairs missing or damaged frames and leaves intact frames in place. A different job or an untracked file at the same path causes an error.

Set `Job.CheckpointRows` to a positive strip height such as 32 to save partial frames. Device limits can reduce this height. The adjacent `.parts` directory holds one raw GPU readback per completed strip, pass, shutter sample and scan band. Rerun with the same scene, renderer build, device settings and job. The renderer verifies each strip, traces missing or damaged work, then replays the original accumulation order. It still prepares geometry, raster passes and photon maps. Only completed strips skip path tracing. Zero keeps frame-level recovery.

Allow scratch space for every pass and subframe of the current frame. A strip starts at 124 bytes per pixel, plus optional guide, sample, light and matte data. A successful publish removes the strips used by that run. Running a job again also removes what an interruption left beside its finished frames. Changed jobs can leave separate partial files.

## Small bright sources

To trace scattering inside smoke and clouds, enable [`Job.VolumePaths`](../../docs/volumes.md#offline-volume-paths). Each scattering event consumes a bounce. Start with eight bounces and compare with twelve to check for lost light in dense media. The default uses the volume lighting grid.

Set `job.Sources = render.ReferenceSources{Emissive: true, Sky: true}` for the radiometric reference. The same fields are available on `render.ReferenceSettings`. Emissive samples select triangles by estimated world area and emitted luminance. The shader fetches the current pose when sampling and computing the complementary hit density. GPU-only deformation uses rest area for selection and live area for the density. Sky samples use the solid-angle-weighted luminance of the full-resolution IBL cube. The shader combines those proposals with cosine-weighted diffuse directions and balances overlapping hits. The number of rays per path stays bounded by the same bounce limit. Procedural skies still contribute through surface sampling.

These settings target scenes dominated by small bright sources. Leave an option off when little light comes from that source. Allocating more directions to a dim emitter can increase variance elsewhere. Both the guided and unguided reference use the IBL radiance map when present. The raster-matching `Scene` integrator uses its own GGX sampler and rejects these options.

## Bidirectional sampling

Use `Job.Bidirectional` or `render.ReferenceSettings.Bidirectional` for
a small bright patch lit by a point, spot, rectangle, disc or tube. Compare
`rays -scene gallery -light radiometric` with `-light bidirectional`.
Both use radiometric units. Each eligible diffuse camera bounce can
connect to the first surface hit by a ray from a shadowed lamp.
Both techniques use surface area at the connection to balance their
contributions. The extra light is included in the lamp's light group.

Rectangles and discs sample a point across the emitting face. The
light-side ray follows a cosine distribution over the emitting hemisphere.
Two-sided panels select either face with equal probability. Tube rays
start along the axis, with visibility sampled on the projected strip and
end cap at the receiving surface. Radiometric direct shadows also sample
the area of a panel, so allow several samples for the penumbra.

This implements one light-side bounce. Transmission along the connection
keeps the camera estimator. Views using linked openings, volumetric
transport, billboard cards or Gaussian splats keep the camera estimator
throughout. The raster-matching `Scene` mode is separate.

## Physical lens

Set `job.Lens = render.Doublet()` for an air-spaced pair of positive elements, or supply 2–24 `render.LensSurface` records. Leave `ThinLens` off. List interfaces from sensor to scene, starting after the rear aperture stop. Distances, signed curvature radii and clear radii are millimetres. Give the refractive index and optional Abbe number after each interface. The last interface exits to air. The last vertex sits at the camera origin. Positive curvature locates the sphere centre towards the scene. A zero radius denotes a plane.

The solver adjusts the sensor position for focus and fits the film gate to the view's paraxial framing. The f-stop sets the rear stop radius using the prescription's effective focal length. Rays crossing the glass undergo refraction, Fresnel transmission, cosine-fourth falloff and mechanical clipping. Spectral mode also models dispersion. Exposure is relative to the sampled pupil area. Centre guides stay pinhole sharp.

### Pupil sampling and aspheres

Use `job.SamplePupil = true` to estimate visibility and throughput for each of 12 × 8 sensor regions at the current focus. A pilot pass builds distributions over angle and squared radius. One eighth of the proposal stays uniform, so clipped cells can still contribute. The renderer applies inverse probability weights to radiance and matte coverage. This costs 96 KiB per prescription plus CPU setup. It is most useful with mechanical vignetting.

For an asphere, set `LensSurface.Conic` to the conic constant and `Aspheric` to the three coefficients of r⁴, r⁶ and r⁸ in millimetre units. With curvature c, sag is c r² / (1 + √(1 − (1 + K)c²r²)) plus that polynomial. Zero coefficients and K = 0 retain the analytical sphere or plane. The solver rejects sampled crossings or undefined profiles. Use smooth, single-valued surfaces. A ray that fails to converge in ten tangent-plane iterations is clipped.

### Stops, ghosts and coatings

Use `job.Diaphragm = 10.5` for a stop halfway across the air gap in `Doublet()`. The coordinate is in millimetres from the original rear plane. The stop must fit in air between elements. The solver sizes it for the requested paraxial aperture at the chosen focus. Moving it changes which rays pass through the rotated iris. Tight internal stops benefit from pupil sampling.

Set `job.Ghosts = []render.LensGhost{{First: 2, Second: 1}}` to include two reflections between the inner faces. Indices start at zero on the sensor side. One eighth of paths sample a listed pair uniformly and the rest sample direct transmission, with reciprocal probability weights. Use `GhostOnly` to devote every path to a separate additive pass. The solver clips at each crossing and does not trace higher orders.

A surface's `Coating` accepts a real refractive index and thickness in nanometres. For example, use `render.LensCoating{Index: 1.36, ThicknessNM: 101}`. The lossless single-film model averages the two polarizations at the ray's wavelength and incidence angle. RGB paths evaluate at 550 nm. Use `Spectral` for coloured ghosts. All controls are also available on `render.ReferenceSettings`.

### Iris diffraction

Set `job.Diffraction` with a physical lens to trace the Fraunhofer pattern of the iris. The solver samples the blade outline, computes a zero-padded 256 × 256 Fourier transform and draws film offsets from its normalized intensity. It scales each offset by the wavelength and f-number, including horizontal squeeze. The lookup table adds 512 KiB. Use `Spectral` for coloured spikes. The model uses the on-axis pupil with no wavefront phase aberrations and truncates the wings beyond 32 cycles per pupil diameter along either axis.

## Camera data and framing

Each sequence EXR records `framesPerSecond`, `expTime`, `isoSpeed`, `aperture`, `focus` and linear sRGB chromaticities. `trogonGain` records the camera gain for display. Scene-linear lighting stays unexposed. `trogonFrame` is the output index. `trogonFrameTime`, `trogonCameraTime`, `trogonShutterOpen`, `trogonShutterClose` and signed `trogonReadout` are seconds. Opening and closing describe the first scanline in scan order. The capture window is limited to one frame. The camera pose represents the weighted shutter centre at the middle scanline.

For perspective shots subtract `trogonOrigin` from the world point, then multiply the homogeneous row vector by `worldToCamera` and `trogonProjection` in that order. Divide by W and map X from −1 to 1 and Y from 1 to −1 across the display window. The projection uses reverse Z. `trogonGate` and `trogonFocalLength` are millimetres, focus is in metres, and `trogonOptics` stores the iris, lens surfaces and shutter response in JSON.

Set `Job.Overscan` to the number of extra pixels on each side. For a 1920×1080 delivery and 32 pixels of overscan the data window spans (−32, −32) through (1951, 1111) inclusive. The display window remains (0, 0) through (1919, 1079). Apply lens correction and glow before cropping. The sensor expands at the original pixel pitch.

For a 360° shot use a 2:1 viewport and `Job.Panorama` or `render.ReferenceSettings.Panorama`. Forward is at the centre. The seam lies behind the camera. The top edge points up. Z records radial distance and motion uses the shortest horizontal wrap. Spatial and temporal filters wrap at the seam and rotate half a turn when crossing a pole. The EXR carries a latitude-longitude environment-map tag. This mode uses a global shutter and a pinhole, with no planar lens, overscan or Raster channels. Use `CheckpointRows` for partial recovery.

## Deep OpenEXR

Set `Job.DeepSamples` to a positive record capacity for a [deep scanline image](https://openexr.com/en/latest/OpenEXRFileLayout.html). To write a single capture, set `render.ReferenceSettings.DeepSamples` and call `film.DeepEXR(w, frame)`. Each pixel carries sorted, non-overlapping `Z`, `ZBack`, `A` and premultiplied scene-linear RGB values. Depth is positive camera distance along the view axis, in metres. The sky is an opaque terminal sample at 10,000 metres.

Budget one record per camera path plus one per nonempty medium interval and one per glowing glass face along that path. For two disjoint smoke slabs start with `DeepSamples: 3 * samples`. Each reserved record costs 24 bytes per pixel of the current GPU strip. Insufficient capacity returns an error identifying the required count. The limit is 65,535 per pixel, subject to device buffer limits. Each shutter pose has its own capacity.

The tracer retains deterministic volume intervals and stochastic coverage of blended geometry such as hair cards. Transmitted glass rays continue to the next surface. Reflections stay at the interface. The exported scalar coverage approximates coloured transmission. Inserting geometry cannot re-trace refraction or alter illumination. When combining exposure samples, overlapping intervals split at every depth edge assuming uniform extinction within each interval.

Use fixed RGB sampling with a pinhole or thin lens. Portal views, analytic lamp geometry, spectral paths, adaptive sampling, physical lens stacks and stochastic volume flights are excluded. Deep jobs write uncompressed raw samples and exclude the flat EXR layers and denoisers. Rolling shutter, overscan and strip checkpoints are supported.

## Separate passes

Set `Job.SeparatePasses` or `render.ReferenceSettings.SeparatePasses` to split the raw image. Sum the seven RGB layers in scene-linear space, including any negative spectral values. Compare against `Raw` when denoising is on. The `Light.*` layers below provide an independent decomposition.

* `Direct` holds explicit lighting on the first surface. `Indirect` holds remaining bounced lighting, portal backing and any spectral clipping residual.
* `LampEmission` holds directly visible analytic lights plus the primary spectral clipping residual. `MeshEmission` includes primary hits, bounced hits and importance-sampled mesh emitters.
* `Environment` holds rays reaching the sky. `PhotonGather` holds diffuse map lookups.
* `Scattering` holds volume illumination and glow, including any light reached after a sampled volume collision.

The in-memory `ReferencePixel` stays intact. `ReferenceFrame.Passes` adds 60 bytes per pixel when enabled.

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

`Mattes` exports [Cryptomatte](https://raw.githubusercontent.com/Psyop/Cryptomatte/master/specification/cryptomatte_specification.pdf) object and material layers with embedded manifests. Select the `CryptoObject` or `CryptoMaterial` layer in the compositor. Each retains the four strongest identities per pixel across lens, anti-aliasing and shutter samples. Coverage uses the first accepted camera hit, including the near surface of glass. Misses leave background uncovered. Objects use the entity UUID, then motion ID, then one-based packet index. Scene assets use the material UUID as their Cryptomatte key. For procedural materials set `gfx.MaterialDesc.AssetID` to a persistent UUID. The EXR string attribute `trogonMaterialLabels` maps those keys to display names as JSON. Duplicate display names remain separate, and renaming a material preserves the selection. Materials with a zero UUID fall back to packet handles. Keep fallback handles and indices stable across the sequence. Memory for primary hits on the GPU grows by four bytes per sample per pixel of the current strip. CPU storage retains distinct hits until export.

## Reading the image

Set `Job.CompressEXR` for lossless ZIP compression or call `film.EXRZIP` on a fresh seekable output. The writer uses [OpenEXR scanline blocks](https://openexr.com/en/latest/OpenEXRFileLayout.html) and fills in the offsets after compressing the image. Receipts hash the complete file. Compression preserves all float bits, integer IDs and sample counts.

The default EXR uses uncompressed scanlines and 27 channels. Linear RGB sums Direct, Indirect and Emission. With denoising enabled, the main RGB channels hold the filtered image. Three extra channels, `Raw.R`, `Raw.G` and `Raw.B`, hold the original sum. Both images are scene-linear and use exactly the same samples.

Raster holds the pre-tone-map real-time scene, including raster-only effects. Additional passes are Albedo, Roughness, Sun visibility, view depth Z in metres, world normal N, Motion and integer ID. ID zero is background. Other IDs are packet instance indices plus one. Motion points to the previous frame in pixels, with positive Y down. Give each moving part a stable, unique `MotionID`. The motion pass projects the hit on the previous frame’s triangle using its morph weights, joint palette and model transform. Cuts and unmatched parts have zero motion.

In a scene with glass, the image also has the nearest pane that the centre ray meets in front of the opaque surface: `Glass.ID`, `Glass.Z`, `Glass.N.X/Y/Z` and `Glass.Motion.X/Y`. The other guides go on to describe the surface behind it, so a compositor can hold out, relight or blur the two apart. `Glass.ID` counts like ID and is an integer too. It is zero where no pane is in front. `ReferenceFrame.Glass` has the same values in a program. Images of a scene without glass leave these channels out.

Lighting and Raster are averaged over the shutter interval. Geometric passes use the first subframe. The GPU integrator uses the scene's ray geometry and coverage tests, diffuse sampling and approximate glossy metal bounces. Transparent layers, particles and full raster shading can differ from the reference. Sampling is bounded to 1–1,024 samples, 1–12 bounces and 1–256 subframes. The [example test](sequence_test.go) renders a three-frame job and proves that a damaged frame is reproducible.

Set `GOD3_GFX_BACKEND` to `vulkan`, `dx12` or `metal` and run the matching batch test on the target machine. Native ray queries are optional on Vulkan with `-tags trogon_rayquery`.

```sh
GOD3_GFX_BACKEND=vulkan go test -count=1 -v -run '^Test(Scrub|VulkanBatch)$' ./graphics/render/media/film
GOD3_GFX_BACKEND=metal go test -count=1 -v -run '^Test(Scrub|MetalBatch)$' ./graphics/render/media/film
```

```powershell
$env:GOD3_GFX_BACKEND = "dx12"
go test -count=1 -v -run '^Test(Scrub|DX12Batch)$' ./graphics/render/media/film
```
