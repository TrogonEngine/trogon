# Virtual textures

Run the headless example from the repository root.

```sh
go run ./examples/render/tiles -out /tmp/tiles
go run ./examples/render/tiles -lit -out /tmp/tiles-lit
go test ./graphics/render/resources/virtualtexture/...
```

The first four frames show nine pages of a 16,384 × 16,384 image streaming into
a 264 × 264 atlas. The blue placeholder comes from the coarsest tile.
The shader uses the same mesh, texture IDs and material for all frames.
With `-lit`, the last two frames turn the sun away from the surface
and switch on a green point light. Both use the fully resident pages.

## Using the cache

1. Call `virtualtexture.Register(r)` once per renderer. Only unlit
   materials from `Bind` need it. Create a cache with
   `New(Config{Tile:64, Pages:256, Side:4, Read:source})`. The virtual
   image spans `Pages * Tile` texels on each axis. Level zero has
   `Pages × Pages` tiles, halved at each mip down to a single pinned tile.
   Read the requested page from storage or generate it on demand. Fill the
   one-texel border from adjacent texels of the same mip for bilinear filtering.
2. Call `binding, err := cache.Bind(r)` and assign `binding.Material()`
   to a rigid instance with UVs in [0,1]. The shader clamps UVs and multiplies
   sRGB texture samples in linear space by the instance tint.
3. Before each frame, call `stats, err := cache.Update(rect, mip, budget)`.
   Supply a nonempty rectangle in level-zero texels, a desired mip and
   the maximum number of synchronous tile reads. For disjoint regions use
   `cache.UpdateRegions(rects, mip, budget)` with a nonempty slice of
   rectangles. Overlapping tiles count once against the shared budget.
   The cache raises the mip
   if needed to fit all visible tiles in `Side² - 1` slots. It protects
   visible tiles before evicting the least recently requested pages.
   `Pending` counts missing pages at the selected mip. The table directs
   missing lookups to the closest resident ancestor.
   A tile whose read fails keeps that ancestor and is read again after the
   others. Failed reads count against the budget and `err` joins their errors.
4. Call `binding.Sync()` before rendering. Handle errors before drawing.
   Close the binding before closing the renderer.

## Lit surfaces

Use `BindPBR` in place of `Bind` for a lit material, opaque or cut out. The
built-in PBR shader then reads its base colour from the pages, so every kind
of light, path tracing and surface decals work as they do with whole maps. The
depth, shadow, picking and motion passes read the alpha of the same pages.
`Params.AlphaCutoff` is the threshold of the cutout, as in other materials.

```go
binding, err := cache.BindPBR(r, gfx.MaterialDesc{
    Params: gfx.MaterialParams{
        BaseColor: mgl32.Vec4{1, 1, 1, 1}, // white keeps the source colours
        Roughness: .7,
        Metallic: .1,
    },
})
if err != nil {
    return err
}
instance.Material = binding.Material()
```

Leave the shader, feature list and base colour and metallic-roughness
texture handles unset. The binding reserves those two slots for the sRGB
atlas and linear page table. Metallic and roughness come from the material
parameters multiplied by the source maps. Use
`FromMaterial(base, normal, metallicRoughness, tile, side, repeat)` for
linear detail maps. Either map can be nil. The pages cover a square whose
side is the longer edge of the base, rounded up to a power of two
(`virtualtexture.Extent`). A map of another shape or size is stretched over it
with bilinear filtering, and the texture coordinates stay the same. Each map
keeps its own size and UV set (`Textures.UV1`). A detail map with more texels
than the pages loses its finest levels. With detail enabled, leave the normal handle unset. A second
linear atlas stores normal XY, roughness G and metallic B together,
adding `4 × (Side × (Tile + 2))²` bytes per copy. Both atlases share
the page table. Keep independently bound maps such as occlusion and
emission alive until the binding closes.

A surface graph can be paged when it samples its maps at the plain texture
coordinates of the mesh. `virtualtexture.Pageable` reports this. Triplanar,
stochastic, parallax and scaled coordinates, displacement, a height input, and
opacity or film outputs need whole maps. So does an iris with depth. The
repeated detail of `SurfaceGraph.Detail` works with a paged base colour, but
its normal map must stay whole.

Rays read the first page of each atlas. It is always resident and shows the
whole image, so the colour, cutout, roughness and metal of a ray hit do not
depend on what the camera has requested. The detail of a ray hit is one tile
across the image.

For static batches of unlit materials, add `virtualtexture.Shader` to
`render.Config.RigidShaders` before creating the renderer.

## Fragment feedback

Call `cache.SetFiltering(true, 4)` before binding for four-tap anisotropic
filtering and four updates of blending from a resident ancestor. Each tap
uses the coarsest mip and slowest fade across the footprint. The table
alpha carries progress and the shader looks up the fallback on every draw,
so an evicted atlas slot cannot appear in a fade. Continue updating while
`Stats.Fading` is positive, even with zero transfer budget.

The scene plugin exposes `VirtualAnisotropy`, `VirtualFadeFrames` and
`VirtualFeedback`. With feedback on supported desktop devices, each
subscribed material replays its deformed geometry against opaque depth,
sharing a half-float render target per view. A compute pass combines all
views in a bitset with one bit per tile including mip levels. The readback
is asynchronous. It selects the mip from derivatives at the fragment
centre. When a detail map uses the other UV set, neighbouring pixels
take turns to report the two sets. The limit is 2,048 base pages per axis. The scene plugin falls
back to block projection when unavailable and still projects upcoming cut
cameras on the CPU.

For manual rendering call `r.NewTileFeedback(binding.Material(), pages)`
using the base grid width. Poll between frames, keep the last complete
result until fresh data arrives and call `cache.UpdateFeedback` with the
result and any planned rectangles. Close feedback before the binding.

## Costs and limits

Atlas and table together occupy
`4 × ((Side × (Tile + 2))² + Pages × (Pages + floor(Pages/2)))` bytes on each of CPU and GPU.
The CPU also holds one staging tile and the residency map. Pages must be
a power of two up to 4096, Tile between 1 and 2048, Side between 2 and
256 and the physical atlas at most 8192 texels on each axis.

The requested mip limits the finest available detail. The shaders
measure the unwrapped UV footprint per fragment and blend the two adjoining
levels for colour and packed detail. Coarse page tables share a half-height
band below the base table. Call `cache.UpdatePyramid(rects, mip, budget)`
to request the intermediate levels after visible fine tiles, as scene
streaming does. Each call shares the read budget across levels. When the
atlas fills, missing levels fall back to their resident ancestors.
Each binding publishes changed atlas
slots before the linear RGBA8 indirection table. A 128-pixel tile
transfers 67,600 bytes per atlas, including the filter border.

At mip zero a new page changes one four-byte table cell. Evicting an
unrelated fine page changes a second cell. Adjacent edits can share a
write. Bindings track their last successful publication independently.
A table snapshot covers changes spanning at least half the table, more
than 16 separate writes, or more than 64 edits since the last sync.
Devices without rectangular writes receive full changed textures.
Unchanged frames skip writes.

The scene plugin uses the previous depth pyramid on Vulkan, DirectX 12
and Metal to filter blocks of 64 triangles. It clips partially visible
triangles on the CPU, keeps separate requests across blocks, cameras and
placements, and splits UV intervals at wrap seams. Frustum expansion
accounts for wind, skinning and morph weights. The scene plugin uses
the same [pose bounds](../../docs/world-stream.md) as geometry streaming.
A positive `scenerender.Config.MotionRadius` overrides the estimate.
If displacement is unknown, the plugin requests the full texture.
