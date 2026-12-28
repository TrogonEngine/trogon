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

The assets module bakes `.vdb` files, one or a numbered sequence, into a [clip](https://github.com/TrogonEngine/trogon/blob/main/assets/GUIDE.md#openvdb-volumes). In a scene, name its GUID in the `gfx.volume` component of any entity: it needs no mesh. The component plays the clip with the game's time, unpacks frames on a worker before they are due, and shares a frame between the entities that show it. The last frame stays while a worker is late.

Without a scene, open the clip yourself:

```go
clip, err := gfx.OpenVolumeClip(blob.Data)
frame, err := clip.Frame(i, nil) // milliseconds: call it on a worker
id, err := r.CreateVolume(frame)
err = r.UpdateVolume(id, nextFrame) // for each frame after it
```

A fire of 85x112x72 cells that Blender simulated took 320 kB a frame on disk and 1.2 MB on the GPU. It unpacked in 3 ms, and took 1.2 ms to draw with its shadows at 1920x1080 on an RTX 3070 Ti. `go run ./cmd/water -scene 04-volumes` draws a sequence made in code, and `-clip file` a baked one.

## How it is drawn

Bricks of 8³ cells live in one buffer that grows up to `Config.VolumeMemory` (256 MB by default). Empty bricks take four bytes and rays skip them. After shadow rendering, a compute pass lights a grid of 24³ points over each volume: the sun, the sky, local lights and other glowing volumes, each dimmed by all the smoke on the way. When a selected point or spot light casts shadows, the grid is refreshed per view using that view’s conventional or virtual shadow maps. Otherwise the grid is reused until lighting or volume data changes. The march through the volumes reads that grid, and takes the shadows of solid objects from the sun's shadow maps.

## Limits

- Desktop compute only (Vulkan, DX12, Metal). Elsewhere `CreateVolume` returns `gfx.ErrUnsupported`.
- 16 volumes in a frame; a ray crosses up to 8 at once.
- GPU emitters on devices with indirect first-instance support draw at the nearest of nine depth boundaries spanning the visible volumes. Widely separated volumes reduce depth precision. Other devices draw the emitter as a whole.
- Mirrors and portals show volumes. On devices with ten storage buffer bindings per shader stage, the first leg of glossy reflections and each offline path segment also integrate the sparse grids. With fewer bindings, glossy rays omit smoke and reference capture reports `gfx.ErrUnsupported` for scenes with volumes.
- Traced integration divides the path at box boundaries, shares extinction across all overlapping grids and samples up to 48 times per interval. The default includes emission and single scattering. Set
  `render.Config.VolumeScattering` to 2 through 8 to add secondary scattering
  events. Each event samples another direction and the local illumination.
  More events increase both cost and noise. The sun uses geometry visibility and the other sources use the volume light grid. The offline capture includes these contributions in the indirect pass. The extra scattering events do not affect photon tracing.
- Light inside is on a coarse grid: a sharp shadow edge within smoke is soft.
