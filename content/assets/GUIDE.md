# Bake and load game assets

Import source files, bake them and load them by a stable ID. In development, a saved file reloads in the running game.

## Install

```sh
go get github.com/trogonengine/trogon@latest
```

Needs Go 1.27 or later.

## Try it

From the repository root, run the [shader example](example_test.go). It checks that the development and release builds load identical shader bytes.

```sh
go test -v -run '^ExampleOpenDirSource$' .
```

## Reuse the bake cache

Set `bake.Config.Target` to the delivery profile name. Custom importers read it from `ImportContext.Target`. The default is empty. Profile names isolate manifests and do not choose compression or change limits by themselves. Importer revision, source bytes, path, GUID, settings, limits and dependency contents also affect reuse. Objects with identical bytes share storage. A cache hit replays importer warnings.

## Bake a folder and load from it

Place a PNG at `assets/crate.png` and run this program from the directory containing the `assets` folder. It bakes the folder, starts the registry and prints the texture's GUID.

```go
package main

import (
	"context"
	"fmt"

	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core"
)

func main() {
	baker, err := bake.Open(bake.Config{Root: "assets"})
	if err != nil {
		panic(err)
	}
	defer baker.Close()
	if problems := baker.Problems(); len(problems) != 0 {
		panic(problems[0])
	}
	if err := baker.BakeAll(context.Background()); err != nil {
		panic(err)
	}
	id, ok := baker.GUIDOf("crate.png")
	if !ok {
		panic("crate.png missing from scan")
	}

	plugin := assets.NewPlugin(assets.Config{Source: baker, Watch: true})
	app := core.NewApp(plugin)
	if err := app.Start(); err != nil {
		panic(err)
	}
	defer app.Shutdown()
	fmt.Println(id)
}
```

[`bake.Open`](bake/baker.go) scans the folder and creates missing `.meta` files beside recognised sources. Commit each sidecar and move it with its source to preserve the GUID. When copying a source, give the copy its own ID. Pass `GUIDOf` a path relative to the asset root with the exact case and forward slashes.

Check `Baker.Problems()` even when opening succeeds. It reports problems such as duplicate GUIDs, orphaned sidecars and conflicting names. For a read-only check, use [`bake.Check`](bake/paths.go).

## Load during play

1. After startup, call `plugin.Registry()` and create a scope with `NewScope`. Call `Request` with the scope, GUID and asset kind. It returns a handle immediately.
2. Keep driving frames. The [apply system](plugin.go) installs finished loads during `PreUpdate`. Check `Status` for readiness or failure. Waiting in a loop on the frame thread prevents that work from running.
3. Keep the handle across [hot reloads](hotreload_test.go). A failed reload preserves the last good data. Call `ReleaseScope` when leaving a level. [Other scopes](registry_test.go) can keep shared assets alive.

## Reloading dependent assets

Watchers deliver debounced change batches. At the quiet deadline the native watcher drains the events already queued in its 256-entry buffer. Both modes check the tree at this boundary for changes in file size or modification time, including companion renames whose events have yet to arrive. Native watching scans once per quiet boundary and does no idle scans. Further changes extend the quiet period up to MaxDelay. If a tool must guarantee a single transaction across widely separated saves, submit the complete set of changes directly with automatic watching disabled.

Invalidate the changed GUIDs together. At Apply the registry connects staged results through both live and proposed dependency edges. It publishes a ready connected group in one critical section, even if that group alone exceeds the frame budget. Unrelated ready groups can advance independently. An invalid texture, material or sidecar leaves the previous good versions available. The registry keeps the failed identities for retry, so saving only the repaired source retries its rejected group. A good asset in its first load has no version to keep, so it loads even if a reload that uses it is rejected. Edits separated into different batches after a successful publication are separate transactions.

