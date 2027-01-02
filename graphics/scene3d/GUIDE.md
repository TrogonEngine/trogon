# Interactive 3D scenes

`scene3d` is a Go API for animated models, procedural meshes, lighting, camera controls and picking. It uses Trogon's renderer on desktop. The compact browser build uses WebGL 2. The [viewer](../../examples/viewer) runs the same scene code in both.

## A first scene

Run `go run ./examples/viewer` from the module root to open the radio. For a smaller program, put this in a new command in the module.

```go
package main

import (
    "log"

    "github.com/trogonengine/trogon/graphics/scene3d"
)

func main() {
    app := scene3d.New()
    scene := app.Scene()
    camera := scene.PerspectiveCamera(45)
    camera.Position = scene3d.Vec3{2, 2, 4}
    scene.DirectionalLight(0xfff2da, 3)

    ring := scene3d.Mesh(scene3d.Torus(1, .24, 80, 24), scene3d.Paint(0xe45328))
    scene.Add(ring)
    app.OrbitControls(camera)
    if err := app.Run(func(dt float32) { ring.RotateY(dt) }); err != nil {
        log.Fatal(err)
    }
}
```

Drag to orbit, right-drag to pan and scroll to zoom. WebGL also supports two-finger pan and pinch. Assign `app.OnPick` to receive the nearest visible mesh on click or nil on a miss. Picking tests triangles, points and line segments and skips hidden subtrees. It ignores texture transparency.

## Subdivision surfaces

Use `CompileSubdivision` to turn polygon faces into a reusable plan. The example builds a rounded cube with a sharp lower rim. Passing a new set of eight positions to `surface.Geometry` produces another pose without recalculating adjacency. Each result owns its vertices.

```go
points := []scene3d.Vec3{
    {-1, -1, -1}, {1, -1, -1}, {-1, 1, -1}, {1, 1, -1},
    {-1, -1, 1}, {1, -1, 1}, {-1, 1, 1}, {1, 1, 1},
}
faces := [][]uint32{
    {0, 2, 3, 1}, {4, 5, 7, 6}, {0, 1, 5, 4},
    {1, 3, 7, 5}, {3, 2, 6, 7}, {2, 0, 4, 6},
}
surface, err := scene3d.CompileSubdivision(ctx, len(points), faces, 3, scene3d.SubdivisionOptions{
    Creases: map[[2]uint32]float32{{0, 1}: 10, {1, 5}: 10, {5, 4}: 10, {4, 0}: 10},
})
if err != nil { return err }
geometry, err := surface.Geometry(points, nil, nil)
if err != nil { return err }
scene.Add(scene3d.Mesh(geometry, scene3d.Paint(0x13928a)))
```

Use one to five uniform levels. The zero value of `SubdivisionOptions` selects Catmull–Clark with sharp boundary corners. Choose `Scheme: "loop"` for a triangle mesh or `Scheme: "bilinear"` for flat interpolation. The optional second and third arguments to `Geometry` supply a UV pair and a linear RGBA color per control point. Use `Corners` and `Creases` for sharpness. Values below ten decrease by one per refinement step. Ten or above stays sharp. Each output samples the limit surface at the refined vertices and approximates it with triangles. Normals use the surrounding refined faces and split at persistent creases.

## Load and save

To show a model, replace the ring setup with the following block and use `app.Run(nil)` for a static scene.

```go
model, err := scene.LoadModel("car.gltf")
if err != nil {
    log.Fatal(err)
}
camera.Fit(model, float32(app.Width)/float32(app.Height))
if err := scene.Environment("studio.hdr"); err != nil {
    log.Fatal(err)
}
```

