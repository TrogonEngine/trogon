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
go run -tags trogon_rayquery ./examples/render/rays -scene table -caustics 262144 -dispersion -abbe 12
```

## How it works

1. The renderer picks up to 24 casters: solid glass (`SolidGlass`) and metal with
   a roughness below 0.35, large ones near the eye first. With them come the sun
   and up to four additional sources, ranked by estimated contribution. A sun
   or lamp without `Shadows` shines straight through casters, so it has no
   caustics.
2. A compute pass aims photons at each caster and follows them through up to ten
   faces, until they land on a surface that is neither. Brighter pairs of a
   light and a caster get more photons. Glass that is not a caster, such as a
   window pane between the lamp and the caster, tints them and lets them on.
   Objects outside the [light channels](lighting.md#light-channels) of their
   light neither stop nor receive them.
3. Each photon is drawn as a disc on the surface it hits. The discs' light adds
   up to the photon's, whatever their size.
4. The picture accumulates over up to 64 frames, and over 6 while a light or a
   caster moves. The same holds while an object in the straight way of the light
   to a caster, or within eight radii of the caster, moves, changes its pose or
   its material, or comes and goes, in the picture or outside it. In a still
   scene the discs shrink, so edges get sharper.

It works with raster lighting and with [traced lighting](path-tracing.md). Traced
lighting otherwise lets light pass straight through glass with a tint. For the
casters and lights above, the caustics take the place of that light.
They also take the place of what those casters reflect of these lights onto a
diffuse surface, which full paths would otherwise add a second time.

## Launch budgets

Both renderers estimate which beams can reach the 24 largest visible receiver boxes by apparent size. For a solid refractor the incoming light axis continues through the caster and is tested against padded boxes within the remaining light range. Near misses receive a smaller share. Metal, mesh lights and sky keep their brightness and area estimates. The test cannot predict every curved or reflected beam, so even a missed box retains a share.

Every selected pair receives at least one launch. The shader divides power by that pair's actual count. Workgroups can span pairs and the total matches the rounded budget. A spectral capture assigns whole sets of 16 wavelengths when possible. Smaller budgets rotate partial sets by capture seed across 16 bands.

## Moving caustics

The real-time filter tracks one solid refractor with a sun or local lamp. It projects the previous beam onto the previous receiving plane, accounting for changes in the lamp's direction, distance, aperture position and receiver height. Sliding a flat receiver along its own plane leaves the spot in world space. Up to eight translating receivers among the 24 visible boxes can be tracked. Use stable `Instance.MotionID` values if draw order changes.

Reprojection assumes a locally planar interface. The current 3×3 footprint bounds reused illumination at curved or dispersive edges. A cut, incompatible source, rotation or ambiguous set of moving beams discards history. Where the beams stay in place and only an object in their way, a pose or a material changes, the filter keeps the history within the new light of the neighbouring pixels. Stationary scenes keep the usual long accumulation.

## Indirect views

In `gfx.TracedFull`, the renderer launches photons once before tracing
the view. A compute pass groups the same landings used by the direct
splats into world-space cells. It stores eight count-weighted samples
per cell in the path filter's scratch buffer. A reflected or transmitted
path checks eight neighbouring cells at each diffuse hit. This also
covers receivers outside the camera view. Nearby surfaces with similar
normals can share some light. Very bright foci can show sampling noise.

`gfx.Caustics.IndirectRadius` sets the radius in metres. Zero selects
7.5 cm. A negative value disables the indirect estimate. Views with
fewer than 144 allocated pixels lack space for a group of 64 bins.
Raster and direct-only lighting keep the primary view splats.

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

- Spot and point launches read the projected image along each photon direction. Rectangle and disc sources read it at the sampled position on the emitting surface. Tubes use a projected capsule approximation. A device without room for the ray lighting table uses the mean colour. Changing an image invalidates moving caustic history even when its mean is unchanged.
- Enable `Emissive` or `Sky` on `gfx.Caustics` or `render.ReferenceCaustics` to include luminous rigid or deformed meshes or environment light in the same budget. The mesh distribution weights triangles by area and brightness. The sky distribution mixes a cubemap luminance distribution with uniform directions to include dim regions. Both compete with local lights. Broad skies can require many photons.
- With raster lighting, a lamp's shadow map leaves glass out unless
  `Config.TransparentShadows` is set. Set it, or lamps light the floor behind
  glass twice.
- A solid glass caster above 20 m in radius is subdivided along the
  longest axis of its bounds. Regions in view get priority, with at
  most 24 launch regions shared by all casters. The first interface
  owns each photon even where launch spheres overlap. Large regions
  left at the budget limit can look sparse. Oversized metal casters
  are still skipped.
- Views with multisampling, orthographic views, GLES and the browser have none.

## Offline captures

Set `ReferenceCaustics.Progressive` or Prism's `-progressive` for a stationary multi-pass capture. Pass 1 uses the supplied radius. Pass *n* rebuilds the photon grid and density estimate using the initial radius times *n* raised to −1/6, down to the minimum 0.1 mm. Each pass contributes a normalized estimate with equal weight. At 64 passes the gather radius is half its starting value. The photon budget applies to each pass. Narrower gathers can increase noise on sparse maps. Confidence estimates include the variation introduced by changing bandwidth.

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

The GPU traces photons from the sun and up to four additional sources. The sun and local lights must cast shadows. The CPU groups the hits into world-space cells in launch order.
The GPU then looks them up at diffuse surfaces along camera paths, including
surfaces visible through glass or in a reflection. Each photon contributes
only to its receiving instance and compatible surface normals. Focused
light goes into `Indirect` and therefore into `Beauty`. Only the selected
light and glass pairs lose their straight transmission term. After a diffuse
gather, camera paths leave out what a selected caster reflects of its light.

Spectral paths gather their own wavelength band. The 16 bands share launch
positions, so the same budget covers fewer distinct positions than in RGB.
Each capture rebuilds the map from its seed. No earlier frame is needed.
Allow up to 32 bytes per emitted photon for the trace buffer and about
40 bytes per emitted photon for the grid, plus the CPU copy and sorting
space. Both GPU buffers must fit the device's storage binding limits.

For a narrow streak such as the focus of a cylindrical lens, set
`ReferenceCaustics.Elliptical` or pass `-elliptical` to the prism demo.
The CPU estimates the two main directions of spread from deposits on
the same receiver and wavelength band. The long radius stays fixed.
The short radius can shrink to one quarter, with a matching increase
in density to preserve flux. Sparse and round neighbourhoods keep discs.
This adds eight bytes per landed photon to the sorted grid and a CPU
pass over at most 48 samples from each of eight adjacent buckets.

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

For single-pass maps of up to 8,192 photons, a final pass at one-pixel
spacing reduces residual noise between the wider taps. It runs only
when the projected footprint supported at least one wider pass. The
same receiver, material and confidence checks apply at every spacing.
The final pass estimates the distance over which the flux gradient
changes by one standard deviation. A short distance relative to the
gather radius reduces the exchange across a narrow focus. At up to
1,024 photons direct receivers also use a footprint one eighth narrower.
Receivers reached through glass or mirrors retain the wider support.

The filter keeps separate flux, variance, receiver ID, position, normal,
albedo and path length for the first two distinct diffuse receivers in
each pixel. Direct and secondary paths to the same instance are distinct.
It matches receiver IDs across neighbouring pixels even if the paths
arrived in a different order. Secondary receivers farther apart than three
gather radii cannot exchange light. Further receivers remain in the ordinary
path estimate. Very sparse caustics can still show spots. Increase the
photon count or use several independent passes for those cases.

The same caster, radius and source limits apply as in real time. Light paths
stop after ten interactions. The gather estimates diffuse illumination over
a finite area. Narrow features can blur and sparse regions can show noise.

### Frosted surfaces

Traced glass and photon paths can meet several GGX facets at the same
interface before escaping. Each encounter picks reflection or transmission
by Fresnel probability. A rough sheet has a flat back face. Internal
reflections there add both travel legs to the absorption distance. After
16 encounters the shader approximates the remaining directions with a
cosine distribution on the exit side. Polished sheets keep the analytic
two-face solution. The launch roughness limit still applies to casters.

### Beams in fog

Set `ReferenceCaustics.Beams` with a participating volume in an offline
capture. The prism command accepts `-beams`. Each photon contributes its
last free segment after a reflection or refraction, up to the next surface
or the volume boundary. A beam can be visible even when it misses the floor.
The renderer integrates the photon power along this segment into a 32³
grid per volume. Scattering uses local density, albedo, phase and extinction
towards the source. Crossing beams share an average direction and distance.
Features narrower than one cell can blur. Storage costs 40 extra bytes per
launched photon and 512 KiB per volume. A view without volumes skips both.

### Comparing low photon counts

```sh
GOD3_GFX_BACKEND=vulkan go run -tags trogon_rayquery ./examples/render/prism -demo -single -width 960 -samples 256 -photons 8192 -abbe 11 -out preview.png -raw raw.png
```

The demo includes a two-joint luminous ring, a compressed neural backdrop and clear and frosted glass. Omit `-single` to show raw and filtered views side by side. The filter uses a narrower diffusion radius for single-pass maps with up to 8,192 photons. The symmetric exchange preserves total flux. The reference output remains unfiltered. The demo widens its initial gather at low budgets to account for the 16 wavelengths that share each launch. The separate high-sample capture uses `-samples 192 -passes 4 -photons 131072`.
