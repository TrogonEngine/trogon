# Impostors

By default an impostor replaces a distant object with a grid of 128 triangles. `BakeImpostor` photographs the object from a hemisphere of directions. Each vertex reads signed depth from the alpha channel of the normal map. The renderer blends the four neighbouring views to recover the surface, colour, normals, roughness, metalness, occlusion and glow. The grid takes the scene's lights and casts a shadow.

```go
data, err := render.BakeImpostor([]render.ImpostorPart{
    {Mesh: trunk, Material: bark, Textures: render.ImpostorTextures{BaseColor: barkPixels}},
    {Mesh: crown, Material: leaf, Textures: render.ImpostorTextures{BaseColor: leafPixels}},
}, render.ImpostorConfig{})
if err != nil {
    return err
}
// On the render thread.
tree, err := r.CreateImpostor(data)
```

`BakeImpostor` uses the CPU only. Run it on a loading worker or in an asset build. Release the uploaded impostor with `DestroyImpostor`.

## Switch by distance

Give an instance the impostor's mesh and material, with the transform of the object it replaces. A `StaticCell` does the switching:

```go
cell, err := r.NewStaticCell(trees, render.CellLOD{Near: 80, Far: 95, CrossFade: true, Instances: impostors})
cell.PivotLOD = true  // each tree changes at its own distance
cell.ShadowLOD = true // shadows use the impostor too
cell.RayLOD = true    // traced views can use the ray proxy
```

`Entity`, picking, outlines, tints, rotation, scaling and mirroring work as on a mesh.

## In a scene

Add a `gfx.impostor` component to an entity with a `gfx.mesh_instance`. Its `distance` is where the picture starts to replace the mesh, in metres. The two cross-fade over the next tenth of that distance. `scenerender` bakes the picture on a worker when the entity is first drawn, once per mesh and material, and draws the mesh until it is ready. A reloaded asset makes a new picture. Entities share the picture and may have different tints and distances.

In Studio, select a model part and choose **Make impostor** in the inspector.

The mesh stays in memory. Skinned and morphing meshes always draw in full, and so does a mesh with a transparent material. While the camera moves, a scene with impostors extracts all of its meshes each frame. For thousands of objects, use a `StaticCell` as above.

## Resolution

| Setting | Default | Meaning |
| --- | --- | --- |
| `Views` | 8 | Pictures on each side of the atlas. 8 gives 64 pictures, 28 of them around the horizon, about 13° apart. |
| `Size` | 128 | Texels across one picture. Switch where the object covers fewer pixels. |

The default atlas is 1024×1024. It takes about 16 MB of video memory for its three textures, plus 5 MB if the object glows. All instances of an object share it.

## Layered views and lighting

Set these fields on `ImpostorConfig` when baking. Each feature adds memory or shading work.

- `Layers` stores up to four depth hits per view. Multiple layers use a 16 × 16 grid each. They can fill newly visible gaps during rotation. The default is one 8 × 8 grid. Thin branches and deep concavities can still soften.
- `Underside` doubles atlas height to capture below the horizon. Leave it off for trees seen only from above.
- `Directional` stores four low-sun visibility lobes plus the zenith. These replace the average self-shadow for shadow-casting sunlight.
- `BranchWind` adds a panel to the normal atlas. Give each branch its own part with its origin at the attachment. The grid interpolates sway, local height-weighted bend, UV tip flutter and horizontal attachment coordinates. Rigid parts can stay still in the same bake. Skinning and morphs stay at rest.
- For transmitted light set `MaterialParams.LeafTransmission` to the normal-incidence RGB throughput of the thinnest part. Use a linear occlusion texture with ambient visibility in R, thickness in G and vein density in B. Pass the same pixels in `ImpostorPart.Textures.Occlusion`. The bake filters the resulting throughput for distant views. Packed coat uses the same channels and cannot be combined with the leaf map.

Ray tracing uses three fixed cutout views per depth layer with separate compact colour, roughness and emission maps. With `StaticCell.RayLOD`, the traced view switches the whole cell at the middle of a fade to avoid duplicate ray geometry. Keep `ShadowLOD` enabled for distant shadow casters. Probe captures retain full detail. The original mesh still occupies memory while loaded. Unload it for a distant-only region.

## Cost

The four samples per texture and extra vertices increase the cost relative to a flat billboard. Measure baking and rendering on your target GPU with

```bash
go test -run '^$' -bench 'Impostor' .
```
