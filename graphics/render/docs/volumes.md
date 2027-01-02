# Volumes

A `gfx.Volume` in the packet draws smoke, fire, steam or a cloud from a grid that the renderer holds. The grid comes from one of three places:

- a simulation: [`Renderer.NewSmoke`](simulation.md#several-fires-and-plumes),
- an OpenVDB file or sequence, baked by the assets module (`assets/vdb`),
- your own code, with `gfx.NewVolumeData`.

```go
data, err := gfx.NewVolumeData("ball", [3]uint32{4, 4, 4}, mgl32.Vec3{-1, -1, -1}, mgl32.Vec3{1, 1, 1},
    func(b [3]uint32, points *[gfx.VolumeBrickPoints]gfx.VolumePoint) bool {
        for i := range points {
            p := [3]uint32{b[0]*8 + uint32(i%9), b[1]*8 + uint32(i/9%9), b[2]*8 + uint32(i/81)}
            points[i].Density = max(0, 1 - distance(p))
        }
        return true // false for a brick without anything in it
    })
id, err := r.CreateVolume(data)
packet.Volumes = append(packet.Volumes, gfx.Volume{
    Volume: id, Transform: mgl32.Translate3D(0, 2, -6), Density: 3, Albedo: mgl32.Vec3{.9, .9, .9},
})
```

`Density` is an extinction coefficient: at 1, a metre of density 1 lets 37 % of the light through. It does not follow the scale of `Transform`, so a volume twice as large hides more. `Kelvin` turns temperature 1 into kelvins, which decide the colour of a flame, and `Glow` its brightness. `Emission` colours the emission grid.

## OpenVDB files and sequences

The assets module bakes `.vdb` files, one or a numbered sequence, into a [clip](https://github.com/TrogonEngine/trogon/blob/main/content/assets/GUIDE.md#openvdb-volumes). In a scene, name its GUID in the `gfx.volume` component of any entity: it needs no mesh. The component plays the clip with the game's time, unpacks frames on a worker before they are due, and shares a frame between the entities that show it. The last frame stays while a worker is late.

Without a scene, open the clip yourself:

```go
clip, err := gfx.OpenVolumeClip(blob.Data)
frame, err := clip.Frame(i, nil) // milliseconds: call it on a worker
id, err := r.CreateVolume(frame)
err = r.UpdateVolume(id, nextFrame) // for each frame after it
```

A fire of 85x112x72 cells that Blender simulated took 320 kB a frame on disk and 1.2 MB on the GPU. It unpacked in 3 ms, and took 1.2 ms to draw with its shadows at 1920x1080 on an RTX 3070 Ti. `go run ./examples/render/water -scene 04-volumes` draws a sequence made in code, and `-clip file` a baked one.

## How it is drawn

Bricks of 8³ cells live in one buffer that grows up to `Config.VolumeMemory` (256 MB by default). Empty bricks take four bytes and rays skip them. After shadow rendering, a compute pass lights a grid of 24³ points over each volume: the sun, the sky, local lights and other glowing volumes, each dimmed by all the smoke on the way. When a selected point or spot light casts shadows, the grid is refreshed per view using that view’s conventional or virtual shadow maps. Otherwise the grid is reused until lighting or volume data changes. The march through the volumes reads that grid, and takes the shadows of solid objects from the sun's shadow maps.

### Fire lighting on surfaces

The renderer reserves one cluster light per visible emitting volume after authored lights. Spare slots allow a second light for nonuniform flames and live simulations. The GPU projects the 4³ block powers onto the local axes and looks for a valley between two peaks. Each block contributes to one of two luminance centroids along the axis with the strongest separation. A single peak or an exhausted budget gives one light with the full power. A reserved but unused second light has zero power.

Each source has its own smoke transmittance table and traces to the receiving surface for opaque blockers. Reserving both sets of tables costs 1 MiB in the shared lighting buffer for 16 volumes. Smaller features within one block can still merge.

Each 32×32 angular cell can resolve four separate directions. A cell
shares one result when the optical-depth bounds for all four sub-rays
stay below 0.025. Each direction stores two radial endpoints and six
transmittance values, all at eight bits. The endpoints enclose the smoke
along that ray, concentrating samples on thin obstacles. Interpolation
uses the actual distance of the receiver. Opaque and alpha-tested
geometry still use a separate visibility ray.

## Refining light at narrow beams

`render.Config.VolumeLightRefinement` reserves up to 13,824 regions per volume. Zero keeps the 24³ lighting grid. Try `-light-refinement 2048` in the water demo. The lighting pass samples each midpoint, compares it with the interpolated estimate and checks nearby gradients. It assigns space in decreasing order of error, with deterministic ties. Each selected region owns seven extra samples at half spacing, shared along faces and edges. A full budget samples the entire 47³ grid.

The extra allocation covers all 16 volumes. It takes 864 KiB for addresses plus 896 bytes per unit of budget, or 2.59 MiB with a budget of 2,048. A full grid costs 12.66 MiB extra. The stored values correct direct lighting. View, reflection and reference marches all use the correction. Later scattering orders use the coarse grid. A beam that misses both the original nodes and the midpoint probes can still be lost.

## Lighting history for moving smoke

`render.Config.VolumeLightHistory` sets the maximum fraction of light carried from the previous simulation tick. Zero disables history. Try `-light-history 0.8` with the smoke demo. The solver saves the velocity after pressure projection, scaled to one tick in grid coordinates. A separate pass follows this displacement backwards and interpolates the previous lighting. The cache follows the volume handle when the packet order changes. Changes in density, temperature and illumination reduce trust in the old samples. A reset, skipped simulation tick or multiple views disable reuse. Further frames of the same tick keep its light, unless the lighting changes: local light by more than 8 %, or the share of sun and sky that arrives by more than 0.03.

The history stores the base grid before additional scattering. It costs 2.53 MiB for sixteen 24³ grids plus eight bytes per voxel of simulated smoke. Static baked volumes have no motion field. A high weight can soften gradual lighting changes.

## Scattering across smoke volumes

Set `render.Config.VolumeMultipleScattering` for two scattering events from local lights and fire, or `VolumeScatteringOrders` for an explicit budget of 2 through 8. The budget includes direct illumination. Fire uses full extinction on the direct path in this mode. With the option off, the renderer keeps its reduced attenuation approximation. The sun and sky keep their usual lighting model in the live picture.

A reference capture without `VolumePaths` takes the same number of events from the sun and the sky. The camera march still gives the first one. For the others, each path picks one place where its segment loses light and walks on from there, with the phase function of the volume it is in and a new shadow ray at each event. The light grid already holds the later events of lamps and fire, so the walk leaves those out. Every event adds cost and noise. What a segment loses at the last event stays dark, so a dense white cloud needs a high budget or `VolumePaths`.

Each additional pass gathers the previous order along 32 paired directions in world space. The rays cross gaps between grids and add extinction in overlapping smoke. They stop at opaque and masked casters when the shared [triangle hierarchy](liquids.md#limits) is available. The grid uses the volume anisotropy to weight light toward the camera. Normalization keeps uniform incident illumination independent of anisotropy. Secondary reflection rays reuse the view's result. Only the angular mean feeds later orders, an approximation for strongly directional media.

The pass runs per view with a selected lamp or fire. Two orders add 1.69 MiB on first volume allocation. Three or more add a further 0.84 MiB to alternate sources between dispatches. The renderer always spends the configured number of orders. For example, use `-scattering-orders 4` to gather three times after the direct pass.

Run `go run ./examples/render/water -scene afterglow -multiple-scattering -out pictures` from the repository root to try it. The flag also applies to the smoke and volume scenes.

## Offline volume paths

Enable `render.ReferenceSettings.VolumePaths`, `film.Job.VolumePaths` or `prism -volume-paths` to sample scattering events along camera rays. Each free flight uses a random optical depth across the combined extinction of all overlapping grids. Empty gaps preserve the remaining depth. The march integrates emission up to the event and weights the continuation by the local scattering albedo. A collision samples direct light with shadowing and chooses a new direction from the local Henyey–Greenstein phase function. Overlapping media use a scattering-weighted mean anisotropy.

Every collision costs one bounce. Dense clouds need more bounces and samples than an absorbing slab. The 48-step interval limit still applies to estimating extinction. Inside glass the integrator keeps the light-grid approximation. Photon paths are unchanged.

For focused light passing through fog, enable [photon beams](caustics.md#beams-in-fog) on the offline caustic settings. Both the usual camera march and volume path tracing use the beam grid.

## Limits

- Desktop compute only (Vulkan, DX12, Metal). Elsewhere `CreateVolume` returns `gfx.ErrUnsupported`.
- 16 volumes in a frame; a ray crosses up to 8 at once.
- GPU emitters on devices with indirect first-instance support draw at the nearest of nine depth boundaries spanning the visible volumes. Widely separated volumes reduce depth precision. Other devices draw the emitter as a whole.
- Mirrors and portals show volumes, cut at the glass, and `View.Clip` cuts them too. Orthographic views show them without the fog of `FogVolumes`. On devices with ten storage buffer bindings per shader stage, the first leg of glossy reflections and each offline path segment also integrate the sparse grids. With fewer bindings, glossy rays omit smoke and reference capture reports `gfx.ErrUnsupported` for scenes with volumes.
- The default traced integration divides the path at box boundaries, shares extinction across all overlapping grids and samples up to 48 times per interval. It accounts for emission and single scattering plus the optional extra orders: in the light grid for lamps and fire, and as traced events for the sun and the sky in reference captures. The sun uses geometry visibility and the other sources use the volume light grid. The offline capture includes these contributions in the indirect pass.
- The spacing of the lighting samples limits how sharp a shadow can be within smoke.
