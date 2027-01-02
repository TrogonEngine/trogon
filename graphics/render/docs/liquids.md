# Liquids

A liquid is tens of thousands of particles that keep their distance, drawn as one smooth surface. Use it for what splashes, pours or fills a small pool. The [ocean](coast.md) and [surface water](simulation.md#storms-and-retained-surface-water) are for large, flat water.

```go
pool, err := r.NewLiquid(render.LiquidConfig{
    Min: mgl32.Vec3{-1.5, 0, -1}, Max: mgl32.Vec3{1.5, 2, 1}, // walls and floor
    Spacing: .04, Particles: 40000,
})
if err != nil { return err } // gfx.ErrUnsupported without desktop compute

// Once for each tick, between frames:
err = pool.Step(render.LiquidStep{
    Seconds: 1. / 60,
    Sources: []render.LiquidSource{{Position: spout, Velocity: mgl32.Vec3{0, -.2, 1.5}, Radius: .1}},
    Shapes:  []render.LiquidShape{{Type: render.LiquidSphere, Center: ball, Radius: .3, Velocity: speed}},
})

pool.Append(packet) // for each frame that shows it
```

Close it when the level ends.

## What it collides with

The box of the liquid is solid. With `Open` only its floor is, and what crosses the sides is gone. Up to 16 spheres, boxes and capsules may move between steps. Give them their velocity, or the liquid only notices where they are. A shape with `Drain` takes liquid away.

For ground of any form, pass a `Field` of signed distances when creating the liquid. `NewLiquidGround` samples a height function and `NewLiquidField` a distance function. A field does not move. Something thinner than one spacing may let particles through.

`Blocks` adds a box of liquid at once, for a wave or a tank that is already full.

## Choosing the numbers

`Spacing` decides both the detail and the cost: half the spacing takes eight times the particles. A cubic metre at .05 m is 8,000 of them. A particle takes 112 bytes, and all liquids share `Config.VolumeMemory` with [volumes](volumes.md). When the liquid holds `Particles`, further ones are lost, so give a tap that runs forever a drain.

More `Substeps` keep fast water from passing through things. More `Iterations` keep deep water from sinking into itself. `Viscosity` near 1 makes syrup.

`Look` holds the colour. `Absorption` tints by depth, `Scatter` makes the liquid milky, and `Foam` in the configuration sets how easily fast water turns white. The renderer draws up to four liquids in a frame.

### Bubbles and wet edges

Set `LiquidConfig.Bubbles` to a capacity up to `Particles`. Zero leaves entrainment off. Jets that slow down when they hit water entrain air. The bubbles use separate positions and velocities, so they add no water mass. They drift with the flow, rise under buoyancy, and burst into foam at the free surface. They scatter light through the liquid without adding to its projected thickness. Air slots are recycled and any excess births are dropped. Each slot takes 36 bytes plus 32 on an asynchronous queue, with four bytes per water particle for burst counts and eight bytes for counters.

Set `CapillaryLength` in metres to enable a meniscus. The solver applies a contact force parallel to the wall, using the surface normal estimated from nearby particles. `ContactAngle` is measured through the liquid in degrees. Values below 90 pull the surface up a wettable wall. Values above 90 push it down. The scale is capped at two particle spacings. Contact lines much smaller than the spacing are approximate. The fountain scene uses both effects.

## Reading the surface

A game can ask where the surface is, for a boat, a sound or a splash:

```go
points := []mgl32.Vec2{{boat[0], boat[2]}} // X and Z in the world
tops := make([]render.LiquidSurface, len(points))

// Between frames:
if ready, err := pool.PollSurface(tops); err != nil {
    return err
} else if ready && tops[0].Wet {
    lift(boat, tops[0].Height, tops[0].Velocity)
}
_, err = pool.RequestSurface(points) // false while an answer is on its way
```

A request takes up to 256 points, or `Particles` if that is less. Nothing waits for the GPU: the answer comes a few frames later, in the order of the points, and describes the step before the request. `Height` is the top of the highest particle there and `Velocity` that of the particle. Two runs may differ a little, so keep game rules that must repeat away from it.

## Water that rays can hit

Rays and photon [caustics](caustics.md) do not see particles. For a pool, call `AppendTraced` in place of `Append`:

```go
traced, err := pool.AppendTraced(packet) // once for each packet, between frames
```

It draws the surface as a closed mesh of solid glass with the refraction of water. The mesh has up to 16 × 16 points with one height at each, and a flat bottom at the floor of the liquid's box. It shows no drops, foam or overhangs, and where one corner of a cell is dry the whole cell is. Until the first answer arrives, the call draws the ordinary liquid and returns false. It needs `Config.DisableRayTracing` off.

Both calls need a device that reads buffers back beside the frame, and return `gfx.ErrUnsupported` elsewhere and with `Config.AsyncCompute`.

## How it works

The simulation follows position based fluids (Macklin and Müller 2013). Walls count as if they were full of liquid, so the surface next to them stays level. In the tests a pool sloshes at the period that wave theory gives for its size.

Drawing takes the nearest depth of the particles as spheres, smooths it with a filter that keeps edges (Truong and Yuksel 2018), and shades the result: it bends and dims a copy of the scene, and reflects geometry, the sky, the sun and local lights. A ray first marches against the opaque snapshot. At the edge or on a miss it queries a world-space triangle hierarchy, then the environment. The water normal uses a centred gradient up to 12 pixels across each side on continuous sheets to suppress particle-scale sparkle. A thin sheet uses the depth of its chord-weighted centre and filters thickness across one particle spacing.

When the camera enters the liquid, the shader estimates immersion from local particle density and integrates the path to the exit or the nearest solid. It reverses the refraction ratio at the exit and handles total internal reflection. With sun shadows enabled, a 512 × 512 light-space map stores water thickness and mean depth. This dims a directional share of the scene colour according to absorption. The surface writes depth, so glass, smoke and particles sort against it, and [mirrors and portals](mirrors-and-screens.md) show it.

`go run ./examples/render/water -scene 02-liquid` draws a fountain and a breaking wave. With room for 80,000 particles, on an RTX 3070 Ti at 1920x1080, a step takes about 2.3 ms and drawing 1.5 to 1.7 ms.

### Reflected flames

The liquid pass runs before transparent volumes, so the opaque snapshot cannot contain a flame. When a frame includes volumes, the liquid shader also reads the active volume pool and its light grids. It marches the reflected ray up to the nearer of the screen-space and world-space hits. The same integration used for traced rays accumulates emission, scattering and extinction through overlapping volumes, including volumes outside the camera view. The fire lights illuminate suspended particles. Only the volume contributes the flame's specular image.

`gfx.Liquid.ReflectionSamples` accepts 1, 4 or 8 rays per pixel or `gfx.AdaptiveReflectionSamples`. Zero selects one. With four or eight rays, the shader intersects each subpixel view ray with the local water plane and limits displacement to half a particle radius. Each reflection tests visibility independently and starts its volume march at a different depth within the first step. The shader averages the results in linear HDR before applying Fresnel.

Adaptive sampling traces one ray over smooth reflections, four near a contrast edge or broad volume, and eight when a narrow emitter overlaps the pixel footprint. The footprint includes the shift along the water plane and the roughness cone. A thin emitter can trigger extra rays even when the centre ray misses. Sparse grids use bounds around occupied cells. Several jets sharing a wide grid can still receive only four rays.

Set `Config.LiquidReflectionHistory` to a weight up to 0.95 or try `-scene afterglow -reflection-history 0.78` in the water demo. The default is zero. With one visible liquid and an emitting volume, the renderer estimates the previous reflected position from the nearest emitting grid along the centre ray, its previous transform and the velocity of the water. It rejects incompatible depth, sudden colour changes and lost highlights. A camera cut, skipped frame or resize discards history. Crossing flames can reduce the benefit because the position estimate uses one grid.

The option adds two full-resolution RGBA16F history targets and replaces the R8 coverage target with RGBA16F for water motion. Async compute also saves the velocities of the two displayed particle buffers, adding 32 bytes per particle.

Inside a single sparse emitting grid, adaptive rays skip empty bricks. They take shorter steps in bricks with large heat, density or emission changes. The upper byte of each uploaded brick index holds this variation. It costs no additional grid storage. Live smoke and overlapping volumes keep the uniform march.

The step count follows the finest active grid, capped at 160 per interval containing an emissive volume and 48 otherwise. Roughness spreads the sample directions and attenuates the volume contribution. Thin features and the edges of turbulent water can still lose detail. Frames without volumes use the original liquid layout.

### Animated Afterglow

The brazier injects heat and fuel at seven sites in a 128³ GPU smoke simulation. The solver advances at 60 ticks per second. Its density and temperature fields drive both the visible fire and the reflected rays. The grid stays anchored to the plinth. The fuel rates also drive a warm area light, and small embers rise through the plume.

The demo warms the fire for 100 steps before tick zero. Repeating a tick while pipelines settle leaves both fire and water still. Rewinding restarts the solver for the second still. The sequence mode lets the pool settle for 90 ticks and saves one 1920×1080 PNG per tick, starting with `05-afterglow-000000.png`. To record five seconds and play them at normal speed, run the following commands from the repository root.

```sh
go run ./examples/render/water -scene afterglow -frames 300 -multiple-scattering -reflection-history 0.75 -out pictures/live
ffmpeg -framerate 60 -i pictures/live/05-afterglow-%06d.png -frames:v 300 -c:v libx264 -crf 16 -pix_fmt yuv420p -movflags +faststart afterglow.mp4
```

Without `-frames`, the demo saves two 2560×1440 views side by side. The separate `-compare-reflections` benchmark holds a sparse 256×288×128 reference volume fixed to isolate ray sampling. It tests sparse brick traversal and excludes live combustion.

## On a second queue

With `Config.AsyncCompute` the steps run on the second compute queue of the card, beside the drawing of the frame. The liquid is then drawn one frame late, and each particle takes 144 bytes. It needs `gfx.FeatureAsyncCompute`, which today is Vulkan on cards with such a queue. Elsewhere the option changes nothing.

Expect little. On an RTX 3070 Ti at 1920x1080, a scene with 227,000 particles took 8.8 ms from frame to frame instead of 9.1 ms, and 18.9 instead of 19.4 ms at 3840x2160. The step and the drawing compete for the same memory and arithmetic units, so each gets slower while they overlap. The option is off by default for that reason. `go run ./examples/render/devicefeatures -scene async-compute -time` measures your card.

Run `go run ./examples/render/water -scene afterglow -out pictures` to compare the same flame and pool. The right-hand view enables fire shadows on the colonnade and places lit blue panels above the camera frustum. Their reflections are visible in the pool. Afterglow uses adaptive sampling by default (`-reflection-samples -1`). Use `1`, `4` or `8` for a fixed count. Use `-time` to measure simulation and rendering together on your device.

For a controlled comparison run `go run ./examples/render/water -compare-reflections -out pictures`. The demo settles the pool once, freezes the particle positions and camera, and disables temporal anti-aliasing. In `05-afterglow-reflections.png` the left view uses one ray and the right uses the requested count. With `-reflection-samples 1` the two views should match. This mode only captures stills.

## Waterline and off-screen geometry

The nearest sphere pass stores fractional pixel coverage in an R8 target.
At a silhouette the surface pass blends the rim with the background. It
keeps the original depth and uses full coverage where adjacent particles
continue the surface. The estimate uses projected radius and separation
from solid depth. It cannot recover a droplet missed by all pixel centres.

Off-screen rays use the current joint palette, active morphs, wind and
streamed vertex positions. A changed compute cloth requires one readback
of its submitted vertex buffer. The table keeps the closest triangle bounds
to the liquid domain centres and volume origins when the scene exceeds the
budget. The selection considers individual triangles even for very large
meshes.

The renderer writes the table again only where something changed. What moved
in the last half second has a tree of its own, so a walking character does
not cost the work for the room around it. In a scene over the budget, moving
parts get at least a quarter of the table if they need it. On an Intel
i7-12700 with a full table, a frame without motion takes 1 µs of processor
time, one moving object of 4,900 triangles 1.8 ms and a new table 22 ms.
That is also the cost when an object starts to move. A change of the sun or
of the sky light writes the colours again, in 12 ms.
`Renderer.WorldTraceStats` counts the triangles, those left out, and those
sorted in the last frame.

The shared lighting table holds up to 64 filtered 128×128 base colour and
emission maps (4 MiB when allocated). Material UV selectors work independently.
Alpha tests compare filtered base alpha times material and instance opacity
to the cutoff. Both reflected hits and fire visibility rays follow the holes.
When no map is left for a cutout, each of its triangles gets a mask of 8 × 8
cells instead.
Off-screen lighting includes material factors, emission, ambient intensity
and directional diffuse light.

## Limits

- Fire and water share a table of up to 65,536 opaque or alpha-tested triangles, 14 MB once a scene needs it. It requires desktop compute, buffer readback for the initial table growth and mesh BVHs. Leave `Config.DisableRayTracing` off to build those BVHs. The camera does not need to enable full-scene ray tracing.
- Blended surfaces and missing geometry are skipped. Distant regions can disappear under budget pressure. The tile pass uses the pinned virtual root and falls back to material factors for resident neural maps and excess images. Local light detail, procedural masks and secondary reflections need an on-screen hit.

- It needs compute on Vulkan, DirectX 12 or Metal. Browsers and the software backend report `gfx.ErrUnsupported`.
- Liquids need a perspective view. An orthographic one draws their surface in the wrong place.
- Nothing floats by itself. Two runs may differ in small drops: do not use a liquid for game rules.
- The sun shadow estimates the direct share of the scene colour. Separate streams on one light ray share one interval. Caustics and ray-traced hits need `AppendTraced`.
- Separated drops retain their own silhouettes. Multiple disconnected volumes along a camera ray can distort the estimated underwater exit.
