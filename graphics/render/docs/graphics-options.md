# Lighting, visibility and mesh tools

## Bake static lighting in Studio

Select a loaded, visible rigid mesh in the 3D view. Run **Bake selected mesh lightmap** from the View commands. Studio saves a new JSON file under `.author/lightmaps/` and leaves the scene untouched. The bundle contains a replacement mesh with UV1, an RGBM energy texture and a dominant direction texture.

The editor uses the visible rigid meshes, their constant tints, point lights, the sun and a uniform ambient sky. It traces 32 samples per covered texel with two indirect bounces. Use `staticlight.Scene` to supply emissive triangles, a graded sky or different sampling settings. Add the receiver to the scene if it should shadow itself. Direct sun and point lighting stay in the renderer. The baker connects diffuse paths from emissive triangles and from each receiver. This is separate from the reference camera's bidirectional mode.

`staticlight.Unwrap` puts each triangle in its own padded cell. It duplicates shared vertices and replaces UV1. The source mesh stays intact. Meshlets and simplified levels need rebuilding after unwrapping. The atlas needs at least four pixels per cell on each axis and has a maximum side of 4096. Use smaller source meshes or split large receivers. Moving a baked receiver invalidates its lighting.

The `authoring/editor/design/staticlight` package combines the asset baker and the renderer's lightmap API. Load the bundle on the render thread using a standard PBR material with free emissive and occlusion texture slots.

```go
bundle, err := staticlight.Read(file)
if err != nil {
    return err
}
resources, err := bundle.Upload(renderer, baseMaterial)
if err != nil {
    return err
}
instance.Mesh = resources.Mesh
instance.Material = resources.Material
```

Keep the resources until the last frame using the receiver, then call `resources.Close()`. The material and textures belong to this object. For multiple materials, use `surfaces.BindLightmap` to bind the same energy and direction textures to the other submesh descriptors.

## Screen-space bounce

In Studio, open **Project settings → GPU pipeline** and set **Screen-space bounce (%)**. Start at 35 percent. Apply the change to see it in the viewport and save it for the player.

In Go, set `render.Config.ScreenBounce` to a value between 0 and 2. Zero disables the effect by default. Override it per frame with `packet.Environment.ScreenBounce`. A positive override sets the gain, zero inherits the renderer setting and a negative value skips the effect.

A 16-sample spiral gathers visible HDR colour from nearby surfaces before tone mapping. The estimate uses reconstructed depth normals and a one-metre falloff. It can pick up highlights and unlit colours. Offscreen objects cannot contribute. Reduce the gain when combining it with baked or traced diffuse light.

## Transparency settings

On the same **GPU pipeline** page, **Extra transparent layers** sets `render.Config.DeepTransparency`. This doubles the per-light glass limit to eight, the ordered mesh limit to twelve and the transparent pixel GI limit to eight, subject to GPU limits. It affects the viewport and player. Enable the corresponding effects separately.

Turn on **Transparent shadows in player** to set `render.Config.TransparentShadows` at launch. Both options together allow textured glass shadows on flat rigid panes with an affine UV mapping. Use **Order-independent transparency** for overlapping surfaces.

## Mesh distance fields

Use `render.NewMeshDistanceField(mesh, cellSize)` with a closed, consistently wound proxy. The CPU bake checks every triangle per grid point. The resulting field also supports `SignedDistance`, `SoftShadow` and `AmbientVisibility`. All queries use the field's local space. Outside the grid the distance is a conservative bound to the enclosing box.

```go
light := render.FieldLighting{
    Field: field, Reach: 8, Slope: 0.05,
    Ambient: mgl32.Vec3{0.1, 0.12, 0.16},
    Light: mgl32.Vec3{1, 0.9, 0.8},
    Toward: mgl32.Vec3{1, 2, 0},
}
maps, err := surfaces.BakeLightmap(receiverWithUV1, 512, light.Sample)
```

The receiver must share the proxy's coordinates. A zero slope gives hard shadows. Geometry finer than a cell can disappear.

