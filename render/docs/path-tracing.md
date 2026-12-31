# Traced lighting

`Environment.LightTracing` traces the light of each pixel instead of drawing it.
It is off by default and then costs nothing.

```go
packet.Environment.RayTracing = true
packet.Environment.LightTracing.Mode = gfx.TracedFull // or gfx.TracedDirect
```

- `TracedDirect` traces the sun, the moon and the lamps that reach visible surfaces. Each
  pixel picks among all lamps of the packet, up to 4096, so many lamps with
  shadows cost little more than a few. Ambient light and reflections stay as
  they were.
- `TracedFull` path traces the whole picture: direct and bounced light,
  reflections, glowing surfaces, sky and glass. It replaces screen-space and
  probe light, traced reflections and pixel GI.

`Renderer.LightTracingActive(view)` reports what the last frame did. The raster
lighting stays while the pipelines are being built, and for good where the mode
cannot run: without ray tracing, with multisampling, on
GLES and in the browser. Hardware ray queries (build tag `trogon_rayquery`,
`Config.HardwareRayQueries`) are used when available and not required.

Try it:

```sh
go run -tags trogon_rayquery ./examples/render/rays -scene gallery -light full
go run -tags trogon_rayquery ./examples/render/rays -scene market -light direct -lamps 800
```

## Orthographic cameras

Use an orthographic reverse-Z projection for a parallel view. Each pixel
starts at a separate position on the camera plane. The surface shader,
mirror reflections and Pixel GI use that pixel's eye position too.
Filter tolerances and
surface offsets depend on the image's world-space height so they stay
constant when the camera backs away. Switching between perspective and
orthographic projection starts a new lighting history.

`TraceReference` also supports parallel views. It unprojects the pixel
centre for guide layers and subpixel positions for the beauty pass.
Panoramas and simulated lenses require a perspective camera.

## How it works

1. A raster pass stores each pixel's material at full texture detail.
2. `cs_direct` finds the light that arrives straight from the sun,
   the moon and one lamp.
   `cs_path` follows one path further.
3. `cs_accumulate` blends the samples with the pixel's history. Reflections
   follow their mirror image. A difference that noise cannot explain, or a lamp
   that was switched, shortens the history.
4. Five filter passes smooth each pixel over its own surface, guided by the
   variance left (Schied et al. 2017).
5. A fullscreen pass multiplies the light by the surface's colour and adds it to
   the picture, so texture detail is never blurred.

## Separate glass histories

Set `LightTracing.SplitGlass` or pass `-split-glass -light full` to the
rays demo. At the first glass face, two camera paths carry the Fresnel
shares of transmitted and reflected light. The filter stores their RGB
values, moments, ages, endpoint distances and receiver identities separately.
A pane and an object seen through it can move independently. Reflections
mirror the endpoint motion relative to the pane. This approximation works
best on flat, polished glass. While neither the camera nor anything seen near
a pixel moves, the pixel keeps its history on glass of any shape and roughness.

Use stable `MotionID` values for moving parts. Untagged objects are matched
by packet position, mesh, submesh and material. Skinning and morph changes
discard the estimate. Previous rigid poses share unused space in the light
table, up to 1,260 poses with no lamps. Unmatched hits start fresh.

## Newly visible surfaces

Set `LightTracing.Reveal` or pass `-reveal -light full` to the rays demo.
Each new opaque pixel can use two indirect paths during its first five
frames. Its partner must have at least 12 frames of lighting on a rough
surface with matching geometry and material. The partner keeps its old
estimate without incrementing its age. Pairings rotate each frame.

Each extra path replaces one skipped path. Bounce counts and execution
time can still vary. A camera cut or lamp change suspends redistribution.
In the moving-column test this reduced the mean of the first five RMS
errors by 29.3% in the revealed region and increased it by 3.2% elsewhere.

## Choosing among many lamps

Reservoirs hold one lamp and one point on it (Bitterli et al. 2020). Each pixel
draws eight candidates by power, keeps one, checks that it is visible, and then
combines it with the reservoirs of the last frame at the same place and at two
places near it. The weights count only reservoirs that could have held the
sample, shadows included, so a still scene has no bias. The older surfaces are
tested against the present scene: after something moves, the first frames can be
slightly off.

`TestReservoirMean` compares the mean of 3000 frames with every lamp evaluated
at every pixel, for 160 lamps: 0.4% apart. Reuse cuts the error of a single
frame from 1.06 to 0.45. `LightTracing.NoReuse` turns it off.

## Reusing diffuse paths

Set `LightTracing.IndirectReuse` or use `rays -light full -indirect-reuse`.
An opaque receiver that draws a diffuse bounce can also replay a sample
from the previous frame. The reservoir picks among the reprojected pixel
and seven neighbours after checking depth, normals and the receiver plane.
The score favours bright paths and gives dark paths a nonzero chance.
The reciprocal selection probability corrects the contribution.

The shader maps the selected cosine sample into the current surface's
tangent frame and retraces it. Visibility and the rest of the path use the
current scene. It only stores fresh scores, so replayed samples cannot
keep circulating. Budget eight extra bytes per traced pixel and up to
one extra path. `NoReuse` still controls direct light independently.

## Guiding diffuse paths

`LightTracing.Guiding` or `rays -light full -guiding` learns a bright
world-space point from first diffuse bounces. Nearby receivers on the
same surface can aim at that point. A score decays by 15% per frame.
With a guide, half the samples use a narrow cone around this direction
and half keep the full cosine distribution. Both use the mixture density.
Without a guide, every diffuse path uses the cosine distribution.

This costs 16 extra bytes per traced pixel. The guide is attached to
visible surfaces and expires on camera cuts. It can be combined with
indirect reuse. Only cosine draws enter the replay reservoir.

## The network

