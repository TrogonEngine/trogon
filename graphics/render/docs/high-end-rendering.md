# High-end rendering

Run these commands from the `render` directory of the engine repository.
All features here are opt-in.
The three native upscalers use separate bridge builds. The Go application
can still use `CGO_ENABLED=0`.

## DLSS, XeSS and MetalFX

Choose a physical GPU and set `render.Config{AntiAliasing: render.AATemporal,
ResolutionScale: .5}`. Use an infinite reverse-Z perspective view, supply stable
`MotionID` values for moving instances, and set `view.Lens.Cut` on discontinuities.
Disable spatial upscaling. Use one of the following methods before drawing.

| Method | Device | Bridge |
| --- | --- | --- |
| `r.SetDLSS(path)` | Vulkan on a supported NVIDIA GPU | `libtrogon_dlss.so` or `trogon_dlss.dll` |
| `r.SetDLSSRayReconstruction(path)` | Vulkan, NVIDIA NGX denoising support, ray tracing enabled | DLSS bridge and DLSSD runtime |
| `r.SetDLSSFrameGeneration(path)` | Vulkan, NVIDIA NGX generation support | DLSS bridge and DLSSG runtime |
| `r.SetXeSS(path)` | Vulkan with XeSS requirements enabled at startup | `trogon_xess.dll` |
| `r.SetMetalFX(path)` | Metal on a supported Mac | `libtrogon_metalfx.dylib` |

Pass the absolute path of a trusted bridge. The SDK checks device and resolution
support when the first frame creates its context. Check errors from both setup
and rendering. Call `r.SetTemporalAdapter(nil)` between frames to return to
built-in temporal AA. Each view has its own history. Resizing recreates its
context after outstanding submissions finish.

XeSS also needs to request Vulkan features and extensions before device creation.
Use the same path for both calls. For a windowed app, keep preparation active
through the plugin's device initialization.

```go
release, err := render.PrepareXeSS(path)
if err != nil {
    return err
}
dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan, NoFallback: true})
release()
if err != nil {
    return err
}
defer dev.Close()
r, err := render.New(dev, render.Config{AntiAliasing: render.AATemporal, ResolutionScale: .5})
if err != nil {
    return err
}
defer r.Close()
if err := r.SetXeSS(path); err != nil {
    return err
}
```

The bridges process normalized display-linear RGBA16F after tone mapping and
before UI composition. They receive finite depth, unjittered motion vectors,
pixel jitter and a history reset bit.

### Ray reconstruction