### Live PBR materials

For a moving sun or receiver, give the receiver's material an axis-aligned field in world space. Build the field from the occluder. Use a standard PBR descriptor with a free occlusion slot.

```go
atlas, settings, err := field.SurfaceTexture()
if err != nil {
    return err
}
settings.Min[1] += 0.7 // move the occluder up in world space
settings.ShadowReach = 8
settings.ShadowSlope = 0.05
settings.AOReach = 1
baseMaterial.Textures.Occlusion, err = renderer.UploadTexture(atlas)
if err != nil {
    return err
}
baseMaterial.Surface = &gfx.SurfaceGraph{Field: settings}
```

Create the material from this descriptor and retain the atlas until the material is destroyed. Existing graphs can set `Field` and use the scalar inputs `field_distance` (signed world units), `field_shadow` (sun visibility) and `field_ao` (ambient visibility). A zero reach disables the corresponding effect and returns full visibility. The sun ray takes up to 48 steps. Ambient visibility uses five samples along the geometric normal. The texture stores distances at 1/64 cell precision, saturating at about 512 cells. Outside the grid, distance measures the separation from its box.

Each material samples one field. The bounds and settings compile into its shader. Recreate the material to move the field. Directional lightmaps, packed coat maps, leaf transmission and mask inputs share the same texture slot and cannot be combined with a field. This shading runs in raster PBR passes. The field adds no geometry to traced reflections or physics.

## Static visibility

Call `render.BakeVisibility(cells, objects, occluders)` with world-space boxes. Each cell bounds possible camera positions. Supply a conservative bound for every object in a stable static list. An occluder must lie entirely inside an opaque wall or other solid. Split occluders around doors and windows. A zero-thickness rectangle works.

Save the result of `set.MarshalBinary()` with the scene. At runtime, `set, err := render.ReadVisibility(data)` checks the dimensions, checksum and cell bounds. A load failure returns a nil set. Calling `AppendVisible` on it keeps every instance. Replace the cache when the scene changes, including changes to object order.

```go
visible = set.AppendVisible(visible[:0], static, leftEye, rightEye)
```

The result preserves draw order. Only a single wall covering every sight line from the entire cell can reject an object. An eye outside the cells keeps all objects. Rebuild when any input changes. Keep dynamic objects separate and use the complete scene when offscreen objects can cast shadows or appear in reflections.

## Weighted sprites and tile depth

Build a pose with `scene2d.Skin(vertices, triangleIndices, joints)` and assign it to `Sprite.Mesh`. Each vertex carries atlas-cell UVs and up to four joint indices, local positions and weights. The weights are normalized. Use a new mesh for each changed pose. Hit tests follow the triangles. The sprite rectangle still supplies its origin, rotation pivot and feet.

Set `Scene.SortY` to interleave sprites with rows of diamond or hexagonal tiles. Layer takes precedence. Within the layer, screen-space feet sort from top to bottom, including parallax. The raised order breaks ties between sprites. Square maps keep their usual draw order.

## Native mesh previews

On Linux, build the standalone Vulkan helper from the engine checkout. The Go application runs with CGO disabled. The helper requires Vulkan headers and the Vulkan loader.

```sh
mkdir -p bin
cc -std=c11 -O2 graphics/render/pipeline/meshshader/tools/native.c graphics/render/pipeline/meshshader/tools/preview.c -o bin/trogon-meshshader -lvulkan
../forks/trogon-go/trogon/go build -tags trogon_meshshader -o bin/studio ./authoring/editor/cmd/studio
```

Keep `trogon-meshshader` beside the executable or on PATH. Set `TROGON_MESHSHADER_HELPER` to an absolute path to override lookup. Each scene starts one process. Its device and uploads survive between frames. Calling `Close` releases them. A failed exchange or a 30-second timeout closes the helper. To include both Vulkan and GStreamer in the development build, run `TROGON_NATIVE_TOOLS=1 ../forks/trogon-go/trogon/dev-build`.