`LightTracing.Neural` replaces the five filter passes with a trained network. It
is optional: it cleans up noise better, above all within the first frames, in
glass and where many lamps shine, but takes longer.

A network of 2866 weights (11 KB) looks at each pixel and its eight neighbours.
For each of five filter passes it chooses how strongly differences in brightness
and in four learned features stop the smoothing. It cannot invent detail: every
pixel stays an average of traced samples from its own surface. The idea is from
Isik et al. 2021, *Interactive Monte Carlo Denoising using Affinity of Neural
Features*.

Measured against the reference tracer on ten scenes outside the training set:
the four of `cmd/rays` and six random rooms. PSNR is taken after a tone curve,
higher is better.

| Frames gathered | Filter | Network |
| --- | --- | --- |
| 1 | 30.3 dB | 32.4 dB |
| 4 | 32.9 dB | 34.6 dB |
| 16 | 34.1 dB | 36.6 dB |
| 48 | 36.5 dB | 37.6 dB |
| 24, moving camera | 34.4 dB | 34.9 dB |

Over all 50 cases PSNR rises from 33.6 to 35.2 dB, structural similarity from
0.907 to 0.926, and relative squared error falls from 0.023 to 0.018. The network
has the higher PSNR in 47 cases and the lower relative error in 43. It gains
nothing where glass or many small lamps meet a moving camera: there its relative
error is a little higher (0.27 against 0.26 in `optics`, 0.036 against 0.029 in
`market`). The six rooms come from the same generator as the training rooms, with
other seeds. The pictures were 480 x 270, one room 200 x 112, and
anti-aliasing was off.

At 1920 x 1080 it costs 2.6 to 4.7 ms more than the filter, and 36 bytes per
pixel. It reads `Environment.Exposure` to judge what is bright, so with automatic
exposure that value should be near the usual one.

Package `pathdenoise` holds the weights and a trainer in plain Go. The training
pictures are 200 random rooms, whose answers come from the reference tracer. None
of the scenes above is among them. To make the weights again (about 20
minutes of rendering and 25 of training) and to judge them:

```sh
go run -tags trogon_rayquery ./examples/render/rays -train pathdenoise/weights.bin
go run -tags trogon_rayquery ./examples/render/rays -judge -rooms 6 -width 640 -height 360
```

The pictures take 2.1 GB and stay in the folder that `-pairs` names, so an
interrupted run goes on where it stopped. The rounding of another GPU or
processor gives slightly different weights.

## Accuracy and cost

With a long history and enough bounces the picture settles within 1% of the
reference tracer (`ReferenceSettings.Scene`) in total and 1.5% over small
blocks. `TestPathReference` and `TestPathGlass` check this.

GPU time of the mode at 1920 x 1080 on an RTX 3070 Ti with hardware ray queries,
and of the whole frame:

| Scene of `cmd/rays` | Mode | Traced light | Frame | Raster frame |
| --- | --- | --- | --- | --- |
| gallery: sun, 2 lamps, glass | direct | 9.3 ms | 17.5 ms | 8.9 ms |
| gallery | full, 3 bounces | 22.4 ms | 23.4 ms | 8.9 ms |
| market: 480 lamps | direct | 6.0 ms | 23.8 ms | 25.6 ms |
| market | full, 3 bounces | 9.6 ms | 10.9 ms | 25.6 ms |

The raster frames include traced ambient occlusion and reflections, which
`TracedFull` does not need. Memory is 128 bytes per pixel: 265 MB at 1920 x 1080.

## Visible area lights

Enable `LightTracing.VisibleLights` in full mode (`rays -light full -visible-lights`)
or `ReferenceSettings.VisibleLights` for the reference tracer. Camera rays,
glass paths and sharp reflections can hit rectangles, discs and capped tubes
directly. A projected image appears on the emitting face. A glossy path
that samples the shape skips the corresponding analytic specular term.
Diffuse and rough surfaces keep the analytic lighting.

This adds a search over the lights. Their shapes do not cast geometric
shadows or write raster depth for later transparency. Leave this off for
scenes that already use glowing meshes to represent their lamps.

## Large views

When the path buffer exceeds the device's allocation or storage binding
limit, the renderer divides it into horizontal bands. Each band traces
56 extra rows at internal edges for denoising and reservoir reuse. The
resolve writes each output row once. Rays, raster lookups and random
sequences use coordinates in the full view. Reprojection outside a
band's overlap starts fresh history.

With a 256 MiB binding limit, a 3840 × 2160 view padded to 2176 rows uses
five path buffers of 242,035,072 bytes each. Allow about 1.13 GiB in total
for these buffers, plus the raster targets, scene and optional neural
filter. Tiling increases total memory and tracing work. Very small limits
that cannot fit 168 rows still leave large views on raster lighting.

## Limits

- Materials with `NoCastShadows` let traced light pass, so a bulb can surround
  its lamp. Mirrors and bounced light still see it.
- One path per pixel is noisy. Light needs about half a second to settle after
  a cut, and glass stays grainy while the camera moves.
- With temporal anti-aliasing the lighting history of opaque surfaces also
  follows moving and bending objects. Give each moving part a stable
  `MotionID`, and change it when the part jumps elsewhere. Without one,
  history follows only the camera. The split glass mode can also follow the
  rigid objects seen through or reflected by a pane.
- Paths see each instance's material and textures, but not custom shaders, whose
  surfaces keep their raster lighting. Secondary paths sample coverage
  on ordinary blended surfaces and integrate billboard and Gaussian splat
  radiance. The raster pass still draws camera-visible particles and
  ordinary blends. The reference camera includes these effects except
  in the combined participating-media shader. Use
  `Renderer.SnapshotMeshEmitters` before a real-time render to include
  analytic mesh particles in the geometry seen by rays.