- `LoadModel` selects GLB, glTF, USD, USDZ, FBX, OBJ, PLY or STL from the path. It accepts local paths on desktop and HTTP or HTTPS URLs. Relative browser URLs resolve against the document. The server must allow the browser to read them. Load before entering the frame loop. A synchronous browser event handler must return before a fetch can complete.
- `scene.LoadGLTF` reads JSON glTF or a self-contained GLB. `scene3d.DecodeGLTF(ctx, data, resolve)` returns a detached model. Supply a `ResourceResolver` to provide buffers and images by decoded relative path. Pass nil to allow only inline resources. `object.WriteSceneGLTF(w)` exports the animated model as a single JSON document with a base64 buffer.
- `scene.LoadGLBBytes` attaches a model from memory. `scene3d.DecodeGLB` returns a detached group. Decode a replacement before removing the old model. Use `Object.Visit` to inspect every part.
- `Environment` prefilters a 2:1 Radiance HDR image with Trogon's IBL baker. `EnvironmentHDR` accepts bytes. Set `scene.Effects.EnvironmentBackground = true` to show the HDR map behind WebGL geometry.
- `object.WriteSceneGLB(w)` preserves the visible hierarchy, local transforms, cameras, punctual lights, skins, morph targets and clips. Export the model root to include the mixer. All joints of a visible skin must be in the export. Animated channels use their rest values when saved. Clip playback time and crossfades belong to the running viewer. Both `WriteSceneGLB` and `WriteSceneGLTF` retain [shader graphs and their live inputs](#saving-material-graphs-in-gltf).
- `object.WriteGLB(w)` flattens visible parts to world space at their current pose. This pose export uses the standard material without a shader graph. Both GLB writers embed images as PNGs. Raw GLSL and live camera feeds stay in the application. `WriteOBJ` and `WritePLY` export posed points, lines and triangles in scene units. `WriteSTL` saves only the triangles.

### Model coverage

Use [glTF 2.0](https://registry.khronos.org/glTF/specs/2.0/glTF-2.0.html) with an active scene. The JSON loader accepts multiple buffers, base64 data URIs and separate files in the model directory or its subdirectories. External resource paths must be relative, with no parent traversal, query or fragment. The GLB loader expects an embedded binary buffer. Supported data includes indexed and non-indexed points, line lists, line strips, line loops, triangle lists, triangle strips and triangle fans, node hierarchies, matrices, vertex colors, two mesh UV sets with independent `KHR_texture_transform` settings on each map, and float TRS arrays in `EXT_mesh_gpu_instancing`. The original UVs and per-map transforms survive scene export. Images can use JPEG, PNG, WebP or still AVIF. The viewer keeps authored tangents and their handedness. When missing it generates one tangent basis per mesh. It prioritizes the normal map, then the coat normal or anisotropy map. Maps or variants that need a different tangent basis share that basis.

The loader limits a model and its resources to 64 MiB, JSON metadata to 8 MiB, decoded images to 16 megapixels total, geometry to 2 million vertices and indexed geometry to 6 million indices. It expands sparse accessors, including morph targets, and rejects unknown required extensions. The [engine import pipeline](../../content/assets/GUIDE.md) has additional authoring options.

The loader reads [KHR_mesh_quantization](https://github.com/KhronosGroup/glTF/blob/main/extensions/2.0/Khronos/KHR_mesh_quantization/README.md) positions, normals, tangents and texture coordinates. Morph targets support signed position deltas and normalized signed normal and tangent deltas. Scene export writes float attributes and preserves point and line topology. Triangle strips and fans become triangle lists. The six-million-index budget includes six raster indices per point or segment.

The loader expands Draco triangles and both `EXT_meshopt_compression` and [KHR_meshopt_compression](https://github.com/KhronosGroup/glTF/blob/main/extensions/2.0/Khronos/KHR_meshopt_compression/README.md) buffer views. It transcodes Basis KTX2 textures. [EXT_texture_avif](https://gltf-transform.dev/modules/extensions/classes/EXTTextureAVIF) works with embedded images, base64 data URIs and external files. The decoder reads the primary still image as straight RGBA8. Export embeds its pixels as PNG. For an optional AVIF or Basis extension with a core image, the loader can use that image when Node.js or the browser Worker API is absent. The native codecs need Node.js on PATH. The browser version uses the embedded decoders in Web Workers and needs permission to create blob workers. Decode compressed models from a task or the frame loop so the browser can process worker responses.

### USD import and export

Open [Ferris](testdata/ferris.usdz) and select **Boardwalk**. Pause at one second and change **USD material purpose**. **Preview** gives all eight cabins a clay finish. **Full** turns the blue cabins purple. Changing the purpose reloads the source and clears local edits. The camera and playback position stay in place. [View the root layer](testdata/ferris.usda) or [regenerate the example](testdata/ferris.py).

Open [Octopus](testdata/octopus.usdz) and choose **Portrait**. Scrub **Timeline** from 0.5 to 1 second. The arms hold their curl for four frames while the body drifts, then switch to a second animation file at one second. [Inspect the root layer](testdata/octopus.usda) or [regenerate the example](testdata/octopus.py) with OpenUSD. **Save GLB** and **Save glTF** keep the motion. **Save pose**, **Save USDA** and **Save USDZ** capture one frame.

Open [Pinwheels](testdata/pinwheels.usdz) and choose **GardenView**. One wheel definition drives three differently sized pinwheels. Over two seconds the jade, vermilion and blue wheels make two, one and three turns respectively. [Inspect the root layer](testdata/pinwheels.usda) or [regenerate the example](testdata/pinwheels.py) with OpenUSD.

Open [Kettle](testdata/kettle.usdz) and select **Studio**. The spout and body use Catmull–Clark, the handle uses Loop and the lid rises as the body compresses. **Save GLB** exports the refined geometry and motion.

Open [Lanterns](testdata/lanterns.usdz) and choose **Twist**. Pause **Timeline** at one second. Both lanterns turn 162 degrees. Classic linear skinning pinches the left lantern near its middle. Dual quaternion skinning preserves the width of the right lantern. **Save GLB** or **Save glTF** to play both methods together in a glTF viewer.

Open [Ray](testdata/ray.usdz) and choose **Glide**. Pause **Timeline** and compare 0.5 seconds with 1.625 seconds. The fins and tail follow 33 sampled poses. **Save GLB** and **Save glTF** keep the animation. **Save pose** exports the current shape.

Open [Flight](testdata/flight.usdz) and select **Portrait**. Pause **Timeline** at 1.25 seconds to see the wing feathers fold. **Save GLB** and **Save glTF** preserve the animated joints and wing shapes. **Save pose**, **Save USDA** and **Save USDZ** capture the current frame.

Open [Bloom](testdata/bloom.usdz), select the **Front** camera and scrub **Timeline** to one second. The inner ring changes from petals to buds. **Save GLB** or **Save glTF** keeps the movement, shape changes and visibility keys.

Open the [animated orrery](testdata/orrery.usdz), choose **Portrait** and pause **Timeline** at one second. Under **More formats**, **Save USDZ** packages the current pose with PNG textures. **Save USDA** writes an editable text layer with material values only. **Save GLB** keeps the transform animation.

`scene3d.DecodeUSD(ctx, data, resolve)` reads a text layer (`.usda`), binary crate (`.usdc`), either encoding under `.usd`, or a [USDZ package](https://openusd.org/release/spec_usdz.html). A nil resolver works for self-contained files. The Go reader runs on desktop and WebAssembly. USDZ entries stay in memory and resolve only inside the package. For standalone layers, select the referenced files together. If you select several layers, choose the **USD root layer** in the sidebar. Relative file names follow the same rules as glTF.

- Mesh import handles polygon triangulation, face holes, material subsets, indexed normals, two UV sets, colors and opacity. The reader also accepts points, linear basis curves, cubes, spheres, cones and cylinders.
- The reader composes [sublayers](https://openusd.org/release/glossary.html#layerstack) in order, with the root strongest and the first sublayer stronger than later ones. It applies local overrides, direct class inheritance, selected variants, [references](https://openusd.org/release/api/class_usd_references.html), payloads and direct specializations. Explicit lists, additions, deletions, prepends, appends and reordering work on composition arcs and relationship targets. The reader converts [layer offsets and frame rates](https://openusd.org/release/user_guides/time_and_animated_values.html) to stage time. Scales must be positive.
- Each reference maps its source subtree into the destination namespace. Material connections, prototype targets and skeleton bindings follow that mapping. Relative files resolve from their authoring layer and must stay inside the root directory or USDZ package. A direct material binding with [strongerThanDescendants](https://openusd.org/release/api/class_usd_shade_material_binding_a_p_i.html) overrides child bindings. Unchanged static geometry can be shared across placements.
- [Material bindings](https://openusd.org/release/api/class_usd_shade_material_binding_a_p_i.html) apply to individual prims and face subsets after composition. A matching collection takes precedence over a direct binding on the same prim. Property order determines which matching collection wins. Descendants can override an ancestor unless the ancestor specifies `strongerThanDescendants`.
- [Collections](https://openusd.org/release/user_guides/collections_and_patterns.html) support nested include lists, exclusions, explicit membership and descendant expansion. Prim expressions support wildcards, recursive `//`, set operations, collection references, weaker expressions and predicates for built-in types, authored APIs, kinds, specifiers and variant selections. The reader evaluates prim membership only. It has no plugin schema registry.
- The default purpose is all-purpose. To request preview bindings, use `loader.SetUSDOptions(scene3d.USDOptions{SubdivisionLevel: 2, MaterialPurpose: "preview"})`, `trogon.load("ferris.usdz", {materialPurpose: "preview"})` or `./viewer ferris.usdz 1 preview`. The reader uses all-purpose bindings wherever the requested purpose has no match. The imported root lists available named purposes in `USDMaterialPurposes`. Exports store the selected materials and omit the collection rules.
- [USD value clips](https://openusd.org/release/api/_usd__page__value_clips.html) can drive supported tracks such as point positions, transforms and inherited visibility. An explicit set combines `assetPaths`, `primPath` and `active`. A clip takes over at its activation time and runs until the next activation. The optional `times` mapping can slow, pause, reverse or repeat motion. A pair of entries with the same stage time makes a jump. Trogon stores the outgoing value at the preceding representable float32 second.
- A numbered template such as `octopus/tide.###.usdc` expands from `templateStartTime` to `templateEndTime` using `templateStride` and optional `templateActiveOffset`. Fractional frame names such as `shot.####.##.usda` also work. Each set can name up to 256 files within the stage limits. For gaps in numbered files the resolver must return an error matching `fs.ErrNotExist`. An active explicit file must load successfully.
- Clip sets apply down the hierarchy. Use `clipSets` to select or order them. Local attribute values at or above the layer that names the clips take precedence. The reader uses `manifestAssetPath` when present, otherwise it discovers sampled attributes in the active files. A manifest default supplies missing samples. Without a default, gaps block the value unless `interpolateMissingClipValues` is enabled.
- Declare the hierarchy, bindings, transform operations and custom attributes on the stage. The reader takes only time samples from the clip files and loads them during import. The viewer combines supported tracks into one animation. Export keeps the resolved motion in glTF or GLB and discards the file layout. For direct sampling in Go, `anim.Rig.SampleClipAt` accepts a fractional time in key units and optional morph weights. The fixed simulation clock is unchanged.
- The reader converts units and the up axis, evaluates ordered transform operations and reads cameras, distant lights and sphere lights. It samples animated transforms at authored keys and intermediate frames to build one translation, rotation and scale clip. Results between keys can differ from the original stage.
- The [USD mesh schema](https://openusd.org/release/api/class_usd_geom_mesh.html) defaults to `catmullClark`. Trogon refines it, `loop` and `bilinear` twice by default. Author `subdivisionScheme = "none"` for ordinary polygon meshes. Pass `USDOptions{SubdivisionLevel: 0}` to `DecodeUSDWithOptions` or `loader.SetUSDOptions` for the original cage. Levels one through five sample progressively finer surfaces within the model budgets.
- The reader handles boundary and triangle rules, corners, crease chains, holes, material subsets, vertex and varying attributes, and face-varying UV charts. Positions stay shared across UV and material seams. Subdivision regenerates normals. Sharpness and interpolation settings must stay constant. Complex face-varying junctions may differ from OpenSubdiv.
- Sampled control positions use the same subdivision plan for every frame. Skinned or shape-driven cages deform on the CPU before refinement. Their GLB and glTF exports use the sampled morph path described below. USD pose exports write the final triangles with subdivision disabled. Keep the original stage to edit its control points and creases.
- For [USD point-based geometry](https://openusd.org/release/api/class_usd_geom_point_based.html), the reader evaluates time-sampled points, normals, both UV sets, display color and opacity. Matching arrays interpolate between keys. Changes to the point count, face and curve indices, holes, material subsets or primvar indices switch geometry at the authored time. Meshes without normals get smooth normals at each sample. Intermediate shading interpolates these normals.
- The reader stores one rest pose and a morph target for each later sample. Two neighbouring frames suffice for ordinary playback. Clips with over 512 intervals split into sections of at most 64 intervals with shared endpoints. The complete stage has budgets of two million vertex deltas and 400,000 animation keys. A mesh with a skeletal binding needs a single section and fixed topology.
- [UsdSkel](https://openusd.org/release/api/_usd_skel__schemas.html) supports both `classicLinear` and `dualQuaternion` under a `SkelRoot`. Meshes inherit `primvars:skel:skinningMethod` and can override it locally. Meshes can inherit skeletons, local joint order, geometry bind matrices and joint influences. Each reference has its own joint transforms. Unanimated joints use local rest transforms or fall back to the bind pose.
- Joint indices and weights can be constant or per vertex, with optional index arrays. Repeated joints combine before the four strongest influences are selected and normalized. The limit is 128 joints per skeleton. A mesh with more than four influences per point may deform differently after import.
- For dual quaternions, Trogon separates stretch from rotation and translation in skeleton space. It aligns rotations with the strongest influence before blending. Identical joint and weight combinations share one GPU palette entry. Over 128 distinct combinations or a separate normal transform on a triangle mesh use CPU deformation. Bounds, picking and pose exports evaluate the same transforms.
- Animated GLB and glTF exports bake dual quaternion leaves to [morph targets](https://registry.khronos.org/glTF/specs/2.0/glTF-2.0.html#morph-targets) on one USD timeline. Ordinary skins remain rigged. The export keeps authored keys and adds samples at up to 48 Hz within the 512-target and two-million-delta budgets. Motion between samples is a linear approximation. Use the USD source to edit the dual quaternion rig.
- Blend shapes support dense and sparse point and normal offsets. Each mesh can store up to 512 combined targets, including intermediate shapes and cached poses. The reader adds keys where a weight crosses an intermediate target, including when the motion reverses. Shapes apply before skinning.
- [PointInstancer](https://openusd.org/release/api/class_usd_geom_point_instancer.html) reads ordered prototypes, nested instances, position, orientation and scale samples. Each copy shares its prototype geometry. Indexed and unindexed display colors and opacity multiply the prototype appearance. The reader uses signed 64-bit IDs for inactive and invisible copies, falling back to row numbers when IDs are absent. A clip can change prototype indices, IDs and visibility while keeping the row count fixed.
- Animated GLB and glTF exports use a separate scale track with stepped keys for each switching branch. The viewer excludes fully collapsed branches from rendering, picking, bounds and pose exports. The model inspector counts all mesh nodes, including alternative shapes. Performance counters describe the current frame.
- [USD Preview Surface](https://openusd.org/release/spec_usdpreviewsurface.html) support covers base color, opacity, metallic, roughness, normal, emissive and occlusion maps plus common material values. Channels combined into one texture must share UV settings.
- `object.WriteUSDA(w)` and `object.WriteUSDZ(w)` save the visible hierarchy in metres with Y up. `Loader.Export` accepts `usda`, `usd` (text) or `usdz`. Binary crates are read-only.

#### Choosing USD variants in Go

The viewer uses authored selections and loads payloads by default. Pass choices by composed prim path, set and variant to the decoder or a loader. For example, this changes only the centre wheel.

```go
options := scene3d.USDOptions{
    SubdivisionLevel: 2,
    VariantSelections: map[string]map[string]string{
        "/Garden/North": {"enamel": "Jade"},
    },
}
model, err := scene3d.DecodeUSDWithOptions(ctx, packageBytes, nil, options)
```

An empty selection disables that set. Set `SkipPayloads: true` to import just the layers outside payloads. `loader.SetUSDOptions(options)` copies the choices for future loads. The viewer saves the composed result. Keep the original layers to change selections, placement or timing later.

This is a subset of USD. Flatten stages that use relocates, custom collection predicates, cross-namespace inheritance or complex combinations of composition arcs. The reader handles common crate types from version 0.4 onward. It omits velocity-based extrapolation and general shader networks. Point instancers require a fixed row count and support up to 100,000 rows across the model, subject to node and animation limits. Bake velocity-driven motion to sampled positions and orientations. Per-instance colors and opacity are static. The total model limit is 64 MiB. Packages allow up to 1,024 uncompressed entries and the reader loads up to 256 layers. The [fixture generator](testdata/orrery.py) uses OpenUSD to write all three encodings.

### FBX import

Open [koi.fbx](testdata/koi.fbx), select **Reef** and scrub **Swim**. For a file with a separate texture, select [panel.fbx](testdata/panel.fbx) and [glaze tile.png](testdata/maps/glaze%20tile.png) together. Use **Save GLB** or **Save glTF** to take the animation to another viewer.

`scene3d.DecodeFBX(ctx, data, resolve)` reads binary and ASCII FBX into a detached group. `LoadModel` and `Loader.Load` also recognize FBX by extension. The decoder runs [ufbx](https://ufbx.github.io/) in a fresh WebAssembly instance on Node.js or a browser worker. No network or tool installation is needed in the browser. Embedded textures work with a nil resolver. External images follow the same relative path and total file size rules as glTF. The 64 MiB model limit also applies after conversion.

The importer uses metres and a right-handed Y-up coordinate system. It triangulates polygons, preserves material assignments, shares repeated mesh instances and carries vertex colors, normals and two UV sets. It imports base color, metallic and roughness factors, opacity and emission, plus base color, normal and emissive images. Perspective and orthographic cameras and point, directional and spot lights use the node hierarchy. Lighting units and material conversions are approximate.

Each animation stack becomes a clip starting at zero. Curves are baked to linear and quaternion keys. Skinning uses the strongest four influences and linear blending. The importer accepts one skin with up to 128 joints per mesh, including a mesh joint if unweighted vertices need one. Blend shapes support up to 16 targets in total, including progressive targets. Procedural materials, layered texture blending, secondary UV selection per image, dynamic light properties, constraints, NURBS surfaces, vertex caches and FBX export are outside this path.

[The Blender generator](testdata/koi.py) records evaluated positions before exporting the FBX. The native test follows the same vertices at six times before and after a GLB round trip. The browser interoperability test checks both files against those samples with Three.js.

### OBJ, PLY and STL

`scene3d.DecodeOBJ(ctx, data, resolve)` supports points, polylines, polygon faces with up to 1,024 corners, positive and negative indices, groups, smoothing, UVs, normals and RGB vertex colors. It triangulates simple concave faces. Use one MTL path per `mtllib` line. With a nil resolver, material names get editable white materials. OBJ export writes individual points, independent line segments with RGB vertex colors, and triangle positions and faces. OBJ groups adjacent polylines into line segments.

Open [vessel.obj](testdata/vessel.obj), [vessel.mtl](testdata/vessel.mtl) and [glaze tile.png](testdata/maps/glaze%20tile.png) together. A single tile supplies the vase's glaze, surface relief, metallic and roughness maps. Save as GLB for a self-contained copy with its materials.

- MTL accepts diffuse, emissive and specular colors (`Kd`, `Ke`, `Ks`), opacity (`d` or `Tr`), shininess (`Ns`), metallic and roughness factors (`Pm`, `Pr`) and index of refraction (`Ni`, clamped to 1–3).
- Supported maps are `map_Kd`, `map_Ke`, `map_Ks`, `map_d`, `map_Pr`, `map_Pm`, `norm`, `bump` and `map_Bump`. Explicit normals take precedence over height maps. Height maps become tangent-space normals from neighboring texels. Static normal-mapped triangles retain their tangent basis in GLB and glTF.
- Use `-s` for scale, `-o` for offset and `-clamp on` for clamped edges. The importer adjusts the vertical offset when converting OBJ coordinates. It accepts negative scales, one to three components and filenames with spaces. Use `-mm base gain` to remap image values and `-bm` for bump strength. Scalar maps default to luminance. Set `-imfchan` to `r`, `g` or `b` for a color channel, `l` for luminance, or `m` or `a` for alpha.
- Color and opacity share one UV transform and sampler. Roughness and metallic share another. Use matching options within each pair. If dimensions differ, the importer samples both images at the larger width and height using nearest neighbors. Decoded and generated images share the 16-megapixel budget.

`scene3d.DecodePLY(ctx, data)` reads ASCII, little-endian binary and big-endian binary PLY 1.0. It handles XYZ positions, normals, UVs, vertex RGB or RGBA, polygon faces, and edges with vertex1 and vertex2 indices. The reader clips concave faces into triangles. Vertex-only files become point clouds. Unsigned color channels are normalized by their declared range. Floating color channels use 0 to 1. RGB is interpreted as sRGB and alpha is linear. The reader limits headers to 64 KiB, each face to 1,024 corners and point-only files to one million points.

`object.WritePLY(w)` writes binary little-endian PLY. It stores posed world positions, transformed normals, primary UVs and 8-bit vertex colors multiplied by the base tint. Textures, animation and scene hierarchy are omitted. For files mixing points with faces or edges, Trogon records the point indices in a separate `point` element. Other readers may ignore this element or the edges.

`scene3d.DecodeSTL(ctx, data)` accepts ASCII and binary STL with up to 666,666 facets. It computes missing normals from triangle winding. STL export uses binary records and returns an error if the model contains no triangles. Both directions keep scene units.

### Model cameras and lights

Use the camera nodes of an attached model to follow animated transforms. The free camera retains its target while you switch views.

```go
if cameras := model.Cameras(); len(cameras) > 0 {
    scene.UseCamera(cameras[0])
}
// Later, return to orbit controls.
scene.UseCamera(nil)
```

`model.Cameras()` returns nodes in depth-first order. `node.WorldCamera()` gives a snapshot of the current view. A node's `Lens` stores the glTF projection with the perspective field of view in radians or the orthographic half-extents in scene units. Rendering and ray picking follow the selected camera. Detaching it restores the free camera.

Nodes with `Punctual` hold point, spot or directional lights from [KHR_lights_punctual](https://github.com/KhronosGroup/glTF/blob/main/extensions/2.0/Khronos/KHR_lights_punctual/README.md). The first visible directional light replaces the studio sun. WebGL shades additional directions directly. Native and WebGPU approximate them with distant lights. Set `scene.DisableNodeLights = true` to use only the scene's lighting rig.

Run `go run ./examples/viewer robot 1` for Pip's animated portrait. In the browser, choose **Pip** and switch to **Portrait** or **Profile**, or call `trogon.cameras()` to list the names and `trogon.camera(2)` to select Profile. Index 0 returns to orbit. Toggle **Model lights** to compare the lighting rigs.

### Material variants

The model root exposes [KHR_materials_variants](https://github.com/KhronosGroup/glTF/blob/main/extensions/2.0/Khronos/KHR_materials_variants/README.md) through `model.Variants`. Read `Names()` and call `Select(1)` for the first option. `Select(0)` restores the original materials. Missing mappings fall back to the default for that mesh. To author a set, assign `model.Variants = &scene3d.MaterialVariants{}` and call `Add("Blue", map[*scene3d.Object]*scene3d.Material{part: scene3d.Paint(0x2255aa)})` before switching.

The viewer's table radio includes **Lagoon** and **Midnight**. Try `window.trogon.variants()` and `window.trogon.variant(2)`. Edits to a mapped mesh follow the selected variant. A scene GLB or glTF includes the original materials and the complete list of alternatives. Reopening starts at the original appearance. **Save pose** exports just the active look.

### Animation

Run `go run ./examples/viewer robot` for Pip, a textured example with six joints, two clips and blinking morph targets. Regenerate the fixture with `go generate ./examples/viewer`.

```go
model, err := scene.LoadGLB("character.glb")
if err != nil {
    log.Fatal(err)
}
mix := model.Mixer
if mix != nil {
    mix.Loop = true
    mix.Play(0)
}
err = app.Run(func(dt float32) {
    if mix != nil {
        mix.Update(dt)
    }
})
```

- `mix.Clips()` returns names and durations in seconds. Use `Pause`, `Resume`, `Seek(seconds)`, `Speed` and `CrossFade(index, seconds)`. Negative speed plays backwards. A new transition during a fade starts from the current blended pose.
- Use `mix.SetLayer(1, .6, true)` to add 60% of clip 1 to the base motion. In the viewer use **Animation layer** or `trogon.layer(1, .6, true)`. The final flag chooses additive motion relative to the bind pose. With `false`, the layer interpolates towards the sampled clip. Only channels keyed by that clip participate. Layers run in insertion order, including during crossfades. They share the base speed, pause and loop controls. `Seek` positions every layer. `Play` restarts them. Set a layer's weight to zero to remove it. In Go, inspect `mix.Layers()` or call `mix.ClearLayers()`. Scene export keeps source clips, while pose export captures the combined result.
- The mixer accepts float TRS and morph channels with linear, step or cubic interpolation. It samples the active scene. Skinning supports four influences per vertex and 128 joints per skin. A mesh may store up to 512 targets. Up to 16 nonzero weights can run on the GPU at once. Denser blends use the CPU to retain all contributions. Edit the elements of `Object.Weights` in place for manual poses.
- [glTF morph targets](https://registry.khronos.org/glTF/specs/2.0/glTF-2.0.html#_morph_targets) can displace either texture coordinate set and RGB or RGBA vertex colors. The target needs a matching base attribute. The reader accepts floats and normalized signed or unsigned bytes and shorts. RGB deltas leave alpha unchanged. Accumulated color channels are clamped to 0–1. The loader preserves target order and exports floating-point deltas.
- Native, WebGPU and WebGL 2 blend position, normal, tangent, UV and color deltas on the GPU before skinning. A shared mesh keeps its rest vertices. Instances provide their own weights and joint palettes. WebGL 2 uploads the changed palette once per skin per frame, shared across cameras and eyes. It uses per-joint bounds for culling. Picking, exact bounds and pose export still evaluate the pose on the CPU.
- Points, line pairs, strips and closed loops use GPU skinning with or without morph targets. Each endpoint has its own four joint influences. The shader transforms both endpoints before projecting a stroke at its requested pixel width. A mesh used by both rigid and skinned nodes keeps separate uploads. The CPU handles meshes whose attribute targets require rebuilding a generated tangent basis. This preserves the UV set, transform and handedness of the original normal map.
- WebGL 2 limits the floating-point delta texture to 64 MiB and the device's maximum texture dimensions. Point and line expansion uses the same texel budget across all chunks. Attribute targets also have a conservative 128 MiB storage buffer budget. A mesh that exceeds the applicable limit uses a CPU pose. Unskinned CPU poses can share a cached upload at identical weights.

### Loading during playback

A zero-value `scene3d.Loader` manages concurrent requests. Call `defer loader.Close()`, then start `pending := loader.Load(ctx, url, "")` to infer a built-in format. Receive a result from the buffered channel in the frame callback and attach `result.Model` only when `result.Err` is nil. Cancel the context to abort a request. `loader.Progress()` reports bytes, known sizes and finished or failed counts. `loader.LoadBundle(ctx, url, "gltf", files)` restricts resource loading to a map of selected filenames and URLs. Exact paths take precedence over unique basenames.

`loader.StreamTexture(ctx, previewURL, fullURL)` yields images of increasing resolution. Assign each to the base map of a new material on the frame thread. Register custom file handlers with `loader.Register(ext, scene3d.Codec{Decode: decode, Encode: encode})`. Use them through `loader.Load(ctx, path, ext)` and `loader.Export(object, ext, writer)`.

## Scene ownership

Use `Group` or `Mesh` to create objects. An object has one parent. `Add` reparents it and rejects cycles. `Remove` detaches it. Positions are in world units, Y is up and rotations use radians. A camera's vertical field of view uses degrees. `Camera.Fit` frames a visible subtree at a given width-to-height ratio.

Share geometry and material pointers across instances. Keep their data and textures immutable after upload. To edit a part, copy its material, change the copy and assign its address to that part. Transforms and visibility can change every frame. Make changes on the frame thread. A native host can call `NewRenderer(deviceRenderer).Append` with an empty frame packet. Keep the adapter across frames and close it before closing the renderer. Use the default 64-pixel probe size for HDR lighting.

`Box`, `Sphere`, `Cylinder`, `Cone`, `Torus` and `Lathe` create reusable geometry. Supply positive dimensions. `Triangles` accepts indexed positions and optional normals and UVs. `Tube` follows a polyline, including samples of `Bezier` or `CatmullRom`. `Extrude` supports simple concave outlines. `ExtrudeContours` fills nested outlines by the even-odd rule. `TextGeometry` takes TrueType or OpenType bytes and shapes each line with the same bidirectional layout, OpenType substitutions and fallback fonts as the UI. Line spacing is 1.2 em. Use `TextLineGeometry(line, scale, depth)` to extrude a line from `presentation/text/shape` with a custom family or weight. The viewer's **Greetings** study uses `{kind:"text", text:"Olá", bold:true, depth:.095}`. The study format accepts up to 256 characters per text mesh. Use a separate mesh for each line. Outlines must have vector glyphs. `Parametric`, `BezierSurface` and `NURBSSurface` sample patches. `Line` creates solid or dashed tubes. `Sprite` and `Points` share camera-facing quads.

### Pixel-sized points and lines

```go
positions := []scene3d.Vec3{{-1, 0, 0}, {0, 1, 0}, {1, 0, 0}}
colors := []scene3d.Color{scene3d.RGB(0x24aaff), scene3d.RGB(0xffffff), scene3d.RGB(0xff7744)}
line, err := scene3d.NewPrimitive(scene3d.LineStrip, positions, colors, nil)
if err != nil {
    return err
}
paint := scene3d.Paint(0xffffff)
paint.LineWidth = 3
scene.Add(scene3d.Mesh(line, paint))
```

Choose `PointList`, `LineList`, `LineStrip`, `LineLoop` or `TriangleList`. Supply linear RGBA colors or nil. A nil index list draws the positions in order. Line lists use pairs, strips join consecutive positions, and loops close the last segment. `Geometry.Points()`, `Lines()` and `Triangles()` report source counts, as do the matching frame statistics.

Points are squares, four framebuffer pixels wide by default. Line segments have flat ends and default to two pixels. Change `Material.PointSize` and `LineWidth` before assigning the material. Points and lines use unlit base color, vertex tint, the base texture and alpha settings. They cast no shadows. The renderer expands up to 65,536 points or segments per upload. Camera motion reuses the uploaded data. The glTF material's `extras.trogon` object stores both sizes. Other viewers can choose their own widths.

### Camera and interaction

`scene.OrthographicCamera(height)` takes a vertical span in world units. Both projection modes support fit, orbit, pan, zoom, trackball, first-person and fly movement. `scene.Raycast(x, y, aspect)` accepts normalized coordinates with Y up and returns a world point, interpolated normal, UV, barycentric coordinates, distance and primitive index. For points and lines the hit includes the center or the position on the segment, the primitive type and its zero-based index in `Face`. `Raycast` uses the last rendered height or 720 before the first frame. Use `scene.RaycastViewport(x, y, width, height)` to give explicit framebuffer dimensions. `camera.BeginDrag(hit)` returns a grab that handles parent transforms. `app.TransformControls(mesh, scene3d.Translate)` attaches axis handles. Use `Rotate`, `Scale` or a nil mesh to detach.

### Picking through overlapping meshes

Use `scene3d.Raycaster` to return multiple hits in increasing distance order. For example, this query selects up to eight primitives on layers 0 and 2. It ignores objects closer than 0.1 world units or farther than 100.

```go
ring.PickLayers = 1 << 2
query := scene3d.Raycaster{
    Layers: 1 | 1<<2, Near: 0.1, Far: 100, Limit: 8,
    PointThreshold: 0.05, LineThreshold: 0.02,
}
hits := query.IntersectViewport(scene, 0, 0, 1280, 720, nil)
for _, hit := range hits {
    log.Println(hit.Object.Name, hit.Distance, hit.Point, hit.Indices, hit.UV)
}
// Reuse the slice for a world-space ray.
hits = query.IntersectRay(scene, scene3d.Vec3{0, 0, 5}, scene3d.Vec3{0, 0, -1}, hits)
```

- `Intersect` uses the same coordinates and aspect ratio as `scene.Raycast`. `IntersectViewport` also takes framebuffer dimensions. Both honor camera clipping planes. `IntersectRay` takes an origin and a direction in world space. The scene camera still controls billboards and detail levels.
- Set `PickLayers` on each mesh. A mesh with a zero mask uses layer 0. A query with a zero mask accepts all layers. Use `Filter` for a predicate on each matching visible leaf before deformation. The filter must leave the scene unchanged. Neither layer masks nor filters change rendering.
- The zero value of `Raycaster` returns all distances and hits. A positive `Limit` keeps only the closest hits. A ray along a shared edge can hit both triangles. Ties preserve traversal order. A hit uses the current pose, the active detail level and the material's sidedness. Picking ignores texture alpha.
- Positive point and line thresholds specify circular radii in world units, including line ends. Zero uses the pixel footprint. `Point` is the point center or the position on the segment. `DistanceToRay` is its perpendicular distance from the ray. `Indices` gives up to three source vertex indices in the same order as `Barycentric`. `UV` and `UV1` are interpolated before texture transforms. Check `HasUV1` for the second set.

In the browser, `pick` returns the closest hit or `null`. `pickAll` and `raycast` return arrays. The default limit is 1,024 hits and the maximum is 4,096. Set `pickLayers` on meshes in `trogon.render`. Each hit includes `indices`, `barycentric`, `distanceToRay` and `uv1` (null if absent). WebXR selections use the same record.

```js
const hits = trogon.pickAll(0, 0, {layers: 5, limit: 8})
const edges = trogon.raycast([0, 0, 5], [0, 0, -1], {lineThreshold: 0.02})
```

### Lighting, surfaces and effects

- `PointLight`, `SpotLight` and `AreaLight` append editable lights. Distances use world units. Spot angles are half-angles in radians. WebGL shades up to 16 local lights, samples rectangles at four points and casts a filtered shadow from the sun. The Trogon renderer also supports local shadows.
- `Material.Surface` holds clearcoat, sheen, anisotropy, iridescence, transmission, thickness, absorption, specular response and index of refraction. Set `Material.Unlit` for unlit shading. WebGL refraction samples the opaque scene and cannot show objects outside the frame.
- GLB import and export support 17 texture roles. The four core maps are base color, metallic-roughness, normal and emissive. `LayerMaps` adds occlusion, clearcoat weight, roughness and normal, transmission, thickness, iridescence weight and film thickness, sheen color and roughness, anisotropy, specular strength and tint. Nil `NormalScale`, `CoatNormalScale` and `OcclusionStrength` mean 1. Use `material.Samplers[scene3d.MapBase]` and the other map indices to set filtering and wrapping.
- Set `material.Transforms[scene3d.MapBase] = &scene3d.TextureTransform{Scale: scene3d.Vec2{2, 1}, Rotation: .25}` to scale and rotate the base map. Rotation is in radians. Use `material.SetUVSet(scene3d.MapBase, 1)` for the second UV set. A nil transform is the identity. An explicit zero scale collapses the corresponding axis.
- Native and WebGPU keep ordinary core images in hardware texture bindings. Extra maps and core maps with custom transforms or samplers share a single atlas. The shader uses each map's original resolution, mip levels, wrap modes, filters, color space and UV set. WebGL reserves eight fragment texture units, shares matching extra bindings and uses an atlas for the extra images if they exceed the remaining units. An atlas holds up to 8192 × 8192 RGBA texels including mip levels and descriptors, subject to the device's texture limit.
- For colored refraction, set `Transmission`, `Thickness` and `Dispersion`. The [glTF dispersion value](https://github.com/KhronosGroup/glTF/blob/main/extensions/2.0/Khronos/KHR_materials_dispersion/README.md) is 20 divided by the Abbe number. Zero disables the effect. WebGL traces three color channels in screen space. Native and WebGPU request the renderer's spectral glass pipeline. The viewer's **Crystal** study uses this effect.
- `Material.Graph` accepts Trogon's `ShaderGraph` with one-based node references. `Material.GLSL()` validates the WebGL subset. A trusted Go caller may append a WebGL 2 fragment body via `Material.Fragment`, which can edit `paint`, `mr` and `glow`. The playground only accepts declarative graphs.
- `scene.Effects` has bloom, occlusion, fog and a lens with motion blur, focus distance, defocus and vignette. WebGL uses screen-space approximations, height fog with ray-marched sun shafts and optional reflections. `Effects.Filters` accepts ordered GLSL function bodies on WebGL. Each receives `vec3 rgb` and `vec2 uv` and returns an RGB value. For example, `return vec3(dot(rgb, vec3(.2126,.7152,.0722)));` converts to grayscale.
- Assign a `NewRenderTexture(camera, width, height)` result to `material.View`. WebGL excludes screens and transmissive materials from secondary views. Native views can sample the previous frame of their own feed.

### Vertex graphs

Use a vertex graph to move the surface itself. Try **Trade winds** in the playground. Pause the clock, set **Uniform 0 → X** to zero, then restore it to 1. **Y** sets the angular speed in radians per second. The left edge stays attached to the pole. **Sea anemone** combines a displacement along the rest normal with a material graph. **Wave loom** moves the endpoints of 23 line strips.

Each target adds an object-space offset times a scalar weight. When offsets use only rest attributes and weights use only frame data, Trogon computes the offsets once and updates the morph weights from the live clock and uniforms. The renderer uses the same targets for the color and shadow passes. Picking, bounds and pose export evaluate the same deformation on the CPU.

```js
const vertexGraph = trogon.vertexGraph(g => {
  const phase = g.multiply(8, g.u())
  const scale = g.multiply(.25, g.u())
  const t = g.multiply(g.time(), g.y(g.uniform(0)))
  const gain = g.x(g.uniform(0))
  return [
    {offset: g.vec3(0, 0, g.multiply(scale, g.sin(phase))),
     weight: g.multiply(gain, g.cos(t))},
    {offset: g.vec3(0, 0, g.multiply(scale, g.cos(phase))),
     weight: g.multiply(gain, g.sin(t))}
  ]
})
trogon.render({
  uniforms: [[1, 2.2, 0, 0]],
  meshes: [{kind: 'plane', scale: [3, 1.8, 1], color: '#0e96a5',
            doubleSided: true, vertexGraph}]
})
```

The plane has 64 × 40 cells. The two targets above evaluate a travelling sine wave. Both the vec3 `offset` and scalar `weight` can use any combination of local position, normal, UV, time, constants and uniforms. Graphs accept 128 nodes and 16 targets. The [builder types](../../examples/viewer/trogon.d.ts) list the math operations. Both surface and vertex builders expand `repeat(count, initial, step)` for up to 32 iterations and `transform3(point, row0, row1, row2)` into ordinary nodes.

Try **Tidal lens**. Set **Uniform 0 → X** to 7 to change the spatial frequency. The following example also computes the normal from the slope of the wave.

```js
const vertexGraph = trogon.vertexGraph(g => {
  const frequency = g.x(g.uniform(0))
  const phase = g.add(g.multiply(g.u(), frequency), g.time())
  const slope = g.multiply(-.1, g.multiply(frequency, g.cos(phase)))
  return {
    targets: [{offset: g.vec3(0, 0, g.sin(phase)), weight: .1}],
    normal: g.vec3(slope, 0, 1)
  }
}, {margin: .3})
trogon.render({uniforms: [[7, 0, 0, 0]], meshes: [
  {kind: 'plane', color: '#329897', doubleSided: true, vertexGraph}
]})
```

**Pulse garden** samples an image with `g.texture(uv)`. Supply `texture: {width, height, rgba}` in the builder options, with top-down linear RGBA8 bytes encoded as base64. Go uses `VertexTexture` with raw bytes and a `sample` node. Each graph can use one image up to 1024 × 1024 with nearest sampling and clamped UVs.

In Go, call `WithVertexGraph` on the mesh. It returns a new geometry that can be shared by several meshes. The source stays unchanged. Read an independent copy with `geometry.VertexGraph()`. IDs start at 1.

```go
g, err := scene3d.Sphere(1, 64).WithVertexGraph(scene3d.VertexGraph{
    Nodes: []scene3d.ShaderNode{
        {Op: "normal"}, {Op: "parameter", Value: .15},
        {Op: "multiply", Inputs: []int{1, 2}},
        {Op: "time"}, {Op: "sin", Inputs: []int{4}},
    },
    Targets: []scene3d.VertexTarget{{Offset: 3, Weight: 5}},
})
if err != nil {
    return err
}
scene.Add(scene3d.Mesh(g, scene3d.Paint(0x137e91)))
```

The fast path uses precomputed morph targets, including normal and tangent deltas for triangles. A study can contain up to two million vertex deltas. Graphs with mixed inputs, a normal output, a texture, a positive margin, existing skin or morph data, or `Direct: true` run per vertex. They read the morphed attributes before skinning and leave clip weights intact. An omitted normal output keeps the incoming normal. Subdivision and a second graph on the same geometry are unsupported.

Set `margin` to a conservative maximum displacement in world units, including object scaling, to enable GPU vertex expressions on triangles. A margin that is too small can clip shadows or cull a visible mesh. WebGL 2 uses GLSL and the native and WebGPU renderers use WGSL. The latter two reserve the unused emission binding for vertex textures when emission is zero. The CPU evaluates graphs without a margin, strokes, points, dual quaternion meshes and incompatible GPU layouts. On native and WebGPU this includes surface graphs, layer atlases and vertex textures competing with emission.

**Save GLB** and **Save glTF** retain the graph under `extras.trogon.vertexGraph`. Other players see the current morph weights for precomputed graphs and the underlying mesh for direct graphs. **Save pose** captures the exact deformed mesh. **Save motion · 4 s** exports a standard morph animation sampled at 24 intervals per second starting at the current shader time. Use `trogon.export('motionGLB')`, `trogon.export('motionGLTF')` or Go's `WriteVertexAnimationGLB(w, seconds, intervals)` and `WriteVertexAnimationGLTF`. The sampled clip freezes uniforms and does not bake fragment effects. Direct graphs need one target per interval. Use 1–512 intervals within the two-million-delta budget, on meshes without an existing skeleton or morph clip.

### Compute shaders

`scene3d.NewCompute(renderer.Device(), wgsl, bindings...)` creates a reusable compute pipeline from application code. Each `scene3d.ComputeBuffer{Size: 32, ReadOnly: true}` defines one storage binding in group 0. The entry point is `main`. Sizes and offsets are bytes aligned to four. Call `Write(slot, offset, bytes)` before `Dispatch(x, y, z)`. Use `Read(slot, offset, dst)` on devices with readback support. Close the kernel before its device. The browser API requests its own WebGPU device and can run alongside a WebGL viewer when WebGPU is available.

```js
const kernel = await trogon.createCompute(`
  @group(0) @binding(0) var<storage, read_write> values: array<f32>;
  @compute @workgroup_size(4)
  fn main(@builtin(global_invocation_id) id: vec3<u32>) {
    values[id.x] *= values[id.x];
  }`, [{size: 16}])
try {
  kernel.write(0, new Float32Array([1, 2, 3, 4]))
  kernel.dispatch(1)
  console.log(new Float32Array(await kernel.read(0))) // 1, 4, 9, 16
} finally {
  kernel.close()
}
```

### Live shader graphs

In the browser, call `trogon.graph` to build a reusable graph. The callback returns the material outputs. Numbers become scalar constants, repeated expressions share a node and component-wise math broadcasts scalars across a vector.

```js
const graph = trogon.graph(g => ({
  color: g.mix(g.vec3(.02, .055, .16), g.xyz(g.uniform(0)), g.abs(g.sin(g.time())))
}))
trogon.render({
  uniforms: [[.01, .66, .51, 1]],
  meshes: [{kind: 'sphere', graph}]
})
```

Try these calls separately in the viewer console. Editing a uniform or the clock leaves the compiled program in place.

```js
trogon.shaderTime(1)                  // Pause one second into the animation.
trogon.uniform(0, [.6, .03, .9, 1])  // Change the endpoint to violet.
trogon.shaderTime(1, false)           // Resume from the same time.
```

`trogon.shaderTime()` reads the clock. `trogon.uniform(0)` reads the first of 16 scene-wide vec4 slots. In Go, set `scene.Shaders.Uniforms[0]` to a `scene3d.Vec4`. `App.Run` advances `scene.Shaders.Time` in seconds when a graph output uses time. Set `scene.Shaders.Paused` to drive the clock manually.

A graph has at most 128 nodes. Each can use earlier nodes by one-based ID. The [builder types](../../examples/viewer/trogon.d.ts) list the operations. Use vec3 values for `color`, `glow` and world-space `normal`. Use scalars for roughness, metallic, occlusion, individual color channels and other outputs. Set either the complete color or individual channels. Opacity can depend on constants, primary UVs and supported material maps so the depth, shadow and picking passes can evaluate it too.

In **Scene playground**, run edits before choosing **Save study**. Use **Open study** to reload the resulting JSON `.scene` file, or run `./viewer Opal.scene` on desktop. The file retains the recipe, graph, edited mesh transforms and materials, shader clock and uniforms. It omits the current camera and viewer controls. `trogon.export('scene')` returns the same bytes for a playground study. Use the study format to keep editing the recipe, including unused textures and parameters.

#### Saving material graphs in glTF

**Save GLB** and **More formats → Save glTF** keep the graph with the geometry. Open the result as a model in Trogon to resume playback, scrub the shader clock or edit a uniform. **Save pose** and USD exports omit the graph. They do not bake its appearance into an image.

A material stores its validated graph and image bindings in `extras.trogon`. Images use regular glTF textures and samplers. A graph and a base map can share the same embedded PNG. The selected scene stores the clock and referenced uniform values under `extras.trogon.shaderInputs`. Trogon omits unused private images and clears unused uniform slots. Other viewers can display the standard material. Set a base map or color that works on its own. Tools that discard application metadata can remove the graph.

In Go, `model.ShaderState()` returns a copy of the saved inputs and a boolean indicating whether they exist. After `scene.Add(model)`, the method reads the live scene inputs. An empty scene with default inputs adopts the first model's settings. Adding a second model leaves the shared clock and uniforms alone. To apply a specific model's settings to a populated scene, read its inputs before attaching it.

```go
model, err := scene3d.DecodeGLB(data)
if err != nil {
    return err
}
if saved, ok := model.ShaderState(); ok {
    scene.Shaders = saved
}
scene.Add(model)
scene.Shaders.Time = 1
scene.Shaders.Paused = true
return model.WriteSceneGLTF(w)
```

### Texture sampling

Choose **Solstice** in **Scene playground** to see a moving texture. **Replace** swaps the selected image. You can change the filter and color space, then save the edited study. **New study from image** starts a fresh study with the picture on a flat box. In a running study, choose **Edit graph**, select a mesh and connect each output to a source node. Choose **Use material** to remove an output override. The node list allows links to earlier nodes only. Run any JSON edits before opening the graph editor.

This browser example takes a local PNG or JPEG from a file input. The map assignment also gives GLB readers a static base texture when they cannot run the graph.

```js
async function driftingPrint(file) {
  const texture = await trogon.image(file)
  const graph = trogon.graph(g => {
    const shift = g.vec2(g.multiply(.04, g.time()), 0)
    return {color: g.xyz(g.texture(0, g.add(g.uv(), shift)))}
  })
  trogon.render({
    textures: [{...texture, wrapS: 'repeat', wrapT: 'clamp'}],
    meshes: [{kind: 'sphere', color: '#ffffff', maps: {base: 0}, graph}]
  })
}
```

A numeric slot from 0 through 14 reads a study image. A name such as `'base'`, `'normal'` or `'specularColor'` reads one of the mesh's 17 material maps. Assign study images to roles using `mesh.maps`. The same image can supply several roles. The role determines how a material map decodes RGB. Independent images use `space: 'srgb'` by default, or `'linear'` for data. Alpha is always linear.

| Expression | Result |
| --- | --- |
| `g.texture(slot, uv)` | Filtered RGBA at normalized coordinates, with automatic mip selection. |
| `g.texture(slot, uv, level)` | Filtered RGBA at the requested mip. Zero selects full resolution. |
| `g.textureGrad(slot, uv, dx, dy)` | Filtered RGBA with explicit gradients in normalized UV units per screen pixel. |
| `g.textureSize(slot, level = 0)` | Width and height of the mip as a vec2. |
| `g.texelFetch(slot, xy, level = 0)` | One texel at the floored pixel coordinates. Out-of-bounds reads return transparent black. |

Filtered reads apply the texture's scale, rotation in radians and offset to the graph coordinates. Use `wrapS` and `wrapT` to select `repeat`, `clamp` or `mirror`. Available filters are `nearest`, `linear` and `trilinear`. Texel reads bypass wrapping, filtering and transforms. Explicit texture reads are unavailable in the opacity output.

A study image accepts a PNG or JPEG data URI in `src`, or `width`, `height` and a base64 string in `rgba` with straight RGBA8 pixels in top-down order. The viewer accepts 12 MiB of JSON, up to 16,777,216 decoded pixels in total and 8,192 pixels along either dimension. The file chooser accepts PNG and JPEG images up to 8 MiB. Study files include their images.

In Go, assign a `*scene3d.ShaderTextures` to `Material.Textures` and set the desired slots to `scene3d.ShaderTexture{Pixels: img, SRGB: true}`. Use `Material.SetMap` for a standard map. The graph operations are `sample`, `sample_lod`, `sample_grad`, `texture_size` and `texel_fetch`. The node's `Value` is the map index or `scene3d.MapCount + slot` for independent textures. Pass the other arguments as one-based input IDs, including the level for size and texel reads. The [shader texture bindings](shader_texture.go) and [viewer examples](../../examples/viewer/gallery.js) use the same descriptor order.

### Performance

`object.Levels = geometry.AutoLOD(8, 100, 4)` generates up to three coarser rigid meshes. Their switch distances start at 8 and double at every level. The picking acceleration structure builds lazily for rigid meshes of 128 triangles or more.

`app.GPUDriven` requests native GPU instance compaction, indirect draws and shadow culling. Large rigid geometry gets meshlets for native depth-pyramid occlusion culling. Hardware and scene eligibility determine which paths run. `app.VRAMBudget` sets the native memory budget. WebGL batches opaque objects by mesh, material, handedness and shadow flags and reuses unchanged instance buffers. Transparent objects draw back to front. Enable `app.OnDemand` and call `app.Invalidate()` after scene edits. WebGL recognizes camera and viewport changes automatically. `scene.Stats()` reports frame and geometry counts. WebGL also reports draws, dynamic uploads and culling.

## Web viewer

With Go and gzip on PATH, run from the module root.

```sh
./examples/viewer/build-web.sh
python3 -m http.server 8080 --directory dist/viewer
```

In the shared TrogonEngine checkout, set `GO=../forks/trogon-go/trogon/go` when running the script from the trogon module. The output path is relative to that module. The viewer can also run from `dist/viewer/Trogon-Viewer.html` without a server in browsers with WebGL 2 and gzip decompression.

To share a model as one offline HTML file, run the packager with Node.js 20 or later after building the viewer.

```sh
node examples/viewer/standalone.cjs dist/viewer Solstice.html --study=Solstice
node examples/viewer/standalone.cjs dist/viewer Opal.html --study=Opal
node examples/viewer/standalone.cjs dist/viewer MyStudy.html trogon.scene
node examples/viewer/standalone.cjs dist/viewer Flight.html graphics/scene3d/testdata/flight.usdz --camera=1
node examples/viewer/standalone.cjs dist/viewer Vase.html graphics/scene3d/testdata/vessel.obj graphics/scene3d/testdata/vessel.mtl "scene3d/testdata/maps/glaze tile.png"
```

For a study, give a gallery name with `--study` or supply a single saved `.scene` file. For a model, put the root model first, followed by its resources. Each file must have a unique name and their combined size must be at most 64 MiB. The files are embedded in the HTML, including original model data. Share only files you intend recipients to have. The optional camera index starts at 1. A missing camera or index 0 uses the orbit view. Choose a new output name for each build. The packager leaves existing files untouched.

Open [the viewer](http://localhost:8080/) and choose one of nine built-in scenes. In **Aurora ridge**, select a star or contour to edit its size in pixels. The scene playground offers 112 editable JSON studies, including 34 studies with surface or vertex graphs. Choose **Opal** under **Live shaders** to edit a running graph. Try **Node example**, add an operation and route an earlier value to its input. Use **Run scene** or Ctrl/Command+Enter after editing JSON. The performance panel reports the last frame. Click a part to edit its material or choose a transform mode. **Save GLB** downloads the visible model with animation. **Save pose** captures a single frame from an animated model. The hosted version accepts `?model=car.glb&hdr=studio.hdr`.

Use **Open model** to select one model and any buffers, material libraries and images together. Give companion files distinct names. For a model with repeated filenames in different directories, use a hosted URL. **More formats** saves glTF, USDZ, USDA, OBJ, PLY or STL. Call `trogon.export('gltf')` for a `Uint8Array` without a download. The other formats are `glb`, `usda`, `usd`, `usdz`, `obj`, `ply`, `stl` and `pose`.

The playground accepts `points`, `lines`, `lineStrip`, `lineLoop` and `triangles`. Set `positions`, optional `indices` and optional `colors` per mesh.

```json
{"meshes":[{"kind":"points","positions":[[-1,0,0],[0,0,0],[1,0,0]],"colors":["#ff7042","#ffdf76","#39ddd0"],"pointSize":14}]}
```

The [TypeScript declarations](../../examples/viewer/trogon.d.ts) describe the browser API. Wait for the `trogon-ready` event or use `window.trogon` if already present. This example also runs in the viewer console.

```js
trogon.render({meshes: [
  {kind: 'torus', color: '#067c83', metallic: .6, rotation: [.5, 0, 0]},
  {kind: 'sphere', scale: [.5, .5, .5]}
]})
trogon.orbit(.4, .15)
console.log(trogon.pick(0, 0))
```

For React, copy `TrogonViewer.tsx` and `trogon.d.ts` into the project and serve the viewer build from the same origin. Give its parent a height. Pass a stable scene object as `<TrogonViewer src="/viewer/index.html" scene={scene} />`. The component reuses its iframe when the scene changes.

To include the experimental Trogon WebGPU build, set `WEBGPU=1` when building. Request it with `?renderer=webgpu` on localhost or HTTPS. Serve both the raw and gzip builds. With browser decompression support, the launcher starts with `webgpu.wasm.gz` or `viewer.wasm.gz` and retries the raw module if the compressed response is missing or damaged. Use `node examples/viewer/startup_fallback.cjs dist/release webgpu` or substitute `webgl` to exercise all three responses. The launcher switches to WebGL 2 if WebGPU is unavailable, reports a fallback adapter or fails to start. Reloading the page resets unsaved edits. Initial WebGPU shader compilation can take several seconds on material-heavy scenes.

### WebXR

Use the WebGL 2 build over HTTPS or localhost. **Enter VR** and **View in AR** appear when the browser reports the corresponding [WebXR session](https://www.w3.org/TR/webxr/) is supported. Choose a scene first.

- In VR, aim a controller and press its trigger to pick a part. Squeeze and move or rotate the controller to reposition the model. **Recenter** restores the fitted presentation.
- In AR, point at a surface. A ring marks an available [hit test](https://www.w3.org/TR/webxr-hit-test-1/). Tap to place the model. Without a detected surface the preview follows the viewer at a fixed distance until placement. On devices with DOM overlays, **Move model** restarts placement and **Exit AR** ends the session.
- Fitted AR placements use [WebXR anchors](https://immersive-web.github.io/anchors/) when available. **Save place** asks the device to keep the current location. In a later AR session on the same origin, select a place and choose **Restore**. **Forget** asks for confirmation before removing it. The device stores the anchor. The model and its fitted size stay in the app, so open the same scene to reproduce a presentation. Without anchor support the placed model stays fixed in the session's reference space.
- To let real surfaces hide virtual objects in AR, serve the viewer with `?depth=1`, or call `xr.start('immersive-ar', {depthSensing:true})` from a click handler. This requests the optional [WebXR depth sensing feature](https://immersive-web.github.io/depth-sensing/). Check `xr.depthSensing` after startup to see whether the session has an active depth renderer. If the device declines the feature or a frame has no depth, the scene still renders.
- The depth pass reads per-eye WebGL textures, texture arrays or CPU buffers. It uses the view transform and projection from the current frame. It ignores zero depth and allows a one-centimetre tolerance at contact surfaces. Occlusion affects rendering only. Hit testing, selection and saved models use the scene geometry.
- Devices with [hand tracking](https://www.w3.org/TR/webxr-hand-input-1/) can supply up to 25 tracked joints per hand and a pinch selection. Hands are drawn by default in VR. Tracking loss hides the affected joints.
- The session supplies per-view poses, projection matrices and viewports. The renderer shares scene extraction, shadow maps and camera feeds, with separate post-processing history for each view. The immersive transform, pointers and hands stay out of the saved scene. Exiting restores the desktop camera.

The React component enables `xr-spatial-tracking` on its iframe. Use the `Viewer` passed to `onReady` in place of `window.trogon` below. Call `start` directly from a button click. Check availability before the click so the browser sees the user gesture.

```js
const xr = window.trogon.xr
const enter = document.querySelector('#enter')
enter.disabled = !await xr.supported('immersive-vr')
enter.onclick = () => xr.start('immersive-vr', { size: 1.3 }).catch(console.error)
xr.addEventListener('input', ({detail}) => {
  if (detail.type === 'select' && detail.hit) console.log(detail.hit.name, detail.hit.point)
})
document.querySelector('#exit').onclick = () => xr.end()
```

The `size` option fits the scene bounds to a diagonal in metres, defaulting to 1.3 in VR and 0.55 in AR. Pass zero to use the scene directly in reference-space metres. The default `local-floor` space falls back to `local`. Options include `referenceSpace`, `framebufferScaleFactor`, `pointers`, `hands` and `depthSensing`. Listen for `statechange`, `placement`, `input`, `error` and `frame`. The frame event exposes the active frame, pose, layer and reference space during the callback. Use it synchronously for joint queries. For gamepads, inspect `xr.session.inputSources`. Recenter after changing a custom scene's bounds.

To manage placements from an app, listen to `anchorchange` and check `xr.anchorState`. A placement begins as `creating`, becomes `tracking` on a successful pose, or falls back to `failed` if creation fails. During `lost`, the renderer clears the AR layer and waits for the anchor to reappear. Use `xr.recenter()` to cancel a pending restore or start a new placement. Pass `anchors:false` at startup to keep fitted placements fixed. World-coordinate scenes with `size:0` leave tracking to the application.

```js
// In an active fitted AR session, after placement
if (xr.canSaveAnchor) {
  const handle = await xr.saveAnchor()
  console.log(handle === xr.anchorHandle)
}
// In a later AR session, pass the user's selection from xr.persistentAnchors
const restore = handle => xr.restoreAnchor(handle)
const forget = handle => xr.deleteAnchor(handle)
```

For a custom Go WebGL app, load [webxr.js](webxr.js) and use `new TrogonXR(canvas)` once `App.Run` has initialized the canvas. Set `App.OnPick` to receive picked objects. `Scene.RaycastRay(origin, direction)` also works independently of WebXR. An immersive frame runs the app's update once, synchronously, before drawing all eyes. Use asynchronous loaders for network requests. WebGPU, native rendering and browser sessions requiring projection layers are outside this path.

## Verification

```sh
go test ./graphics/scene3d/... ./examples/viewer
GOOS=js GOARCH=wasm go test -exec="$(go env GOROOT)/lib/wasm/go_js_wasm_exec" ./graphics/scene3d
node examples/viewer/smoke.cjs dist/viewer chromium
node examples/viewer/smoke.cjs dist/viewer firefox
node examples/viewer/smoke.cjs dist/viewer webkit
VIEWER_HARDWARE=1 node examples/viewer/smoke.cjs dist/viewer chromium webgpu
SCENE3D_SHOTS="$PWD/dist" go test -count=1 -run TestWebGLFrames ./examples/viewer
node examples/viewer/compare.cjs dist/viewer chromium
node examples/viewer/layers.cjs dist/viewer webgl
node examples/viewer/morph.cjs dist/viewer webgl
VIEWER_HARDWARE=1 node examples/viewer/morph.cjs dist/viewer webgpu
VIEWER_HARDWARE=1 node examples/viewer/morph.cjs dist/viewer webgl skin
VIEWER_HARDWARE=1 node examples/viewer/morph.cjs dist/viewer webgpu skin
VIEWER_HARDWARE=1 node examples/viewer/morph.cjs dist/viewer webgl cache
VIEWER_HARDWARE=1 node examples/viewer/morph.cjs dist/viewer webgpu cache
node examples/viewer/interop.cjs dist/chromium-webgl-robot.glb dist/chromium-webgl-finishes.glb dist/chromium-webgl-layers.glb dist
node examples/viewer/usd.cjs dist viewer
node examples/viewer/xr.cjs dist/viewer
python3 examples/viewer/verify_usd.py dist
VIEWER_HARDWARE=1 node examples/viewer/layers.cjs dist/viewer webgpu
```

The browser tests need Playwright and its browsers. To test the exported artwork, run the following commands from the module root with Three.js available to Node. The first command creates the original study for the pixel comparison.

```sh
node -e "require('./examples/viewer/gallery.js'); console.log(JSON.stringify(trogonStudies['Texture shaders'].Solstice()))" > dist/Solstice.scene
node examples/viewer/smoke.cjs dist/viewer chromium webgl textures
node examples/viewer/texture_interop.cjs dist
```
The [texture check](../../examples/viewer/texture.cjs) samples known pixels, changes an image, then saves and reopens the result. The standalone tests also edit Solstice’s texture coordinates and package the edited graph. Run `node examples/viewer/standalone_test.cjs dist/viewer chromium` to check offline packaging of an animated USDZ, an OBJ with material maps and a USD root with a reference. The last argument can also be `firefox` or `webkit`.

The smoke tests serve the build on a temporary loopback port and write screenshots and an exported GLB one directory above the build. They check camera interaction, editing, import from file and URL, HDR lighting, the offline launch and a 2,304-instance WebGL draw. The screenshot test compares reduced canvas samples across browsers. Set `SCENE3D_REFERENCE` to the path prefix of a previous run to check against it. The comparison script uses a locally installed `three` package. It measures animation frame intervals on the same wave field with shadows off. It is a scene-specific comparison, and includes browser scheduling and display synchronization.

Use `VIEWER_BROWSER` for an alternate browser executable. On Linux with working Vulkan drivers, `VIEWER_HARDWARE=1` requests Chromium's Vulkan path and checks that the requested renderer is active. The hardware test fails on a reported software adapter. For the benchmark, use the same environment variable with Chromium.

The morph test creates a 16,384-vertex silk surface with two targets and a signed weight. It renders triangles with each UV set, then points and a line strip. It compares the one-second pose to a static mesh calculated independently in JavaScript and checks vertex buffer writes during eight seeks. The WebGL run writes `silk.gltf` beside the build. Open it and select the Front camera to reproduce the comparison.

The optional `skin` argument adds a four-joint rig, line pairs and a loop. The test reopens the animated point and strip GLBs and checks every position in the pose exports. The WebGL run saves `rig-lines.gltf`, `rig-points.gltf` and the GLBs. Passing their directory as the last argument to `interop.cjs` checks the posed positions against Three.js. GLTFLoader creates ordinary points and lines, so the test applies the loaded skeleton explicitly with `SkinnedMesh.applyBoneTransform`.

The [picking test](../../examples/viewer/raycast.cjs) runs in the smoke suite. It can also run separately with `node examples/viewer/raycast.cjs path/to/Trogon-Viewer.html`. It compares 123 rays against the installed [Three.js Raycaster](https://threejs.org/docs/pages/Raycaster.html). The test needs Playwright, Chromium and Three.js r184.

Run `../forks/trogon-go/trogon/go test ./graphics/scene3d ./examples/viewer -run 'TestShaderModel|TestVertexGraph|TestGallery|TestStudyTextures' -count=1` to check graph export and reload. With Node installed, this compares generated shader code for every gallery graph in GLB and glTF. The browser smoke test reopens the downloaded Solstice GLB and Opal glTF to check the clock, tint and rendered pixels.

To check vertex motion and export, run `node examples/viewer/smoke.cjs dist/release chromium webgl vertices` with a viewer build in `dist/release`. Run `node examples/viewer/texture_interop.cjs dist --vertices` to compare the flag's vertices in Three.js with the saved pose and the analytic wave.

Run `node examples/viewer/vertex_interop.mjs dist/chromium-webgl-tidal-motion.glb` after the vertex test to check every sampled vertex against the analytic wave using Three.js.

To compare playback on the same machine, run `node examples/viewer/motion_benchmark.cjs dist/release dist/chromium-webgl-tidal-motion.glb`. Set `VIEWER_HARDWARE=1` to request the Vulkan ANGLE backend on Linux. The benchmark alternates two runs each of the embedded Trogon viewer and Three.js, using WebGL 2 with shadows off, a 960 × 640 canvas and the same imported clip. Frame times include browser scheduling. The JS heap counter excludes GPU memory and cannot measure the full cost of WebAssembly.

Run `node examples/viewer/memory.cjs dist/release dist/chromium-webgl-tidal-motion.glb` to cycle between the radio and the imported animation four times. The probe checks reuse of a single 256 KiB WebGL staging buffer for the deformation texture, then repeats the import through a stream without a BYOB reader. It reports the Wasm linear memory capacity and Chromium's `usedJSHeapSize` separately. The counters overlap on Chromium, so do not add them. Wasm reuses space after unloading a scene but cannot shrink its linear memory. Use the uninstrumented playback benchmark for frame times.

Run the interoperability test after the Chromium WebGL smoke test. Keep the exported robot, finishes, variants, strip, cube, cloud, aurora, wave, koi, bloom, vessel and avif files together in the output folder. Include the animated and pose GLBs for Flight, Ray, Lanterns, Kettle, Pinwheels, Octopus and Ferris. Three.js GLTFLoader and AnimationMixer compare the original Pip with both saved models at five times per clip, including a blink. Checks cover world-space vertices, camera projections, lights, decoded layer textures and sampler settings. Three.js OBJLoader and STLLoader compare all 12 triangles of the exported cube. The Three.js PLYLoader checks the cube and a colored cloud. GLTFLoader checks point counts, line segments, loops, strips and vertex colors in both Aurora exports. FBXLoader and GLTFLoader each compare 42 posed positions from the koi with Blender. The AVIF check compares a sampled pixel from the source with the corresponding PNG pixel after export. The vase check verifies its normal-map tangents, mirrored UV scale, bump strength, index of refraction and two samples from the combined roughness and metallic image. The wave check takes a weight from Three.js AnimationMixer and applies it to the texture-coordinate accessors and vertex colors. It compares those values to the static pose export.

The XR test bundles `iwer@2.10.0`, `@iwer/sem@2.10.0` and `esbuild` for Playwright only. It emulates a Quest 3 and a living room, then checks stereo pixels, hand and controller input, AR placement, visibility, external session end, interrupted startup, graphics context restoration and the return to desktop. Placement tests use IWER's persistent anchors across two sessions, then simulate tracking loss, correction, denial and cancellation. A separate WebGL framebuffer tests two viewport offsets with different heights. The depth checks exercise the emulated room and known per-eye depth images, including missing frames, transformed coordinates, projected depth and session cleanup. Use `VIEWER_HARDWARE=1` for the NVIDIA run. No emulator code ships with the viewer.

The [Ferris generator](testdata/ferris.py) records [OpenUSD binding results](testdata/ferris.json) for all 18 meshes under three material purposes and [world positions](testdata/ferris.poses) at 12 times. Run `go test ./graphics/scene3d/... -run 'TestCollection|TestPropertyOrder|TestUSDCollection|TestUSDFerris' -v`. The browser suite checks the downloaded GLBs after each purpose change. The Three.js test checks all 18 materials and 256,800 animated positions.

The [Octopus generator](testdata/octopus.py) uses OpenUSD to evaluate two clip sets at 16 times. Go and Three.js check 234,720 [world positions](testdata/octopus.poses). Run `../forks/trogon-go/trogon/go test ./actors/animation ./graphics/scene3d/... -run 'TestAdjacentClipKeys|TestUSDOctopus|TestUSDClip|TestClip' -v` from the SDK directory to test the timing and export paths.

The [Pinwheels generator](testdata/pinwheels.py) evaluates three references with different clocks and material choices. Run `../forks/trogon-go/trogon/go test ./graphics/scene3d/... -run 'TestUSDPinwheels|TestUSDComposition|TestCompose' -v` to check the layer stack and 138,024 [world positions](testdata/pinwheels.poses).

[Kettle](testdata/kettle.py) uses OpenUSD to sample the control points and [OpenSubdiv 3.7](testdata/subdivision.cpp) to calculate [reference positions](testdata/kettle.poses). The C++ tool is only needed to regenerate the fixtures. Go and Three.js compare 280,608 positions over 12 poses. [Smaller cases](testdata/subdivision.py) exercise all three schemes, boundaries, fractional sharpness, pinning and smooth triangles. Run `go test ./graphics/scene3d/... -run 'TestCompileSubdivision|TestUSDSubdivision|TestOpenSubdiv' -v` to check both sets.

The [Lanterns generator](testdata/lanterns.py) uses OpenUSD 26.11 to evaluate the same twist with both skinning methods. Go and Three.js check 115,200 [reference positions](testdata/lanterns.poses) over 12 poses. `TestUSDLanternsInterpolation` compares 460,800 more positions halfway between baked keys. Run `go test ./graphics/scene3d -run 'TestDualQuaternion|TestUSDLanterns' -v` to check the two paths, including the CPU fallback, sheared normals, picking and export while paused.

The [Ray generator](testdata/ray.py) reopens the package with OpenUSD 26.11 and records [reference positions](testdata/ray.poses) for 3,457 vertices at 12 times. Both Go and Three.js compare all 41,484 positions. Run the `cache` tests after the Chromium WebGL smoke test. They change one key in memory to give all 32 targets equal weight, exercise sparse samples on either side and compare the result to a CPU pose in the same camera.

The [Flight generator](testdata/flight.py) computes 38,520 world-space vertex positions with OpenUSD 26.11. Go compares ten poses across USDA, USDC, USDZ and the animated GLB and glTF exports. The static GLB, USDA and USDZ checks use 3,852 positions at 1.25 seconds. The Three.js test compares the browser's animated and static GLB downloads with the same [reference data](testdata/flight.poses).

The [Bloom generator](testdata/bloom.py) uses usd-core 26.11 to write three encodings and a reference set of 1,317 world matrices over seven times. Go checks those matrices on import, after GLB and glTF export, and counts visible copies before playback. The Three.js check in `interop.cjs` uses the browser's saved GLB with the same reference file.

The USD checks use the same Chromium downloads. `usd.cjs` loads both pose exports with Three.js r184, compares their bounds with the animated GLB at one second and opens a Three.js package in the offline viewer. Its arguments are the output directory and the build folder name within it. `verify_usd.py` uses Python 3.10+ and `usd-core==26.11` to validate both files, resolve the texture, check package alignment and compare 6,912 face corners with the original at one second.

To check a point-only PLY file with the offline build, run `node examples/viewer/cloud.cjs dist/viewer scan.ply`. It edits point size, zooms, checks upload statistics and reopens the exported GLB.


The layers test uses the exported finishes to build a single material with 17 different transforms. It compares shared and independent images, forcing the WebGL atlas path at 16 fragment units. The full interoperability command also checks these transforms in Three.js, the dispersion value, the variant list and the quantized strip's attributes and winding. `node examples/viewer/startup.cjs before-build after-build 3` compares loading the finishes example after the radio has rendered in hardware WebGPU. It starts a fresh Chromium per sample and measures elapsed milliseconds until a screenshot returns.