Two commands in the **View** group write transparent sRGB PNGs under `.author/previews/`.

- **Export selected mesh preview (Vulkan)** fits one rigid mesh into a 512 × 512 image.
- **Export rigid scene preview (Vulkan)** uses the current 3D viewport camera and the visible, loaded rigid meshes. It preserves the viewport aspect ratio and limits the longer side to 2048 pixels. It omits editor overlays, placeholders and deforming meshes.

For a single mesh, call `meshshader.Draw` with a rigid `gfx.MeshData` and a reverse-Z clip transform. To render a sequence, create one `render/meshshader.Scene` for a fixed image size. Key the mesh map by the IDs in `gfx.Instance.Mesh`. Each instance draws one submesh. Set its colour to white to preserve the original vertex colours.

```go
scene, err := meshshader.NewScene(width, height, meshes)
if err != nil {
    return err
}
defer scene.Close()
dst := image.NewNRGBA(image.Rect(0, 0, width, height))
for _, packet := range frames {
    if err := scene.Render(packet, 0, dst); err != nil {
        return err
    }
    // Consume the linear RGBA pixels before rendering the next frame.
}
```

The scene retains its Vulkan device, pipeline, geometry and depth buffer. Each synchronous call uses the selected view's reverse-Z projection, tests meshlet bounds against the frustum on the GPU and dispatches `vkCmdDrawMeshTasksEXT`. Each meshlet contains at most 64 vertices and 64 triangles. Supply a tightly packed NRGBA destination. Submit one frame at a time, and recreate the scene when geometry or image size changes.

Previews use opaque depth testing, vertex colour, instance tint and directional lighting with channel masks. They omit material programs, textures, shadow maps and post-processing. The interactive scene renderer retains its compute meshlet culling and indexed draws. The native path requires Vulkan 1.3 with dynamic rendering, maintenance4 and `VK_EXT_mesh_shader`. Other builds and devices return `gfx.ErrUnsupported`.

After editing GLSL, run `go generate -tags trogon_meshshader ./graphics/render/pipeline/meshshader` on Linux with `glslc` and `sha256sum` on PATH. Commit the SPIR-V and `shaders.sha256` together. The default test suite checks the sources and binaries against that manifest without requiring a shader compiler.

## OpenColorIO

Use `bake.OCIOTransform` from `content/assets/bake`. Set `Config` to a trusted configuration, `Input` to a source space, then set either `Target` or both `Display` and `View`. Optional fields include `Looks`, `Size` and the Python executable. `Bake(ctx)` needs PyOpenColorIO 2 and returns a `gfx.ColorTable` sampled over the unit RGB cube. Use the renderer's colour table API and avoid applying the display transfer twice. Runtime playback needs only the baked table.

## Video textures

Use `video.OpenCompressed(ctx, path)` for local MP4 and WebM files. The default build expects `ffprobe` and `ffmpeg` on PATH. With `-tags trogon_gstreamer`, ship the [GStreamer helper](../media/video/README.md) beside the executable. It uses GStreamer 1.x, the QuickTime and Matroska demuxers, and a decoder plugin for the clip's codec.

The native build also accepts MP4 and WebM from `video.Open(reader, size)`, including an `io.SectionReader` into a bundle. It reads only from the supplied source. Opening scans the clip for frame timestamps. Playback streams frames on demand and restarts decoding for backward seeks. The decoder ignores audio. Keep the reader and context available until playback ends. Close the decoder or transfer ownership to a player. See [Mirrors and screens](mirrors-and-screens.md) for the player and texture setup.

## Related renderer options

- [Lighting](lighting.md) covers light channel masks and textured glass shadows.
- [Materials](materials.md) describes deeper transparency and displaced mesh readback.
- [Pixel GI](pixel-gi.md) explains the transparent layer budget.
- [Path tracing](path-tracing.md) and [high-end rendering](high-end-rendering.md) describe coverage, particles and Gaussian splats.
- [Shading rate](shading-rate.md) lists passes that support fixed and adaptive shading rates.