A scope retains dependencies reachable from explicit requests and pending bindings. Replacing a dependency drops its automatic hold once it is unreachable. Other scopes and explicit requests retain their own holds. A lost watcher stream triggers a rescan and polling. Cancel and join Run before using the watcher again.

The baker records classified importer warnings with cached assets. Read Baker.Diagnostics() to apply a delivery policy to both fresh and cached results. Each entry identifies the source, importer, affected element, severity, reason and corrective action.

## Load a release build

Choose a [source](source.go) for `assets.Config.Source`, leave watching off and keep the source open until the app shuts down. Pass `DefaultLimits()` from `github.com/trogonengine/trogon/foundation/core/contracts/assets` for standard size limits. The runtime can read these formats without linking the importers.

| Baked output | How to load it |
| --- | --- |
| Directory of `<guid>.g3b` files from `Baker.Export` | `assets.OpenDirSource`. Give each export a dedicated directory because later exports remove obsolete baked files. |
| A `.pak` beside the binary | `assets.OpenPakFile`. The [pak test](pakbake_test.go) converts `Baker.Objects` to entries for `pak.Write`. |
| An embedded `.pak` | `assets.OpenPakBytes` |

Run the [shader example](example_test.go) from this repository. It creates a temporary WGSL file, exports it and checks that the baker and directory source return identical bytes for its GUID.

```sh
GOWORK=off CGO_ENABLED=0 go test -run '^ExampleOpenDirSource$' -v .
```

## Ship mods

The asset plugin automatically reads optional `mods/*.pak` files beside the
game executable. A standalone `NewRegistry` uses only its configured source.
For gameplay scripts or headless games, register the mod runtime plugin with
a game-defined event API. It provides `runtime.CapMods`. The asset plugin
shares this manager. See [Mod support](docs/mods.md) for packaging, load order,
scripting, the F1 menu and recovery.

## What it imports

