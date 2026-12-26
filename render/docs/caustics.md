# Caustics

`Environment.Caustics` shows the light that glass and polished metal focus on
other surfaces. It is off by default and then costs nothing.

```go
packet.Environment.RayTracing = true
packet.Environment.Caustics = gfx.Caustics{Photons: 1 << 17}
```

`Photons` is the budget per view and frame, up to 1<<20. `Strength` scales the
result for looks. `Dispersion` splits white light in glass that has an Abbe
number: a prism in the sun then throws a rainbow. `Renderer.CausticsActive(view)`
reports whether the last frame traced any.

```sh
go run -tags trogon_rayquery ./cmd/rays -scene table -caustics 262144 -dispersion -abbe 12
```

## How it works

1. The renderer picks up to 24 casters: solid glass (`SolidGlass`) and metal with
   a roughness below 0.35, large ones near the eye first. With them come the sun
   and up to four additional sources, ranked by estimated contribution.
2. A compute pass aims photons at each caster and follows them through up to ten
   faces, until they land on a surface that is neither. Brighter pairs of a
   light and a caster get more photons.
3. Each photon is drawn as a disc on the surface it hits. The discs' light adds
   up to the photon's, whatever their size.
4. The picture accumulates over up to 64 frames, and over 6 while a light or a
   caster moves. In a still scene the discs shrink, so edges get sharper.

It works with raster lighting and with [traced lighting](path-tracing.md). Traced
lighting otherwise lets light pass straight through glass with a tint. For the
casters and lights above, the caustics take the place of that light.

## Accuracy and cost

`TestCausticMirror` compares the light a flat mirror adds to a floor with the
analytic value: within 2% for the sun and 5% for a spot light. In
`TestCausticGlass` a ball keeps the total light on the floor within 2%.

At 1920 x 1080 on an RTX 3070 Ti, in the table scene with three casters, the
sun and a spot light:

| Photons | Raster lighting | Traced lighting |
| --- | --- | --- |
| 65,536 | +0.5 ms | |
| 262,144 | +0.7 ms | +1.0 ms |

Memory is 32 bytes per pixel and 32 per photon, or 75 MB with 262,144 photons,
and 8 bytes per pixel more with raster lighting.

## Limits

- Only surfaces seen directly show caustics. Reflections, and views through
  glass, do not.
- Rectangle and disc sources sample their surfaces. Tubes use a projected capsule approximation. Custom light images are approximated by their mean emission.
- Enable `Emissive` or `Sky` on `gfx.Caustics` or `render.ReferenceCaustics` to include luminous rigid or deformed meshes or environment light in the same budget. The mesh distribution weights triangles by area and brightness. The sky distribution mixes a cubemap luminance distribution with uniform directions to include dim regions. Both compete with local lights. Broad skies can require many photons.
- With raster lighting, a lamp's shadow map leaves glass out unless
  `Config.TransparentShadows` is set. Set it, or lamps light the floor behind
  glass twice.
- Casters larger than 20 m in radius are skipped: their photons would be too
  sparse.
- Views with multisampling, orthographic views, GLES and the browser have none.

## Offline captures

Use `ReferenceSettings.Caustics` for a single capture or `film.Job.Caustics`
for a sequence. These settings are independent of `Environment.Caustics`,
which controls the real-time image and the optional raster pass.

```go
frame, err := r.TraceReference(ctx, packet, render.ReferenceSettings{
    Spectral: true, Samples: 64, Bounces: 6, Seed: 37,
    Caustics: render.ReferenceCaustics{Photons: 1 << 18, Radius: .05},
})
```

Zero photons disables the map. Use 256 to 1,048,576 photons in multiples
of 64. The radius is in metres and defaults to 5 cm. A smaller radius
sharpens the focus and needs more photons for a smooth result.

The GPU traces photons from the sun and up to four additional sources. Local lights must cast shadows. The CPU groups the hits into world-space cells in launch order.
The GPU then looks them up at diffuse surfaces along camera paths, including
surfaces visible through glass or in a reflection. Each photon contributes
only to its receiving instance and compatible surface normals. Focused
light goes into `Indirect` and therefore into `Beauty`. Only the selected
light and glass pairs lose their straight transmission term.

Spectral paths gather their own wavelength band. The 16 bands share launch
positions, so the same budget covers fewer distinct positions than in RGB.
Each capture rebuilds the map from its seed. No earlier frame is needed.
Allow up to 32 bytes per emitted photon for the trace buffer and about
40 bytes per emitted photon for the grid, plus the CPU copy and sorting
space. Both GPU buffers must fit the device's storage binding limits.

With `DenoisePasses: 1` the camera paths share a single map. The filter
separates the first diffuse gather from the rest of the indirect light.
This includes paths through glass and off fully metallic mirrors with
roughness up to .35. It estimates noise from squared photon contributions
and uses the projected gather radius to limit how far light can move.
Pairs of compatible pixels exchange equal amounts of light. Where the
signal is strong relative to the noise, less light moves out of the focus.
The filter rejects changes in object, layer count, surface orientation and albedo,
and keeps disconnected surfaces apart. The raw lighting channels are
unchanged.

For indirect views the filter follows the strongest path's receiver ID,
position, normal, albedo and path length. Secondary receivers farther
apart than three gather radii cannot exchange light. A pixel mixing
several reflected objects has just one such guide. Very sparse caustics
can still show spots. Increase the photon count or use several independent
passes for those cases.

The same caster, radius and source limits apply as in real time. Light paths
stop after ten interactions. The gather estimates diffuse illumination over
a finite area. Narrow features can blur and sparse regions can show noise.

### Comparing low photon counts

```sh
GOD3_GFX_BACKEND=vulkan go run -tags trogon_rayquery ./render/cmd/prism -demo -single -width 960 -samples 256 -photons 8192 -abbe 11 -out preview.png -raw raw.png
```

The demo includes a two-joint luminous ring, a compressed neural backdrop and clear and frosted glass. Omit `-single` to show raw and filtered views side by side. The filter uses a narrower diffusion radius for single-pass maps with up to 8,192 photons. The symmetric exchange preserves total flux. The reference output remains unfiltered. The demo widens its initial gather at low budgets to account for the 16 wavelengths that share each launch. The separate high-sample capture uses `-samples 192 -passes 4 -photons 131072`.
