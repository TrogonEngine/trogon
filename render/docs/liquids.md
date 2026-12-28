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

## How it works

The simulation follows position based fluids (Macklin and Müller 2013). Walls count as if they were full of liquid, so the surface next to them stays level. In the tests a pool sloshes at the period that wave theory gives for its size.

Drawing takes the nearest depth of the particles as spheres, smooths it with a filter that keeps edges (Truong and Yuksel 2018), and shades the result: it bends and dims a copy of the scene, and reflects geometry, the sky, the sun and local lights. A ray first marches against the opaque snapshot. At the edge or on a miss it queries a world-space triangle hierarchy, then the environment. The water normal uses a centred gradient up to 12 pixels across each side on continuous sheets to suppress particle-scale sparkle. A thin sheet uses the depth of its chord-weighted centre and filters thickness across one particle spacing.

When the camera enters the liquid, the shader estimates immersion from local particle density and integrates the path to the exit or the nearest solid. It reverses the refraction ratio at the exit and handles total internal reflection. With sun shadows enabled, a 512 × 512 light-space map stores water thickness and mean depth. This dims a directional share of the scene colour according to absorption. The surface writes depth, so glass, smoke and particles sort against it, and [mirrors and portals](mirrors-and-screens.md) show it.

`go run ./cmd/water -scene 02-liquid` draws a fountain and a breaking wave. With room for 80,000 particles, on an RTX 3070 Ti at 1920x1080, a step takes about 2.3 ms and drawing 1.5 to 1.7 ms.

### Reflected flames

The liquid pass runs before transparent volumes, so the opaque snapshot cannot contain a flame. When a frame includes volumes, the liquid shader also reads the active volume pool and its light grids. It marches the reflected ray up to the nearer of the screen-space and world-space hits. The same integration used for traced rays accumulates emission, scattering and extinction through overlapping volumes, including volumes outside the camera view. The fire's centroid still lights suspended particles, but it no longer contributes a second specular highlight.

The reflection uses one direction per pixel. The step count follows the finest active grid, capped at 160 per interval containing an emissive volume and 48 otherwise. Roughness attenuates the volume contribution. Thin features and the edges of turbulent water can lose detail. Frames without volumes use the original liquid layout.

The `afterglow` still captures two 2560×1440 views. Its brazier uses a sparse 256×288×128 grid with seven jets of fuel. Each jet emits most strongly near its boundary. The layers share a turbulent flow field so their fine folds continue across brick faces. The fire is a procedural volume with a moving transform. It does not simulate combustion.

## On a second queue

With `Config.AsyncCompute` the steps run on the second compute queue of the card, beside the drawing of the frame. The liquid is then drawn one frame late, and each particle takes 144 bytes. It needs `gfx.FeatureAsyncCompute`, which today is Vulkan on cards with such a queue. Elsewhere the option changes nothing.

Expect little. On an RTX 3070 Ti at 1920x1080, a scene with 227,000 particles took 8.8 ms from frame to frame instead of 9.1 ms, and 18.9 instead of 19.4 ms at 3840x2160. The step and the drawing compete for the same memory and arithmetic units, so each gets slower while they overlap. The option is off by default for that reason. `go run ./cmd/devicefeatures -scene async-compute -time` measures your card.

Run `go run ./render/cmd/water -scene afterglow -out pictures` to compare the same flame and pool. The right-hand view enables fire shadows on the colonnade and places lit blue panels above the camera frustum. Their reflections are visible in the pool.

## Querying a pool

Call `liquid.RequestSurface(points)` between frames with world XZ coordinates.
A batch accepts up to 256 positions or the configured particle capacity,
whichever is smaller. If a request is pending, the call returns false.
On later frames call `liquid.PollSurface(samples)` with a slice of
`render.LiquidSurface` of the same length. Once ready, results are in input
order. Check `Wet` before reading `Height` or `Velocity`. The values describe
the upper particle envelope of a submitted simulation step. They can lag a
moving surface. Keep deterministic game rules independent of these samples.

For ray hits and photon caustics, call `ok, err := liquid.AppendTraced(packet)`
once per packet in place of `Append`. Until the first mesh is available it
appends the screen-space liquid and returns false. The closed mesh uses the
upper surface on a grid up to 16 × 16, a flat bottom and a refractive index
of 1.333. It suits pools. Overhangs, separated drops and foam need the
ordinary screen-space pass. Both APIs require asynchronous buffer feedback
on the graphics queue. Leave asynchronous simulation off.

## Limits

- Fire and water share up to 65,536 triangles. The table requires desktop
  compute, initial buffer readback and mesh data. Leave
  `Config.DisableRayTracing` off. Full scene tracing can remain inactive.
- The hierarchy includes animation and approximates masked coverage on
  an 8 × 8 grid per triangle. Glass shadow casters take priority, then
  nearby geometry. Check `Renderer.WorldTraceStats()` for omissions.
  Offscreen shading uses material factors, emission and environment intensity.
- The ordinary sun shadow estimates the direct share of scene colour.
  Separate streams on one light ray share one interval.
- Simulation needs compute on Vulkan, DirectX 12 or Metal. Browsers and the
  software backend report `gfx.ErrUnsupported`.
- Separated drops retain their own silhouettes. Multiple disconnected volumes along a camera ray can distort the estimated underwater exit.