| Source | Result |
| --- | --- |
| `.png`, `.jpg`, `.jpeg`, `.avif` | Textures with mips and block compression where supported |
| `.psd`, `.psb`, `.kra`, `.ora`, `.aseprite`, `.ase` | The same, from the picture with all visible layers. Neither Photoshop, Krita nor Aseprite is needed. Aseprite animation frames lie side by side |
| `.ktx2` | 2D textures with plain, Zstandard or ZLIB mip levels |
| `.glb`, `.gltf` | Models, meshes, materials, skins, animations and morph targets |
| `.abc` | One mesh that plays the motion of an [Alembic cache](#alembic-caches) |
| `.material` | Materials, from JSON |
| `.mtlx` | Materials and their textures, from [MaterialX](#materialx-support) |
| `.wgsl` | Shaders, with `#include` |
| `.wav`, `.ogg` | Resident PCM clips or streaming Ogg Vorbis, with optional loop points in source frames and an exclusive end |
| `.vdb` | Smoke, fire and clouds, one frame or a sequence, as a [volume clip](#openvdb-volumes) |
| `.cube` | A 1D or 3D [colour table](#colour-tables) for camera looks |
| `.hdr` | A prefiltered sky from a Radiance environment map |

To write a release `.pak`, prefilter a sky or check loudness from the command line, use the SDK's [assetbake](https://github.com/TrogonEngine/trogon/tree/main/cmd/assetbake).

### KTX 2.0 textures

With compression set to `auto`, the importer keeps the original mip data
when the target can sample it, the size fits `max_size` and a compressed
texture is whole blocks. Otherwise it bakes the top level again, with a
warning. A file with a level count of 0 asks for its mips to be generated,
so it gets them unless `no_mips` is set. For example, an Android bake can preserve
ETC2 blocks while a desktop bake can convert the same texture to BC7.
The importer checks the source size, dimensions and total decoded mip
bytes before decompressing a level. For Basis Universal, the baker transcodes the top level to
RGBA8 and regenerates mips for the target. It accepts single 2D `.basis`
files and KTX2 with ETC1S or UASTC.

To write a Zstandard file, use [bake/ktx2](bake/ktx2) with a baked texture.
Each level is an independent frame. The descriptor retains the original
texture format and block size as specified by
[KTX 2.0](https://github.khronos.org/KTX-Specification/ktxspec.v2.html#_dfd_for_supercompressed_data).

```go
file, err := ktx2.FromTexture(texture)
if err != nil {
    return nil, err
}
file.Supercompression = ktx2.SupercompressionZstandard
return file.Encode()
```

### OpenVDB volumes

A `.vdb` file from Houdini, EmberGen, Blender or another program becomes a `gfx.VolumeClip`: smoke, fire or a cloud that the renderer lights and shadows. The asset registry loads it as a blob, and `gfx.OpenVolumeClip` opens that. A scene shows it with the `gfx.volume` component; see the render module's `docs/volumes.md`.

Import a sequence through its first file. Its `.meta` settings say how many files to read:

```json
"settings": {"frames": 48, "fps": 24, "up": "z"}
```

| Setting | Meaning |
| --- | --- |
| `frames` | Files to read, counted on from the number at the end of the name: `fire_0001.vdb`, `fire_0002.vdb`. Write 0 in the later files to leave them out by themselves. 1 by default |
| `fps` | Frames in a second, 24 by default |
| `up` | The axis that points up in the file: `y` by default, `z` for Blender |
| `scale` | Multiplies lengths |
| `density`, `temperature`, `emission` | Names of the grids. Without them the importer takes the usual ones, such as `density`, `temperature` and `flame` |
| `max_side` | Most cells along the longest side, 256 by default. A finer grid is averaged |
| `precision` | Bits of density to keep, 6 to 16, 10 by default |

The importer reads float grids (`Tree_float_5_4_3`, also stored as half floats) in fog volumes, without compression or with zip and active mask compression, from OpenVDB 3 or later. It refuses these with a message:

- **Blosc** compression, which many programs use by default. Choose zip or none on export. In Blender it is the cache's **Compression Volumes** setting.
- Level sets. Convert them to fog volumes first.
- Vector grids, double precision, instanced grids and frustum transforms. Other grids in the file, such as velocity, do no harm.

Voxels that are not finite, as an unstable simulation writes them, are read as 0, and a warning says how many there were.

### Colour tables

A `.cube` file from DaVinci Resolve, Photoshop or another grading program becomes a `gfx.ColorTable`. The asset registry loads it as a blob, and `gfx.OpenColorTable` opens that. A scene uses it with the `gfx.post_volume` component. See the render module's `docs/camera-looks.md` for the colour space that it must be made for.

One setting, `max_side`, limits how fine a cube is, 65 by default. A larger one is resampled to that, which no display shows.

## Work in Blender and other programs

`assetlink` converts the files of other programs into sources from the table
above, then watches the folder and converts again on every save:

```sh
go run github.com/trogonengine/trogon/content/assets/cmd/assetlink assets
```

| Source | Program | Result |
| --- | --- | --- |
| `.blend`, `.fbx`, `.obj`, `.stl`, `.ply`, `.usd`, `.usda`, `.usdc`, `.usdz` | [Blender](https://www.blender.org/) | `crate.blend.glb` beside `crate.blend` |
| `.svg` | [Inkscape](https://inkscape.org/) | `.png` |
| `.mp3`, `.flac`, `.m4a`, `.opus`, `.aif`, `.aiff` | [FFmpeg](https://ffmpeg.org/) | `.wav` |

You need only the programs of the files you have; it is checked with Blender
5.3, Inkscape 1.4 and FFmpeg. Commit the results: a game
or a build server then needs none of the programs. `-once` converts and stops,
and `-to` puts the results in another folder.

A committed result counts as up to date in a fresh checkout. The first time that
you change another file there, a texture for example, `assetlink` runs Blender
once for each model to learn which files it reads, and converts the models that
read this one. Without Blender it says so and leaves the results alone.

In Blender you can skip even the save. `assetlink -install-blender` adds a
**Trogon** tab to the sidebar of the 3D view (press N). **Send** exports the
scene, **Export on save** does so with every save, and **Live** does so a
moment after every change in Object Mode. A game that watches the folder shows
the change while it runs.

The add-on and `assetlink` give each mesh, material and image a lasting ID
(`trogon_id` in its glTF extras), so scenes keep pointing at the right one when
you rename, reorder or add things in Blender.

Other programs take a few lines of JSON, passed with `-tools`. The file names
programs to run, so use only one you trust:

```json
{"tools": [{
  "name": "houdini", "from": [".hip"], "to": ".glb",
  "command": ["hython", "export.py", "{in}", "{out}"]
}]}
```

From Go, package [`link`](link/link.go) does the same.

## MaterialX support

A `.mtlx` file bakes to one material for each `surfacematerial`, with its
textures. The file's GUID stands for the first one, or for the one that the
setting `material` names. The surface can be `standard_surface`,
`open_pbr_surface`, `gltf_pbr` or `UsdPreviewSurface`.

The importer works out the node graph in three steps:

1. Constants become factors.
2. Whatever depends only on images and repeats with them becomes a texture. An
   image that needs no maths arrives texel by texel. A graph of 20 nodes
   between two images costs the game nothing.
3. Positions, directions, noise and vertex colours stay in the shader, as a
   surface graph. Images that it mixes go to free texture channels.

All textures of a material share one tiling, one set of UVs and one edge mode.
Images with other tilings are repeated within the texture, if one tiling is a
multiple of the other.

| In the document | In the engine |
| --- | --- |
| Base colour, metalness, roughness, normal, emission, opacity | The same. An image with hard edges for the opacity cuts holes, any other blends |
| Specular weight, colour and index of refraction | Reflectance at normal incidence. The weight can be an image |
| Coat, sheen or fuzz, anisotropy, thin film | The same. Weights can be images |
| Transmission, its colour and depth | Blended glass with absorption. The format gives no thickness, so solid glass gets 5 cm |
| Subsurface colour and radius | Base colour and scattering distances in metres |
| `displacement` with a height | [Displacement](https://github.com/TrogonEngine/trogon/blob/main/graphics/render/docs/materials.md#displacement) |
| Colour spaces | sRGB, Rec. 709, Display P3, Adobe RGB and ACEScg, converted to linear Rec. 709 |
| `nodegraph`, `nodedef`, `xi:include`, `fileprefix` | Followed |

These nodes work: images (`image`, `tiledimage`, the glTF and USD ones),
`place2d`, arithmetic, `mix` and the blend modes, `remap`, `range`,
`smoothstep`, colour correction, conditions, channel nodes, ramps,
`checkerboard`, `normalmap`, `bump` and `heighttonormal`.

What is dropped or simplified gives a warning that names the node:

- `noise2d`, `noise3d` and the fractal nodes use the engine's own pattern, of
  the same size and strength. Other patterns, `blur`, hue shifts and
  projections from three sides are left out.
- A layered surface built from BSDF nodes is an error. Use one of the four
  surfaces above.
- OpenEXR and UDIM images are not read. Their default value is used.
- The engine has one normal map. A normal of the coat is left out.
- A surface graph has room for 128 nodes and up to ten image channels.

| Setting | Meaning |
| --- | --- |
| `material` | The `surfacematerial` that the file's GUID stands for |
| `compression`, `max_texture_size` | As for textures |
| `displacement_scale` | Multiplies the relief, 1 by default. Many libraries write a depth of one unit, which is far too deep: try 0.05. With 0 there is no relief |
| `emission_scale` | Multiplies the light, 1 by default. OpenPBR counts in nits |

To see a document, run `go run ./examples/materialx file.mtlx` in the SDK.

## USD in the scene viewer

The [scene3d loader](../../graphics/scene3d/GUIDE.md#usd-import-and-export) reads
text and binary USD layers and USDZ packages directly. Open the root
layer together with its images and referenced layers. Save the current
pose as USDZ for bundled textures or USDA for editable text. Use GLB
to keep transform and vertex animation. Meshes default to Catmull–Clark
subdivision as specified by USD. For polygon models, author
`subdivisionScheme = "none"`. The [subdivision options](../../graphics/scene3d/GUIDE.md#subdivision-surfaces)
control refinement for Go applications. Project import in `content/assets/link` uses Blender.

## FBX in the scene viewer

The [scene3d loader](../../graphics/scene3d/GUIDE.md#fbx-import) reads binary and ASCII
FBX at runtime. Its [embedded decoder](bake/codecs/README.md) converts the
mesh, skin, clips and material data in memory. It needs Node.js for native
viewing and a Web Worker in the browser. The separate project import
pipeline in `content/assets/link` still uses Blender.

## glTF support

Meshes keep a second UV set (`TEXCOORD_1`) and vertex colours (`COLOR_0`), and
textures remember which UV set they use. Vertex colours multiply the base
colour. Dynamic GI also uses the UV set and vertex colours for bounced light.
A vertex keeps its four largest skin influences. The importer reads extra
`JOINTS_1`/`WEIGHTS_1` sets and warns
when it drops a non-zero weight.

| Extension | What the import does |
| --- | --- |
| [`KHR_lights_punctual`](https://github.com/KhronosGroup/glTF/tree/main/extensions/2.0/Khronos/KHR_lights_punctual) | Keeps point, spot and directional lights on their model nodes, including nodes with no mesh |
| `KHR_mesh_quantization` | Reads integer and normalised attributes as floats |
| `KHR_texture_transform` | Applies the offset, rotation and scale to the mesh's UVs. Within one UV set of a material the first texture decides; others that differ warn |
| `KHR_materials_emissive_strength` | Multiplies the emissive colour |
| `KHR_materials_clearcoat` | Uses clearcoat strength and roughness factors and their maps |
| `KHR_materials_transmission`, `KHR_materials_ior` | Uses transmission factor and map and the index of refraction (1.5 by default) for blended glass |
| `KHR_draco_mesh_compression` | Decodes indexed triangle primitives by attribute ID |
| `EXT_meshopt_compression`, `KHR_meshopt_compression` | Decodes attributes, triangle indices and index sequences, including octahedral, quaternion and exponential filters. The KHR form also accepts the color filter. |
| `EXT_texture_avif` | Decodes still AVIF images to straight RGBA8 before baking |
| `KHR_texture_basisu` | Transcodes the referenced KTX2 image before target compression |
| `KHR_materials_anisotropy` | Preserves strength and rotation relative to the mesh tangent |
| `KHR_materials_sheen` | Preserves linear RGB tint, strength and roughness |
| `KHR_materials_iridescence` | Uses thin film strength, index of refraction and thickness, with their textures. Beside clearcoat or specular textures, the film's are ignored with a warning |
| `KHR_materials_unlit` | Uses the built-in unlit pass with base colour, alpha mode and sidedness |
| `KHR_materials_specular`, `KHR_materials_ior` | Computes RGB reflectance at normal incidence for dielectrics and applies the specular weight map |
| `KHR_materials_volume` | Converts thickness and attenuation distance to metres, samples thickness and computes per-channel absorption |

Compressed imports use the [bundled WebAssembly decoders](bake/codecs/README.md)
with `node` on the baker's PATH. The tests use Node.js 22. No npm install
or network connection is needed. The game reads ordinary baked assets.
For optional AVIF and Basis textures, the baker uses the core image when
Node.js is unavailable. A required extension needs its decoder.

Perspective and orthographic cameras live on `ModelNode.Camera`. To obtain
the reverse-Z projection, call `camera.Projection(viewportAspect)`. A missing
perspective far plane is infinite. The import scale applies to clip distances
and orthographic half-extents. Select a camera and apply the node's world
pose in the game.

Light rigs can be imported on their own. Each light inherits its node's
position and rotation. Spot and directional lights shine along local −Z.
The `scale` import setting converts explicit light ranges to metres. Node
scale leaves the range and intensity unchanged. The model stores intensity
in candela for point and spot lights and lux for directional lights. A spot
light whose two cone angles are equal, such as Blender's with a blend of 0,
gets a hard edge.

Rebake existing materials and glTF sources after the material layout change.
The importer packs scalar maps in linear space before mip generation.

| Texture | R | G | B | A |
| --- | --- | --- | --- | --- |
| Occlusion with `packed_coat` | Occlusion | Clearcoat | Coat roughness | Specular weight |
| Metallic-roughness with `packed_glass` | Transmission | Roughness | Metallic | Thickness |

Use the same UV set, transform, sampler and dimensions for maps in each
row. Missing channels default to white. The importer skips maps whose UV
set or sampler conflicts with the slot, with a warning. A single pixel
fills the whole image. Other size mismatches use nearest-neighbour
resampling and produce a warning. Only one transform can be baked per UV
set. The first bound texture on that set determines it.

Separate coat normals, specular colour maps, sheen maps and anisotropy
maps still produce warnings. Alpha-masked materials keep their cutout.

## Morph targets

The glTF importer keeps morph targets (blend shapes) with their names
(`extras.targetNames`), default weights and weight animations. Targets may
change positions, normals and tangents, and use sparse accessors. A mesh stores
only the vertices that move, as 16-bit steps of the largest delta: each
component is within 1/65534 of that delta. LODs and meshlets stay as they are
for the base shape. [Format](https://github.com/TrogonEngine/trogon/blob/main/foundation/core/contracts/assets/morph.go).

By default, a mesh with a single submesh and at least 2,048 triangles gets meshlets and a level-of-detail chain. Set `"no_lod": true` in the source's `.meta` settings to disable both. See the [LOD test](bake/gltf_lod_test.go) and the [morph tests](bake/morph_test.go).

## Alembic caches

A `.abc` file from Blender, Maya or Houdini becomes one mesh that plays its motion: cloth, soft bodies, destruction or anything else that moves without a skeleton. The importer reads polygon meshes with their transforms, normals and first set of texture coordinates, places all objects and joins them. Settings go in the `.meta` file:

```json
{"scale": 0.01, "rate": 15, "clips": [{"name": "open", "start": 0, "end": 1.5}, {"name": "idle", "start": 1.5, "end": 4, "loop": true}],
 "materials": {"sail": "0191a5f0-7c00-7000-8000-000000000001"}}
```

Play it with the `gfx.clip_play` component beside `gfx.mesh_instance`, or from Go as in the renderer's [guide to baked motion](https://github.com/TrogonEngine/trogon/blob/main/graphics/render/docs/ground.md). The steps are blended when they are drawn, so a lower `rate` often looks the same and saves memory: a vertex takes 12 bytes a step. `materials` names mesh objects, the transforms right above them, or face sets. A mesh with one material gets levels of detail, made from the first step.

The faces must stay the same through the whole file: export fluids and other meshes that change their faces in another way. Files in the old HDF5 container are refused. Subdivision surfaces are drawn as their cage. Cameras, curves, points, vertex colours and velocities are left out, and motion blur uses the steps instead.

## Test

```sh
GOWORK=off CGO_ENABLED=0 go test -short ./...
```

Omit `-short` to include the [conversion tests](link/programs_test.go). They run Blender, Inkscape and FFmpeg when those programs are installed.

## Releases and license

[Engine version](../../VERSION) · [Release policy](https://trogonengine.github.io/docs/trogon/versions/)

[GPL v3](../../LICENSE).
