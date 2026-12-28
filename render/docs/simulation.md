# Local weather, water and smoke

For water that splashes and pours, see [liquids](liquids.md).

Set the capacity of each field when creating the renderer. A zero grid size leaves that field disabled. Changes to simulation state belong between frames, on the render thread. Draw multiple views from the same state.

```go
cfg := render.Config{
    GroundGrid: 64,
    SmokeGrid: 32,
    RayReservoirs: true,
    AntiAliasing: render.AATemporal,
}
r, err := render.New(device, cfg)
if err != nil { return err }
```

[Reflection sampling](lighting.md#sampling-lights-in-mirrors) also needs ray tracing enabled on the packet. Smoke needs desktop compute. If creation reports `gfx.ErrUnsupported`, try the same configuration with `SmokeGrid` zero and omit smoke updates. See the graphics guide for [layered materials](graphics.md#relief-and-layered-finishes) and [seasonal foliage](graphics.md#seasonal-foliage).

## Storms and retained surface water

Use one `Catchment` per simulated terrain patch. The renderer displays one patch at a time. It reserves 16 bytes per column up to `GroundGrid²`. Side lengths from 2 to 512 are supported. A standalone grid has closed boundaries. Use [coastal forcing](coast.md#moving-hulls-beaches-and-river-mouths) for tides and wave run-up.

Use `JoinCatchments(tiles...)` for a square of equal terrain grids in row-major order, without duplicated perimeter samples. Advance the collection once with `Step`. Local edits such as pours are included before each tick. Use `Domain()` for current queries at seams, rendering the whole field or saving a complete snapshot including inter-tile momentum. Individual tiles retain closed outer faces. The assembled side is limited to 512.

`RoofRunoff` takes ridge and eave midpoints and width per rectangular face. Call its `Step` with the receiving catchment. Rain on each horizontal footprint feeds eight strips. Set Downspout to route all eight through one gutter. Keep ground exposure under the roof at zero. Collected, Discharged and Retained report cubic metres.

For reflective wet surfaces, `FramePacket.PuddleRegions` gives the centres and XZ half-extents of horizontal receivers. If omitted the renderer checks shallow local pools and falls back to the climate water level. Each view groups heights in 5 cm bands and ranks their projected bounds for three planar captures. Mark reflected objects with `ReflectInWater`.

Use `NewRainFilm(size,width,height)` for persistent drops on a pane. Bind its `NormalTexture` to the material normal slot. Add drops in UV and millilitres. Each tick call `Step` with the current world U and V unit vectors, roughness and evaporation in mm/s. Upload once before drawing. The linear texture stores tangent-space normals with +Y against V, so streaks follow the panel when the camera moves.

This example gives the terrain a one percent slope. The minimum XZ point is the **centre of the first sample**. Supply the same terrain heights used by the scene.

```go
const n = 64
columns := make([]render.WaterCell, n*n)
for i := range columns {
    columns[i].Bed = .005 * float32(n-1-i%n)
    columns[i].Exposure = 1
}
basin, err := render.NewCatchment(mgl32.Vec2{-16, -24}, .5, n, columns)
if err != nil { return err }
storms := []render.Storm{{
    Center: mgl32.Vec2{-7, -10}, Radius: 8, Cover: 1, Rain: .9,
}}
```

Move a storm by updating its centre on the simulation clock. Use up to four cells. `Forecast.At` returns the strongest local rain, snow and cloud cover after radial falloff. Set exposure to zero under shelter. Water can still arrive there from uphill.

```go
// Once per tick. The last argument is evaporation in metres per second.
storms[0].Center[0] += .4 * dt
if err := basin.Step(dt, forecast, storms, .00001); err != nil { return err }

// After applying the background WeatherCycle to a fresh packet.
if err := r.SetLocalWeather(basin, storms, packet.Sun.Direction); err != nil {
    return err
}
rain := render.RainField{
    Min: mgl32.Vec3{-16, 0, -24}, Max: mgl32.Vec3{15, 9, 7},
    Count: 4096, Seed: 42,
}
if err := rain.AppendStorms(packet, terrainHeight, storms); err != nil { return err }
```

For local precipitation only, leave background rain and snow at zero. `WeatherCycle.Apply` already emits background particles. Pass roof heights to `AppendStorms` for shelter. `Count` bounds each precipitation type separately. Set `Snow` for flakes and `Cover` for the local cloud bank. A cloud layer with positive thickness, density, coverage and shadow strength enables projected shadows. The camera and the sun use the same 3D density distribution.

`Step` accepts up to one second and subdivides for gravity waves. Full rain or snow deposits 1 mm of water equivalent per second. Snow melts above freezing. The solver transports water and foam through grid faces, limiting total outflow to the amount available. `Pour(x, z, depth)` adds water at integer grid coordinates. `Snapshot` returns independent columns, including the current flow. Save these with side, spacing, minimum, simulation clock and storm positions. Pass saved columns to `NewCatchment` when loading.

The built-in PBR material samples surface coverage within 18 cm of the bed. Other surfaces use the global climate. The material graph's weather exposure still applies. To enable standing-water reflections, set `packet.Environment.Climate.PuddleReflections` above zero.

## Gates and currents

`Catchment.SetBarrier` closes or opens a horizontal or vertical run of interior cell faces. Endpoints are grid corners, from zero to the side length inclusive. Closing a gate zeros the normal flow across it and preserves water depth. Its state is stored in `WaterCell.Blocked` and travels with `Snapshot`. These barriers are impermeable at all depths. Render a matching wall to hide the difference in level.

```go
// Stop flow across the entire line between rows 31 and 32.
if err := basin.SetBarrier(0, 32, n, 32, true); err != nil { return err }
// When a gate breaks, open only the middle eight faces.
if err := basin.SetBarrier(28, 32, 36, 32, false); err != nil { return err }
```

`basin.Current(x, z)` samples the horizontal velocity in metres per second. Dry cells and points outside the grid return zero. Pass the result to `plant.StepWithCurrent(dt, sweeps, velocity, submergedFraction)` to combine water drag and contact in one spring step. Save both `StemBend.Lean` and `StemBend.Velocity` to resume movement after a reload.

## Shorelines and caustics

Set `OceanFrame.Water = basin` before calling `Surface`, `Immerse` or `Ocean.Append`. Use the same catchment in `SetLocalWeather`. The patch supplies local elevation and bed depth, with the channel or ocean outside it. Match water levels along submerged edges to avoid a step. Keep the field unchanged until the ocean workers finish. Shift `basin.Min`, storm positions and emitters together on an origin change.

For a bounded pool, set `OceanConfig.CellSize` to the sample spacing and omit `Radius`. The uniform mesh extends half the grid width on either side of `OceanFrame.Center`. Use an odd number of columns per side, for example 81 samples with `Grid: 80`, to place a vertex on every sample. Centre the mesh halfway between the first and last samples. Leave `Amplitude` at zero to follow the simulated heights exactly on wet cells. Small positive values add wind waves.

### Snow and ice

`DriftSnow(dt,wind)` uses wind in m/s at each column. Upwind banks and fences shelter loose snow. Compacted mass stays in place. For tyre tracks and footprints, use `TrailRecorder.MoveSnow` with the catchment in place of Move. This applies each new stamp once, before the recorder repeats it for display. `SnowHeight` is the physical depth. `SnowDensity` blends loose and packed snow by volume. Compaction moves up to a fifth of processed mass into the banks. GPU trails use the resulting groove and bank heights and add smaller tread detail.

For a rooted branch, configure `Plant.Snow` with the resting tip offset, unit collecting normal, area and rotational stiffness. `StepSnow` returns the position and mass in kg of meltwater and released clumps. Append applies the load and bend to the rendered plant. Transfer the released mass to the receiving ground if simulating the full watershed.

Advance `StepIce(seconds,temperature)` between water ticks using local °C. Pond ice grows more slowly under insulating snow and fast currents. The ice field uses water-equivalent metres and only liquid flows. Surface shading interpolates physical thickness up to 255 mm, revealing water below the thin edges. Use the same catchment for local weather and an ocean with zero swell on a local grid.

`Catchment.Caustics` refracts the directional sunlight at each wet column using a water index of 1.333. It traces to the terrain, applies Fresnel transmission and absorption and distributes energy among the four nearest receivers. The renderer uses the resulting irradiance for direct light on the bed and the shallow-water colour. Paths end at 80 metres or the patch edge. This samples the simulated height field at grid resolution. Wind detail, GPU ripples, submerged props and multiple scattering are outside the solver. Outside the patch, underwater views retain the procedural effect.

Call `SetLocalWeather(nil, nil, packet.Sun.Direction)` to remove the patch and storm overrides.

## Volumetric fire and smoke

A single moving cube can contain up to eight spherical sources. A grid of 32³ cells uses 2 MiB for the two simulation buffers. Each side can have 8 to 64 cells. Keep sources at least one voxel wide and away from the outermost layer, which vents the volume.

```go
step := render.SmokeStep{
    Min: mgl32.Vec3{-2, 0, -6}, Width: 4, Seconds: 1.0 / 60,
    Wind: mgl32.Vec3{.3, 0, 0},
    Sources: []render.SmokeSource{{
        Position: mgl32.Vec3{0, .5, -4}, Radius: .38,
        Density: 3, Heat: 8, Updraft: 2,
    }},
}
if err := r.StepSmoke(step); err != nil { return err }
```

Advance once per simulation tick, at most 0.1 seconds per call. Set heat to zero for cool smoke. Remove the sources and keep stepping to let a plume dissipate. A width change or `Reset` clears history before injection. A zero `SmokeStep` hides the volume and retires its history.

Both smoke solvers accept `SmokeSource.Fuel` from 0 through 100 units per second. For a burner try `Fuel: 8` and a short `Heat: 9` ignition pulse. The gas moves with the flow and burns when normalized heat exceeds 0.12. The reaction reaches full speed at 0.45, releasing heat and suspended soot. Cooling can extinguish the flame. Set only that burner's fuel to zero to let the remaining gas burn away. A continuous heat source stays hot independently of fuel. This is a visual combustion model with unlimited oxygen. The smoke scene of `examples/render/water` uses it.

The compute passes advect velocity, smoke and heat, add buoyancy and wind, then estimate pressure with seven Jacobi iterations and subtract its gradient. Tone mapping integrates extinction, scattering and emission up to the opaque depth. Opaque surfaces hide the volume but do not obstruct its flow. Fire emission does not create a scene light. Add a packet light to illuminate nearby objects.

## Several fires and plumes

`StepSmoke` drives one cube that tone mapping draws over the finished picture. `NewSmoke` makes as many independent ones as `Config.VolumeMemory` holds, and draws them inside the scene. Use it for a new game.

```go
fire, err := r.NewSmoke(render.SmokeConfig{Grid: 64})
steam, err := r.NewSmoke(render.SmokeConfig{Grid: 48, Look: gfx.Volume{
    Albedo: mgl32.Vec3{.96, .96, .97}, Anisotropy: .4, Density: 1.5,
}})

// Once per tick, with the same SmokeStep as above.
if err := fire.Step(step); err != nil { return err }
// Once per frame.
fire.Append(packet)
steam.Append(packet)
```

A smoke is a `gfx.Volume` of the packet, like the [volumes of OpenVDB files](volumes.md), and follows the same rules:

- Volumes that overlap are marched together, so neither pops in front of the other. Glass, water and particles inside a volume are drawn between slices of it.
- Each volume takes sunlight, skylight and the eight strongest local lights through all the others, and shades the scene below it. Fire lights nearby smoke and solid surfaces. The renderer groups 64 blocks of radiant power into [one or two light sources](volumes.md#fire-lighting-on-surfaces) per flame, using available slots after authored lights. The volume light grid tests individual emitting blocks against scene triangles. Solid and liquid receivers test each centre and interpolate smoke transmittance. These approximate shadows have the same [geometry limits as liquid reflections](liquids.md#limits).
- The simulation keeps small eddies alive, breaks sources up into puffs (`Turbulence`) and lets air through the sides of its cube. Leave room around the source: smoke thins out over the last tenth of the cube.
- The same steps give the same smoke on the same GPU.

### Moving smoke obstacles

Call `Smoke.StepWithSolids` on a volume created with `Renderer.NewSmoke`. Bake a closed, consistently wound collision mesh once with `render.NewMeshDistanceField(mesh, cell)`, or supply a sampled `LiquidField` with negative values inside. Bake simple collision meshes because the bake visits every triangle per sample.

```go
blade := render.SmokeSolid{
    Field: field, Position: centre,
    Rotation: mgl32.QuatRotate(angle, mgl32.Vec3{0, 1, 0}),
    Spin: mgl32.Vec3{0, radiansPerSecond, 0},
}
err := fire.StepWithSolids(step, []render.SmokeSolid{blade})
```

Supply the current pose each tick and add `Velocity` for translation. The CPU transforms the fields into the smoke lattice, uploading the nearest interior surface velocity and signed distance. The first call with obstacles reserves eight extra GPU bytes per voxel. The solver clips the advection path, blocks injection inside solids and matches normal velocity at blocked faces during pressure projection. Keep walls at least a voxel thick and use short steps for fast motion. Subvoxel and rapidly moving barriers can leak. Calling `Step` again removes the obstacles.

A grid of 64 takes 15 MB. A frame draws up to 16 volumes and counts the rest in `RenderStats.Volumes.Overflow`. Three grids of 64 over most of a 1920x1080 picture took 1.1 ms to simulate, .5 ms to light, .5 ms for their shadows and 3.6 ms to draw on an RTX 3070 Ti; the one grid of 64 of `StepSmoke` took 4 ms. Draw time follows the pixels that smoke covers. `go run ./examples/render/water -scene 03-smoke` draws the example.

## Verify

Run in the render module. The Vulkan tests check field readback, visibility, ray reuse, cloud shadows and retained snow.

```sh
go test ./surfaces
go test -run 'Test(CatchmentBarrier|LocalWaterMesh|CatchmentRunoff|RefractedCaustics|StormPrecipitation|SmokeCommands)' .
GOD3_GFX_BACKEND=vulkan go test -run 'Test(CatchmentOcean|CatchmentPixels|ReservoirReflection|VulkanSmoke|VulkanVolume|VulkanRippleImpact)' .
```