For [NGX Ray Reconstruction](https://github.com/NVIDIA/DLSS/blob/main/include/nvsdk_ngx_helpers_dlssd_vk.h)
place the matching DLSSD runtime next to the DLSS bridge. Use the GPU
module pinned in `go.mod`. Select
`r.SetDLSSRayReconstruction(path)` and enable `Environment.RayTracing`.
The renderer draws the opaque material pass at the depth buffer's allocation
size, then unpacks only the active rectangle into linear diffuse, specular F0
and world normal with roughness in alpha. Uncovered pixels receive zero
reflectance. For blended PBR surfaces depth peeling selects the nearest two
layers per pixel, each with six bits of coverage. A private depth prepass
rejects hidden panes. The second pass runs only with multiple candidates.
The shader mixes reflectances and roughness from back to front and
renormalizes the world normal. NGX receives three composited guides.
Further transparent layers, particles and custom materials without a
surface variant have no separate material guide. By default, this dispatch consumes the engine's
display-linear image after its existing lighting filters. It does not
replace the offline film denoiser.

Set `TemporalAdapter.EffectGuides` for the input-resolution `Effects`
texture. RG is previous minus current stable NDC. B is opacity extended
by emitted light, so a transparent flame can still contribute. A measures
history confidence from reprojected opacity and brightness. It drops over
vacated pixels. The renderer replays visible volume slabs and built-in
packet billboards, including additive particles. Gas uses the solver's
displacement when available. Untagged particles have no previous position.
Custom shaders and GPU-only emitters do not supply individual guides.
DLSSD mixes the effect motion into the input vectors by coverage and
receives one minus confidence as a current-colour bias mask. Rebuild the
Vulkan bridge in `tools/temporalsr` to send the mask to NGX.

Set `TemporalAdapter.SpecularGuides` for `Specular` when the real-time
glossy ray pass is active. RG is previous minus current stable NDC of the
virtual image, B is distance from the reflector to the secondary hit in
scene units, and A marks valid motion. The first covered triangle from
one representative glossy ray per 2×2 cell supplies the hit. Misses and
untraced receivers have zero distance. The secondary object and mirror
use their own rigid transforms from the traced scene, including subjects
outside the view. Use stable `MotionID` values for moving objects. This
approximation uses the local tangent plane and excludes vertex deformation,
particles and paths through portals. DLSSD receives separate reflected UV
motion and distance inputs alongside the primary motion.

### Scene-linear reconstruction

Enable `Config.SceneLinearReconstruction` for Vulkan DLSS SR or DLSSD,
or set `TemporalAdapter.SceneLinear` on an adapter with an upscale callback.
The adapter sees unclipped FP16 light after lens filtering, bloom and
atmosphere. Its `Scene`, `Output` and `Previous` all use the same scene
units. Preserve sqrt(reverse-Z) in the output alpha. The renderer applies
exposure, grading, the display curve and HUD at native resolution.
`TemporalDispatch.PreExposure` is 1. The fixed multiplier is `Exposure`.
When present, the 1×1 `AutoExposure` texture holds an additional log2 gain
in red. The renderer applies both gains after the callback. Two native
radiance images retain ungraded history independently of the displayed
frames. Midpoint callbacks still receive display-linear RGB.

### Frame generation

Build with `-tags trogon_framegen`. These
two integrations each generate one intermediate frame. Use one at a time.

**NVIDIA Vulkan.** Install the matching DLSS and DLSSG runtimes beside
the bridge. Call `render.PrepareDLSSG(path)` before creating the device,
then release the registration using the same sequence as PrepareXeSS above.
Install `r.SetDLSSFrameGeneration(path)` to run Super Resolution followed by
[NGX frame generation](https://github.com/NVIDIA/DLSS/blob/main/include/nvsdk_ngx_helpers_dlssg_vk.h).
The second native pass reads the upscaled image, render-size motion and
finite depth. It receives both directions of the unjittered clip transform.
A move of the floating origin (`Lens.Origin`) does not count as motion.
Draw an offscreen view, then call `FramePacer.Present` to composite the HUD
and present each image. `InterpolateView` exposes the midpoint directly.
The first frame and cuts do not yield a midpoint. If NGX declines generation,
the renderer keeps the current SR dispatch, retires generation at the next
safe resource release and presents real images. The same fallback applies
when an adapter's Generate callback returns `gfx.ErrUnsupported` or
`errors.ErrUnsupported`, including a wrapped error. `InterpolateView`
returns no midpoint. The pacer continues to call the presentation and HUD
callback once per real image. Check `r.FrameGenerationUnavailable()` and
install a provider again to retry generation. Upscaler errors, device loss
and unclassified native errors still propagate.
A failed device-extension request requires recreating the device after
releasing preparation.

**Intel Windows AMD64.** Provide a trusted absolute directory containing
`libxess_fg.dll`, `libxell.dll` and their SDK dependencies. Request one
opaque DX12 HWND window with continuous drawing and temporal AA. The
[inline Intel integration](https://github.com/intel/xess/blob/main/doc/xess_fg_developer_guide_english.md)
uses a proxy swapchain. No Vulkan preparation is involved.

1. Before creating the window, call `session, err := render.PrepareXeSSFrameGeneration(dir)`.
   Check the error. Assign `session` to `window.Config.FrameTiming`.
   Use `defer session.Cancel()` to release unused preparation if startup fails.
2. After the device and renderer start, call `session.Cancel()` and check
   `r.SetXeSSFrameGeneration(session)`. The window drives XeLL markers
   around simulation and presentation. Custom loops must call
   `session.BeginFrame()`, run simulation, call `session.EndSimulation()`,
   render and present. Call `session.Abort()` if a draw fails or is skipped.
3. The engine supplies a pre-UI copy in the swapchain format, finite R32
   depth and RG16 motion. Intel copies them during command recording.
   Present the ordinary frame once. The proxy handles interpolation, UI
   separation and pacing. Inspect `session.Status()` after Present.
   For native qualification, verify `Enabled == 1`, `Result == 0` and
   `Frames == 2` on continuous motion after warmup. Check a cut, a window
   resize and HUD edges. Missing tags disable generation. A feature-unavailable
   response from the tag call stops subsequent tagging until reinstallation.
4. To stop tagging call `r.SetXeSSFrameGeneration(nil)`. Do so before you
   change the anti-aliasing or install a temporal adapter: both return an
   error while the session is tagged. The proxy and
   XeLL contexts live until the surface is released. A new swapchain after
   device loss needs a fresh session. If creation fails, cancel the pending
   session and create an ordinary DX12 window without timing hooks.

The Linux Vulkan test `TestXeSSFrameInputs` checks the actual depth, motion,
HUD and pre-UI pixels, stopping before the DX12 call. The companion
`xefg.TestFrameTimeline` uses an instrumented test driver. Both native
generation paths still need successful interpolation on supported hardware.

### Building a bridge

Use CMake 3.20 or later. Vulkan builds need a C++17 compiler and the Vulkan SDK.
The repository contains [bridge source](../tools/temporalsr/). Supply vendor
SDKs and runtimes separately and follow their distribution terms.

For [NVIDIA DLSS](https://github.com/NVIDIA/DLSS), use the complete x86-64 SDK,
including its large binary files. Set `PROJECT_ID` to your game's GUID and
place the release DLSS runtime from the SDK alongside the bridge.

```sh
cmake -S tools/temporalsr -B build/dlss -DCMAKE_BUILD_TYPE=Release \
  -DDLSS_SDK=/absolute/path/to/DLSS -DPROJECT_ID="$PROJECT_ID"
cmake --build build/dlss --config Release
```

For [Intel XeSS-SR](https://github.com/intel/xess/blob/main/doc/xess_sr_developer_guide_english.md),
build on Windows x64. Place the matching `bin/libxess.dll` next to the executable.

```powershell
cmake -S tools/temporalsr -B build/xess -A x64 -DXESS_SDK=C:/SDKs/xess
cmake --build build/xess --config Release
```

To build and test XeSS together on Windows x64, use a Visual Studio C++
installation, the Vulkan SDK, CMake and a local Intel XeSS SDK.

```powershell
cmake -DXESS_SDK=C:/SDKs/xess -P tools/temporalsr/check-xess.cmake
```

The script builds in a new directory, copies the matching runtime beside
the test executable and runs only the XeSS provider. It checks motion,
camera cuts, resizing, a second independent HDR10 view and detachment.
It rejects a missing or skipped test. A Windows kit can carry a matching
`render.test.exe` beside the script and bridge sources to run without Go.
Keep `xess.log` and `driver.log` from the directory printed by the script.
Use `cmake -DCHECK_LOG=path/to/xess.log -P tools/temporalsr/check-xess.cmake`
to check a saved log on another computer. A log check cannot establish
that the run used native Windows.

For [Apple MetalFX](https://developer.apple.com/documentation/metalfx/mtlfxtemporalscaler),
use the macOS SDK with MetalFX and an Objective-C++ compiler.

```sh
cmake -S tools/temporalsr -B build/metalfx -DCMAKE_BUILD_TYPE=Release \
  -DCMAKE_OSX_DEPLOYMENT_TARGET=13.0
cmake --build build/metalfx --config Release
```

To build and test MetalFX in one step on a Mac, run
`bash tools/temporalsr/check-metalfx.sh`. This uses the macOS SDK from
[Apple's command-line tools](https://developer.apple.com/documentation/xcode/installing-the-command-line-tools/).
The script also checks neural sampling, cutout and blended visibility,
multi-view splats, spectral dispersion, glass shadows, focused light,
denoising and recovery of damaged EXR frames.
It prints the path to a temporary directory containing the bridge and logs.
For an offline check, place the script, `metalfx.mm`, `frame.h`, `render.test`
and `film.test` in one folder. Build the two Apple silicon executables
from the `render` directory.

```sh
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go test -c -o render.test .
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go test -c -o film.test ./film
```

The offline folder needs no Go installation on the Mac.

To exercise motion, camera cuts, a resolution change, two Vulkan views and detachment, set
`GOD3_GFX_BACKEND` to `vulkan` or `metal`, and set `TROGON_DLSS`, `TROGON_DLSSD`, `TROGON_DLSSG`, `TROGON_XESS`
or `TROGON_METALFX` to the absolute bridge path. Run
`go test -tags trogon_framegen -count=1 -v -run TestNativeSuperResolution .`. Unconfigured cases skip.

## HDR10 output

Enable HDR for the target display, set `window.Config.HDR10`, and configure
`render.Config.Display` in nits. Leave `ScRGB` off. The window requires
`A2B10G10R10_UNORM_PACK32` paired with the Vulkan
[HDR10 ST 2084 color space](https://docs.vulkan.org/refpages/latest/refpages/source/VkColorSpaceKHR.html).
Initialization fails if the pair is unavailable. Where supported, Vulkan also
receives static mastering metadata for the selected peak.

```sh
go run ./examples/render/looks -hdr10 -white 203 -peak 1000 -ui 160
go run ./examples/render/looks -hdr10 -duration 15s -min-presents 30
go run ./examples/render/looks -hdr10 -out captures
```

For a timed check, keep the desktop unlocked and the window visible on
the HDR display. The duration includes startup and shader compilation.
The second command requires 30 completed window presentations and reports
the adapter, format, dimensions and surface losses. An initial frame can
be accepted even if the compositor stops updating a hidden window. Use
the display's HDR indicator to check the physical output. The logged
white and peak levels come from the renderer settings. Measuring panel
brightness requires a light meter.

If startup reports `library texture format Undefined` after Vulkan selected
HDR10, check that the platform's GPU context exposes `RGB10A2Unorm`.
Run `go test -run TestHDRSurfaceFormats github.com/trogonengine/platform`
with the same Go workspace as the renderer.

For offscreen output set `render.Config.ColorFormat` to
`gfx.FormatRGB10A2Unorm`. The final pass composites the UI in linear light,
converts the result to BT.2020 and applies PQ. `ReadLinearView` returns linear
Rec.709 with 80 nits per unit. `ReadView` gives an 8-bit SDR preview.
`r.WriteHDR10PNG(view, writer)` preserves the original 10-bit code values in
a 16-bit RGB PNG with [full-range BT.2100 PQ metadata](https://www.w3.org/TR/png-3/#cICP)
and ten significant bits per channel. The demo's `-hdr10 -out` writes both
forms, for example `neutral.png` and `neutral.hdr.png`. Use a viewer that
recognizes the PNG `cICP` chunk for the latter. An offscreen capture checks
the rendered signal. Physical HDR presentation still needs a compatible display.

### Studio exposure scopes

Select a camera and press **HDR** in the camera preview. The preview
renders an offscreen PQ image even on an SDR desktop. Blue and cyan
indicate lower levels, green marks 90–100% of paper white, orange marks
highlights and red marks the last 0.5% of the display range. The waveform
shows luminance across image columns on a logarithmic scale from zero to
the configured peak. The white reference has a horizontal guide.

`Renderer.RenderHDRScopes` renders a single offscreen view. Scene peak is
measured before compositing. HUD peak measures the staged sRGB surface
overlay at its configured scale, fade and UI brightness. It reads zero
without a HUD. The waveform and false colour include both contributions.
This synchronous diagnostic advances temporal history and reads the
camera image back to the CPU. It does not measure monitor output or
editor chrome drawn outside the renderer.

### Wide-gamut scenes

`Config.WorkingSpace` defaults to `render.Rec709`. Set it to
`render.Rec2020` for a scene authored in linear BT.2020. Supply lights,
material values, colour textures and grading tables in the working
primaries. The renderer uses the corresponding luminance weights for
metering, local exposure, grading and bloom. The HUD remains sRGB.
`render.ConvertLinearRGB` converts linear Rec.709, Display P3 and Rec.2020
values without clipping. For example, call
`r.UploadColorTexture(data, render.DisplayP3)` for a P3 emissive map.
Cross-space uploads convert RGBA8, sRGB or RGBA16F mip chains to linear
RGBA16F, decoding supported block formats as needed. This can increase
texture memory. `UploadTexture` assumes working primaries after the format's
transfer function. Use it directly for data maps.

A PQ surface encodes BT.2020. An scRGB surface can carry negative
Rec.709 components. SDR presentation maps to Rec.709 before sRGB
encoding. A wide scene still needs an HDR target for full gamut.

Set `Config.GamutCompression` between 0 and 1 for a soft boundary.
Zero retains the original tone curve. At 0.18 the outer 18% of available
chroma rolls off toward the display limit at constant luminance. For HDR
the tone curve scales channels together before this roll-off. This
preserves linear RGB hue under exposure changes. Authored looks and
per-channel curves can still change hue deliberately.

## Native ray query builds

Build with `-tags trogon_rayquery` using the module revisions in the [verification ledger](../../../docs/plans/graphics-implementation.md). Configure `HardwareRayQueries: true` and check `HardwareRayQueriesActive()` after a settled frame. The device needs the query feature and acceleration limits. DX12 requires DXR tier 1.1 and Shader Model 6.5. Unsupported devices continue to use compute traversal.

On each target machine, run the tagged tests `TestNativeRayShadowPixels`, `TestNativeRayReflection`, `TestNativeMovingRayHistory` and `TestNativeRayBuildTimings` with `GOD3_GFX_BACKEND` set to `dx12`, `metal` or `vulkan`. The native shader compilation test is also available on Linux. Record execution separately from cross-compilation.

## Reflected particles and moving hits

Enable temporal AA and ray tracing, then provide stable `MotionID` values for moving objects. Before reflection shading, the renderer rasterizes the current opaque motion field. Ray hits and receivers use this field to recover previous positions, including joint and morph deformation. Negative validity flags, failed depth tests and camera cuts reject history.

The real-time reflection ray sorts soft billboard discs, streaks, oriented cards and blended meshes front to back. Additive particles contribute light without blocking the environment. Offscreen particles remain in the acceleration data. At each billboard hit the ray samples colour and opacity from the same atlas frames as the direct view. It follows lifetime or frame rate, looping, random starting frames and cross-fades. Ordinary textures use the ray cache’s 128-pixel tiles, so very small atlas cells lose detail. The analytic billboard path omits custom shaders and camera-depth collisions. For rigid mesh particles, pass the result of `Renderer.SnapshotMeshEmitters` to `Render`. This CPU snapshot uses the first view for distance LOD. `TraceReference` does this automatically. Mesh emitters using screen collisions, smoke drag or impact children stay on the GPU. Gaussian splats have a separate ray hierarchy. Simulation follows the packet clock, including bursts, trails and acceleration fields.

For native build timings, build with `-tags trogon_rayquery` and capture a frame with `ProfileFrame`. On timestamp-capable devices the optional `CreateRaySceneTimed` driver method reports BLAS build or refit and TLAS build intervals. Unchanged scenes omit both. Each capture synchronizes for query readback.

## Aperture and spectral tracing

```go
camera := render.StandardCamera()
camera.Focal, camera.Aperture, camera.Focus = 85, 1.4, 2.5
camera.Iris = gfx.Iris{Blades: 7, Roundness: .25, Rotation: .3, Squeeze: 1.5, CatEye: .45}
if err := camera.Apply(&packet.Views[0], 24, nil); err != nil {
    return err
}
frame, err := r.TraceReference(ctx, packet, render.ReferenceSettings{
    Samples: 64, Bounces: 4, Seed: 42, Spectral: true, ThinLens: true,
})
```

Focal length is in millimetres, aperture in f-stops and focus in metres.
The zero iris gives a circular opening. Choose 3–16 blades and a rotation in
radians. Roundness and peripheral cat-eye strength range from 0 to 1. Horizontal
squeeze accepts 0.25–4 and defaults to 1. Real-time depth of field uses the
same aperture shape as the reference camera. Low quality disables depth of field.

Use one populated, offscreen perspective view on a desktop compute device.
`ThinLens` samples the pupil for each path and preserves centre-ray depth,
motion and object IDs. `Spectral` traces one wavelength per path over 16 bands
from 400 to 700 nm. Use a multiple of 16 samples up to 1024. Materials and
lights use spectra reconstructed from RGB. The integrator combines their
responses at each bounce and converts the result with a calibrated
[CIE 1931 observer](https://cie.co.at/datatable/cie-1931-colour-matching-functions-2-degree-observer).
Both switches also work independently on `film.Job` for EXR sequences.

### Authored spectra

In `ReferenceSettings.Spectral` mode, `gfx.MaterialOptics` accepts four optional
`*gfx.Spectrum` arrays. Each has 16 values from 400 to 700 nm, 20 nm apart.
The shader interpolates at the sampled wavelength. In a `.material` file,
put these arrays under `optics`.

| Key | Meaning |
| --- | --- |
| `reflectance_spectrum` | Factor from 0 to 1 multiplying base reflectance or glass tint |
| `emission_spectrum` | Nonnegative factor multiplying emission |
| `absorption_spectrum` | Glass attenuation coefficient per metre, overriding RGB absorption |
| `ior_spectrum` | Glass refractive index from 1 to 3, overriding the Abbe fit |

For absolute reflectance or emission curves, set the corresponding RGB
factor to white. Keep the glass IOR and blend mode on glass materials.
Each present curve adds 64 bytes to the ray material record. The RGB
renderer uses the ordinary parameters. Real-time dispersed paths use
the curves only once they carry a sampled wavelength.

### Glass and dispersion

Use `gfx.AlphaBlend` with a nonzero `GlassIOR`. For a closed prism, sphere
or bottle, set `SolidGlass` and give every face an outward normal. The
reference tracer follows the ray through the mesh and measures the distance
travelled inside it. A flat window uses `SolidGlass: false` and the authored
`Thickness` in metres. Its two parallel faces count as one scattering event.

For frosted glass, try `Roughness: .3` to `.55`. The green metallic-roughness channel modulates this value. Values up to .045 keep polished refraction. The reference tracer, traced lighting and photon pass sample visible GGX facets for both reflection and transmission. Sheets use a rough front and flat back. Closed meshes sample both interfaces. This is a single-scattering model. At high roughness, blocked paths and internal reflections can darken the result. Straight shadow rays continue to approximate transmission with the geometric normal.

```go
glass, err := r.CreateMaterial(&gfx.MaterialDesc{
    Alpha: gfx.AlphaBlend,
    Params: gfx.MaterialParams{
        BaseColor:  mgl32.Vec4{1, 1, 1, 1},
        GlassIOR:   1.55,
        Absorption: mgl32.Vec3{.055, .018, .009},
        Optics:     gfx.MaterialOptics{SolidGlass: true, AbbeNumber: 18},
    },
})
```

The RGB integrator uses a fixed index. Spectral captures use the two-term
Cauchy approximation from [KHR_materials_dispersion](https://github.com/KhronosGroup/glTF/blob/main/extensions/2.0/Khronos/KHR_materials_dispersion/README.md).
Each path samples its refractive index at a wavelength within its observer
band. This keeps narrow beams from splitting into 16 isolated streaks.
A smaller positive Abbe number produces a wider spread. Zero turns dispersion
off. The glTF baker maps positive dispersion to `20 / dispersion` for
transmissive volumes with a positive thickness factor. In a native
`.material` file, use `optics.solid_glass` and `optics.abbe_number`.

Use at least three bounces to see an emitter through a closed solid. The
tracer samples [Fresnel reflection and refraction](https://www.pbr-book.org/4ed/Reflection_Models/Specular_Reflection_and_Transmission),
including total internal reflection. Absorption coefficients are per metre.
At eight or more RGB samples or 128 or more spectral samples, pixels
whose centre ray hits glass first divide the paths between reflection
and transmission at the first two bounces. Each branch is weighted by
its Fresnel contribution and the fraction of paths assigned to it.
This keeps weak reflections visible without adding paths. The raw
capture uses the same sampling scheme with denoising on and off.

The reference model assumes smooth interfaces. By default, direct light
travels straight through tinted shadows. Enable [offline caustics](caustics.md#offline-captures)
to follow the focused light onto other surfaces.
Depth, normal, motion and object ID still describe the opaque or masked
surface behind blended glass.

In real time, `Environment.GlassDispersion` splits white light in glass with an
Abbe number. It is off by default.

- With `LightTracing.Mode` set to `gfx.TracedFull`, a path takes one wavelength
  when it enters solid glass. The result settles to the spectral reference
  (`TestPathDispersion`: 3% apart over small blocks, 12% without dispersion).
- Otherwise a slab, that is glass with a `Thickness`, takes eight taps of the
  scene behind it instead of one, each bent by its own index. A slab only
  shifts what is behind it, so expect coloured edges and no rainbow. Set
  `Thickness` on solid glass too: tracing ignores it, and the raster view needs
  it to refract the scene at all.

At 1920 x 1080 on an RTX 3070 Ti, glass over a third of the picture cost
0.24 ms more in the raster view and 0.1 ms more when traced. Thin glass
(`LitThinGlass`) and flat sheets in traced views do not split light.

```sh
go run -tags trogon_rayquery ./examples/render/rays -scene optics -abbe 14 -dispersion
```

Run the comparison from the `render` directory. Both halves use the same
lighting, geometry and camera. RGB is on the left and spectral is on the right.
By default the command filters indirect light using the 256 paths it
already traces per pixel. Add `-raw` to save the same samples unfiltered.

```sh
go run ./examples/render/prism -out prism.png -raw prism-raw.png
```

With `-photons`, both halves use spectral tracing. The left shows the
straight shadow of a glass sphere and the right shows the focused light.

```sh
go run ./examples/render/prism -width 800 -samples 256 -passes 12 -abbe 9 -photons 131072 -out caustics.png
```

The sample and photon budgets apply to each pass. The command above traces
3,072 paths per pixel across 12 independent captures. Use `-denoise=false`
to output the unfiltered mean. With just one pass of 16 samples the spectral
view has only one complete spectrum, so Prism leaves the output unfiltered
and prints a warning.

Use `-single` to trace only the right-hand view and skip the comparison.
With photons enabled, this gives a spectral still with focused sunlight.
The optional raw PNG has the same dimensions and uses the same paths.

```sh
go run ./examples/render/prism -single -width 800 -abbe 9 -photons 131072 -out focused.png -raw raw.png
```

For custom still previews, create a `render.ReferencePreview`, call
`preview.Add(frame)` on each equal-sized reference capture with a distinct
seed, then resolve `preview.Beauty(true)` before tone mapping. Keep the
camera, geometry and lighting fixed. The filter uses variation across
captures to smooth indirect light while respecting changes in object ID,
layer count, surface normal and colour. Direct light and visible emission
retain their unfiltered averages. Fine indirect detail can soften.

For an offscreen capture, choose `render.ReferenceSettings.DenoisePasses`.

- Zero selects one unfiltered pass.
- One estimates noise within the existing pass. Use at least two RGB paths
  or 32 spectral paths. A spectral observation covers 16 wavelengths.
  When glass paths share a sampling decision, the filter compares
  independent groups of 4–8 observations. It also checks for isolated
  noisy pixels against neighbours on the same surface. Small indirect
  highlights can still soften.
- With 2–64 passes, `TraceReference` prepares the scene once, varies the
  path and photon seeds, and estimates noise across independent captures.

`ReferenceFrame.Denoised` holds the filtered linear RGB when enabled.
`ReferencePixel.Beauty()` still gives the unfiltered mean. The same
setting on [film jobs](../media/film/README.md#reducing-noise)
filters each shutter sample separately. The EXR contains filtered RGB,
an unfiltered `Raw` layer and the original lighting passes.

On Vulkan devices with hardware ray queries, add `-tags trogon_rayquery`
between `go run` and `./examples/render/prism` to enable the native traversal path.

## Neural texture storage

Use the offline tool to bake a PNG or JPEG and inspect its decoded mips.
Both operations run on the CPU. Use `-linear` when encoding linear data.
By default the tool averages sRGB channels in linear light and stores alpha
as a linear channel. Its size report compares the complete encoded chain
with the raw RGBA8 levels.

```sh
go run ./examples/render/neuraltex -in stone.png -out stone.tntc
go run ./examples/render/neuraltex -in stone.tntc -out decoded.png
go run ./examples/render/neuraltex -in stone.tntc -mip 2 -out mip2.png
```

Use `github.com/trogonengine/trogon/graphics/render/resources/neuraltexture` during asset preparation.
`neuraltexture.Compress(tex)` accepts a `*gfx.TextureData` containing RGBA8
Unorm or sRGB mips. It trains a lossy autoencoder per texture and returns
a byte slice. Budget 532 bytes for the header and shared decoder plus 16 bytes
per 4×4 block at each mip. Small textures may grow.

Choose a decode path based on the device and the size of the asset.

- `r.UploadNeuralTexture(label, data)` expands the image on the CPU before upload.
  Use `neuraltexture.Decode(data)` to inspect the same result without a device.
- `r.UploadNeuralTextureGPU(label, data)` sends the encoded blocks to a desktop
  GPU. One full-screen pass reconstructs each resident mip. Call it between
  frames. The renderer accounts for the temporary storage buffer and skips
  oversized levels before upload. If the GPU path returns `gfx.ErrUnsupported`,
  the application can retry on the CPU. Ray coverage and automatic GI
  retain a CPU alpha plane or a lighting proxy when needed.
- `r.UploadNeuralBaseColor(label, data)` keeps the model and encoded blocks
  in a linear word texture. The fragment shader reconstructs the texels it
  samples, wraps UVs and filters between mip levels in linear light.
  This saves memory at the cost of additional work per fragment. Use the
  handle as `Textures.BaseColor` on built-in PBR or unlit materials.
  Opaque, masked and blended materials can share one texture.
- `r.UploadNeuralMaterial` keeps any subset of five maps compressed in
  their original slots. Each channel keeps its own decoder and UVs.
  Use linear data for normals, metallic-roughness and occlusion. Alpha
  comes directly from the compressed base color.

```go
maps, err := r.UploadNeuralMaterial("stone", render.NeuralMaterial{
    BaseColor: colorData, Normal: normalData, MetallicRoughness: packedData,
    Occlusion: occlusionData, Emissive: emissiveData,
})
if err != nil {
    return err
}
desc.Textures = maps
```

The five handles can be used separately in their original slots and mixed
with ordinary textures. Use one compressed set per material. Destroy each
nonzero texture after its last use. Under tight budgets the renderer
drops top mips across the set.

### Sharing neural samples across fragments

Enable `render.Config.NeuralQuadSampling` to share work on a device
with fragment subgroup operations. The Vulkan renderer checks this
capability when registering the neural shader. Four fragments must
cover the same four magnified texels with matching lane order. Each
lane then decodes one corner. A footprint inside one block also shares
its four latent words. Other footprints, anisotropic taps and special
record formats keep the scalar sampler.

Use `TestNeuralQuad` to compare images, logical loads and GPU time on
the target hardware. Loads count calls to the word reader before
caching. Fewer calls can cost more time on a GPU with fast cache hits.

### Shared decoders for small props

Call `neuraltexture.CompressShared(textures)` with two or more related
RGBA8 images. Load with `r.UploadNeuralShared(label, data)` and use
the returned base colour handles in input order. A single 512-byte
decoder serves the bundle. Each texture keeps its own dimensions,
format and mip count. Destroy handles independently. The bundle remains
resident until its last handle is released. The draw count and per-material
bindings are unchanged. Use `neuraltexture.OpenShared` and `Channel(i)`
to extract individual members.

### HDR neural emission

Encode nonnegative scene-linear RGBA16F data with
`neuraltexture.CompressEmissive`. Supply it as the `Emissive` field
of `render.NeuralMaterial` and set the material's emissive factor.
A power-of-two range spans the complete mip chain. Raster and ray
shaders square the stored colour and restore that range before filtering.
Alpha stays linear. Both CPU and GPU expansion return RGBA16F. The
CPU GI proxy carries the gain separately from its normalized colour.

### Cutout coverage

`neuraltexture.CompressCutout(tex, cutoff)` uses the material's alpha
threshold during training. `CutoutMips` produces the corresponding
uncompressed reference. It preserves supplied RGB levels, fills missing
ones and ranks positive alpha samples to keep the covered area close
to level zero. The smallest mips round to a whole number of texels.
Blocks that would alter alpha use literal records. This can increase
storage for foliage with many fine edges. Filtering and sampler LOD
rounding can still shift individual edge pixels.

### Normal-aware training

Use `neuraltexture.CompressNormals(tex)` with a linear tangent-space
RGB normal map. The loss includes angular error and a specular lobe
sampled at five half vectors. A final search adjusts the eight integer
coefficients in each block after weight quantization. Encoding takes
more CPU time. The file size and runtime shader stay the same.

### Variable bit rates

`neuraltexture.CompressVariable(tex, maxBytes)` includes the decoder and
directory in the budget. Flat, latent and exact 4×4 records cost 8, 20
and 68 bytes respectively, including the directory entry. The encoder
ranks upgrades by squared error saved per byte. Unused budget can remain
when no further upgrade fits or all blocks are exact. Load the result
with the normal neural texture APIs. Page streaming expects fixed records.

### Joint material encoding

Use `neuraltexture.CompressJoint` with a `neuraltexture.JointSource`
and load it with `r.UploadNeuralJoint(label, data)`. Base colour,
metallic-roughness, normal and occlusion must have matching extents,
mip counts and omitted levels. The latter three must be linear. Each
4×4 block costs 40 bytes across four maps. The encoder fits eight common
features from aligned patches and stores a separate decoder per map.
All four handles share the allocation until the last handle is destroyed.
Use `neuraltexture.OpenJoint` and `Channel(i)` to extract a standalone
TNTC chain in the slot order above, starting at zero.

### Streaming compressed pages

Call `r.NewNeuralStream(label, reader, slots)` with a TNTC `io.ReaderAt`
containing a complete power-of-two mip chain. At least one dimension
must exceed 32. Keep the reader open and bind `stream.Texture()` as
base colour. Each fine slot costs 1 KiB, plus a shared decoder, a page
table and six pinned mip levels. The device must support region writes.

Between frames call `stream.UpdateRegions(visible, mip, budget)` with
level-zero texel rectangles for the visible footprints. Split wrapped
regions at the seam. Include the extent of any anisotropic taps. The
stream adds a one-texel filter border and requests the two neighbouring
mips, coarsening when they would exceed capacity. Reads are synchronous.
The budget limits missing pages per call. Repeat while `Pending` is
nonzero. Missing pages sample the pinned root, including in ray hits
and cutout tests. Automatic GI samples that root. Destroy materials
before calling `stream.Close()`.

### Anisotropic neural sampling

Set `Config.MaterialAnisotropy` to 2–16 to cap the number of taps along
the major axis of each pixel footprint. The shorter axis selects mip
levels. When the tap limit is reached, the shader increases the mip
footprint to avoid gaps. The same filter handles cutouts and projected
decals. Zero and one use a single trilinear lookup. Use the one-tap
setting when GPU time is more important than grazing-angle detail.

### Shared neural storage

With ray support enabled, each handle identifies a range of one packed
atlas. The renderer keeps the compressed source on the CPU for atlas
growth. A released range can serve a new map without moving its neighbours.
Growth needs room for a new atlas until outstanding frames retire. The
renderer rebinds existing materials and keeps their word offsets stable.
With `Config.DisableRayTracing`, each handle owns a separate packed
texture and the renderer skips the CPU copy.

Depth, picking, shadows, motion and decal projectors sample the same
packed words as the material. A neural decal uses the projector pass
to avoid baking decoded copies into a decal atlas. Ray metadata stores
a word offset into the same atlas. Alpha and colour share that offset. No RGBA tile or
R8 coverage plane is generated for these handles. Automatic GI, when
enabled, consumes a CPU-only sample grid bounded to 128×128.

| GPU representation for one 512×512 mip chain | Bytes |
| --- | ---: |
| RGBA8 | 1,398,100 |
| Packed model including row padding | 350,192 |

On ray-capable renderers add four bytes per logical handle, atlas growth
space and driver overhead. Very small maps
can grow because the model has a fixed header.

For a base map, try compressed sampling first and handle an
unsupported device separately from malformed input or an allocation error.

```go
tex, err := r.UploadNeuralBaseColor("stone", data)
if errors.Is(err, gfx.ErrUnsupported) {
    tex, err = r.UploadNeuralTextureGPU("stone", data)
}
if errors.Is(err, gfx.ErrUnsupported) {
    tex, err = r.UploadNeuralTexture("stone", data)
}
if err != nil {
    return err
}
material.Textures.BaseColor = tex
```

For foliage, set `material.Alpha = gfx.AlphaMask` and choose
`material.Params.AlphaCutoff` (default 0.5). For translucent surfaces, use
`gfx.AlphaBlend`. Both sorted and order-independent transparency support
compressed sampling. Call `r.PrewarmMaterials()` at a loading boundary to
compile material variants before drawing. Call `DestroyTexture` after
destroying the last material that uses the handle.

Alpha matches the decoded TNTC image. Compression is lossy, so inspect
cutout edges against the original before shipping. Use an RGBA8 path for
custom shaders, surface graphs, pre-lighting decal receivers or hardware anisotropic filtering of RGB.

For large square sRGB maps, use
`virtualtexture.FromNeuralTexture(data, tile, side, repeat)`. The cache borrows
the compressed payload. It reconstructs requested tiles and a one-texel
filter border as pages enter the physical atlas. Keep the payload immutable
while the cache is alive. `neuraltexture.Open` and `Decoder.SampleGrid` expose
the same partial decoding for custom streaming.

## Gaussian splats

Try the preview tool with its built-in trefoil, then load a scene. The camera
frames the visible cloud automatically. Yaw and pitch are in degrees, with Y up.
Use an output path for each angle you want to keep.

```sh
go run ./examples/render/splats -out trefoil.png
go run ./examples/render/splats -in point_cloud.ply -yaw 30 -pitch 12 -width 1280 -height 720 -out cloud.png
go run ./examples/render/splats -in scene.splat -out scene.png
go run ./examples/render/splats -in point_cloud.ply -pack compact.ply -out compact.png
```

Use the matching loader in your game.

```go
cloud, err := render.DecodeSplat(data)
if err != nil {
    return err
}
if err := render.AppendGaussians(packet, cloud); err != nil {
    return err
}
```

Decode once, then append to each fresh packet. The 32-byte `.splat` record
contains little-endian float32 position and linear scale, sRGB RGBA8, and
four biased quaternion bytes in WXYZ order. You can also supply
`[]render.Gaussian` with linear RGB, opacity, and three standard deviations
in metres. The renderer projects each oriented covariance into a screen-space
ellipse, depth-tests it and blends back to front with other transparent
billboards.

For a [3D Gaussian Splatting point cloud](https://github.com/graphdeco-inria/gaussian-splatting/blob/main/scene/gaussian_model.py),
replace `DecodeSplat` with `DecodeGaussianPLY`. The loader accepts vertex-only
PLY 1.0 files in ASCII or binary, in either byte order, with float32 properties.
It reads position, log scale, WXYZ rotation, opacity logits and the three
`f_dc_*` values. The optional `f_rest_*` set must contain 9, 24 or 45 values.
The loader preserves source coordinates. Convert mesh PLYs before import.

The same loader detects [PlayCanvas compressed PLY](https://github.com/playcanvas/splat-transform/blob/main/src/lib/writers/write-compressed-ply.ts). It reads little-endian chunk bounds (12 or 18 floats), four packed words per vertex and optional byte harmonics through degree three. `DecodeGaussianPLY` expands editable CPU data. For rendering, call `id, err := r.AppendCompressedPLY(packet, data)` once. Reuse those billboards and call `r.DestroyTexture(id)` after the last frame. The packed GPU texture holds a 16-byte header, chunk bounds, vertex records and byte harmonics. The vertex shader evaluates the view-dependent lobes. CPU records retain bounds and indices for mixed transparency. On desktop compute devices a complete, unmodified cloud of at least 1,024 nonzero-opacity records can use GPU culling and a stable four-pass radix sort. Each camera builds its own indirect draw and sends no index data from the CPU. Budget about 24 bytes of scratch and output per source splat per camera. The count must fit a 24-bit index, a 16-byte-per-point storage binding and one workgroup per 256 points. Subsets, mixed particles, blended meshes, volumes, disabled culling and devices outside these limits use the CPU path with four bytes per visible index. `render.EncodeCompressedPLY(cloud)` and `splats -pack` export a new file. `splats -resident=false` selects the decoded path for comparison. Pack spatial neighbours together for tighter position and log-scale bounds within each 256-point group. The encoder preserves input order and expects a common harmonic degree. Supply either plain linear colors or white-tinted SH with non-DC coefficients in [−4, 4]. Quantization is lossy.

To author view-dependent color directly, set `Gaussian.SH` to 1, 4, 9 or
16 RGB coefficients ordered by degree and then by increasing order within
each degree. The renderer evaluates the [eye-to-point direction](https://github.com/graphdeco-inria/gaussian-splatting/blob/main/gaussian_renderer/__init__.py)
for each visible splat in each perspective view. Orthographic views use the
parallel camera direction. The decoded sRGB color becomes linear before
multiplication by `Gaussian.Color`. Use white RGB for an untinted cloud.
For a large stationary scene, append once and use `render.NewScene` with
`Scene.UpdateFrame` and `Renderer.RenderScene` to reuse the coefficient arrays.

### Animated splats

Use `render.NewGaussianSequence(keys, period)` to build a clip. Each
`render.GaussianKey` gives the time in seconds, a cloud and one unique,
nonzero ID per splat. Start at time zero. Keep the same IDs throughout
the clip, in any order. Fade absent splats to zero opacity. The sequence
copies its keys and interpolates principal variances in a rotating frame
using shortest-arc quaternion interpolation.

Call `seq.Append(packet, seconds)` with absolute playback time. A period
greater than the last key time closes the loop, including for negative
times. A zero period holds the endpoints. Direct seeks evaluate the
requested time independently of playback history. The renderer tracks
motion by ID in the first key's order and drops history on backward
seeks. Give simultaneously playing clips independent IDs.

### Relightable splats

Set `Gaussian.Material` to a `*gfx.GaussianMaterial` with a world-space normal, linear diffuse reflectance and roughness in [0, 1]. The renderer normalizes the normal and copies the material into the packet. The direct view uses the scene's environment, directional lights and clustered lights at the centre of each splat. Opacity still comes from `Color[3]`. Captured RGB and SH stay separate for traced reflections. Use editable Gaussians for this workflow. The standard compressed PLY writer rejects material fields that the format cannot represent.

### Gaussian reflections and shadows

Set `packet.Environment.RayTracing` on supported devices. The real-time tracer builds a spatial hierarchy over all submitted Gaussian billboards, including off-camera entries. Packed clouds use a second compressed copy in the shared ray buffer. The GPU copies quantized geometry and SH data when the cloud changes. Each packed leaf entry adds a two-word reference. Streaming into a reused texture invalidates the copy. If the scene exceeds the ray buffer limit the renderer falls back to rasterization.

Each reflected segment integrates opacity up to the next surface and evaluates colour along the reflected direction. The nearest eight overlapping splats blend in depth order. Further layers use their combined transmittance and opacity-weighted colour. The sun and moon shadow rays to visible meshes integrate the opacity of the submitted splats. Local shadow rays also include this opacity. Raster shadow maps omit splats. The offline path tracer integrates splats and particle cards except in scenes using the combined participating-media shader.

### Tile ordering

Set `Config.SplatTileSize` to 8 for thin crossing surfaces, or 1 for a per-pixel comparison on small captures. This optional CPU path sorts by the peak density along the centre ray of each tile. A packed instance still reads the original compressed texture. Each overlapped tile adds a vertex record. If the records would exceed 64 MiB per view or the device buffer limit, the renderer increases the tile size. Inputs too large for even one record per splat keep the normal ordering.

Use a single packed cloud or editable Gaussian billboards without custom layers or emitters. Other particles, blended meshes, volumes and order-independent transparency keep their existing paths. Zero, the default, leaves the per-camera sort active.

### Gaussian surface intersections

The fragment shader integrates the visible part of the ellipsoid from the near plane to the opaque surface at each pixel. It reads the same view-distance copy as soft particles. For a large depth span it blends the filtered screen-space ellipse with an exact ray evaluation. An ellipsoid crossing the eye uses a viewport-bounded rectangle and the clipped ray integral. This applies to packed and editable splats. Very large overlapping volumes can increase pixel shading cost.

### Gaussian level of detail

Build a `render.NewGaussianHierarchy(cloud)` once for an editable cloud. After setting every view, call `hierarchy.Append(packet, 1.5)` on each fresh packet. The radius is measured in output pixels on the more demanding axis of the closest view. Zero preserves full detail. Clusters that cross a strong colour edge need to fit inside half a pixel before they can merge. A cluster that crosses the eye plane keeps its children.

Representatives combine the weighted covariance of the ellipsoids with the spread of their centres. This approximates projected opacity. Over the final 20% of the radius interval, parent and child opacity cross-fade. Both levels draw during that transition, so the count can briefly exceed full detail. Different SH degrees or tints keep separate children. This CPU hierarchy owns a copy of the input. To preview it, run `go run ./examples/render/splats -in city.ply -lod-pixels 1.5 -out overview.png` from the repository root.

### Streaming compressed splats

Write an offline cloud with `pages, err := hierarchy.WritePages(writer, 8192)` and retain the returned directory separately. The archive starts at offset zero and contains independent compressed PLY blocks. The runtime needs the directory, including its low-detail previews, and a random-access source such as an open file. The full hierarchy is unnecessary at runtime.

Call `stream, err := r.NewGaussianStream(file, pages, budgetBytes)` between frames. After specifying the cameras, call `stats, err := stream.Append(packet)` once per fresh packet. Submit it before another append, since the next upload can reuse a slot. The stream ranks visible pages by projected size. A single background read validates and builds bounds. Each frame consumes at most one result. The stream discards obsolete requests and draws previews until a page is resident. An I/O error for a selected page returns an error from Append. Call `stream.Close()` before closing the source or renderer.

The budget covers the packed textures. Slots are sized for the largest page, including padding. When other assets leave less video memory than the budget, the stream keeps to the slots that fit, draws previews for the rest and grows again once there is room. CPU previews, one pending read, sorting scratch and visible instances require additional memory. `GaussianStreamStats` reports texture residency, preview count, new uploads and late reads.

Run the GPU checks for PQ, UI brightness, splats, aperture sampling, spectral
transport, neural mip reconstruction, picking, shadows and motion with the
following command.

```sh
GOD3_GFX_BACKEND=vulkan go test -count=1 -v -run 'TestVulkanSurfaceLevels|TestHighEndPixels|TestSpectral|TestReferenceGlass|TestGaussianTwoViews|TestNeuralGPU|TestResidentNeural' .
```
