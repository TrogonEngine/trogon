# Bake and load game assets

Import source files, bake them and load them by a stable ID. In development, a saved file reloads in the running game.

## Install

```sh
go get github.com/trogonengine/assets@latest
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

	"github.com/trogonengine/assets"
	"github.com/trogonengine/assets/bake"
	"github.com/trogonengine/core"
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

Invalidate the changed GUIDs together. At Apply the registry connects staged results through both live and proposed dependency edges. It publishes a ready connected group in one critical section, even if that group alone exceeds the frame budget. Unrelated ready groups can advance independently. An invalid texture, material or sidecar leaves the previous good versions available. The registry keeps the failed identities for retry, so saving only the repaired source retries its rejected group. Edits separated into different batches after a successful publication are separate transactions.

A scope retains dependencies reachable from explicit requests and pending bindings. Replacing a dependency drops its automatic hold once it is unreachable. Other scopes and explicit requests retain their own holds. A lost watcher stream triggers a rescan and polling. Cancel and join Run before using the watcher again.

The baker records classified importer warnings with cached assets. Read Baker.Diagnostics() to apply a delivery policy to both fresh and cached results. Each entry identifies the source, importer, affected element, severity, reason and corrective action.

## Load a release build

Choose a [source](source.go) for `assets.Config.Source`, leave watching off and keep the source open until the app shuts down. Pass `DefaultLimits()` from `github.com/trogonengine/core/contracts/assets` for standard size limits. The runtime can read these formats without linking the importers.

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
shares this manager. See [Mod support](MODS.md) for packaging, load order,
scripting, the F1 menu and recovery.

## What it imports

| Source | Result |
| --- | --- |
| `.png`, `.jpg`, `.jpeg` | Textures with mips and block compression where supported |
| `.psd`, `.psb`, `.kra`, `.ora`, `.aseprite`, `.ase` | The same, from the picture with all visible layers. Neither Photoshop, Krita nor Aseprite is needed. Aseprite animation frames lie side by side |
| `.ktx2` | 2D textures with plain, Zstandard or ZLIB mip levels |
| `.glb`, `.gltf` | Models, meshes, materials, skins, animations and morph targets |
| `.material` | Materials, from JSON |
| `.wgsl` | Shaders, with `#include` |
| `.wav`, `.ogg` | Resident PCM clips or streaming Ogg Vorbis, with optional loop points in source frames and an exclusive end |
| `.hdr` | A prefiltered sky from a Radiance environment map |

To write a release `.pak`, prefilter a sky or check loudness from the command line, use the SDK's [assetbake](https://github.com/TrogonEngine/trogon/tree/main/cmd/assetbake).

### KTX 2.0 textures

With compression set to `auto`, the importer keeps the original mip data
when the target can sample it. For example, an Android bake can preserve
ETC2 blocks while a desktop bake can convert the same texture to BC7.
The importer checks the source size, dimensions and total decoded mip
bytes before decompressing a level. Basis Universal and UASTC still need
an external transcoder.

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

## Work in Blender and other programs

`assetlink` converts the files of other programs into sources from the table
above, then watches the folder and converts again on every save:

```sh
go run github.com/trogonengine/assets/cmd/assetlink assets
```

| Source | Program | Result |
| --- | --- | --- |
| `.blend`, `.fbx`, `.obj`, `.stl`, `.ply`, `.abc`, `.usd`, `.usda`, `.usdc`, `.usdz` | [Blender](https://www.blender.org/) | `crate.blend.glb` beside `crate.blend` |
| `.svg` | [Inkscape](https://inkscape.org/) | `.png` |
| `.mp3`, `.flac`, `.m4a`, `.opus`, `.aif`, `.aiff` | [FFmpeg](https://ffmpeg.org/) | `.wav` |

You need only the programs of the files you have; it is checked with Blender
5.3, Inkscape 1.4 and FFmpeg. Commit the results: a game
or a build server then needs none of the programs. `-once` converts and stops,
and `-to` puts the results in another folder.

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

## glTF support

Meshes keep a second UV set (`TEXCOORD_1`) and vertex colours (`COLOR_0`), and
textures remember which UV set they use. The renderer draws only the first UV
set and no vertex colours yet. A vertex keeps its four largest skin
influences: extra `JOINTS_1`/`WEIGHTS_1` sets are read, and the import warns
when it drops a non-zero weight.

| Extension | What the import does |
| --- | --- |
| [`KHR_lights_punctual`](https://github.com/KhronosGroup/glTF/tree/main/extensions/2.0/Khronos/KHR_lights_punctual) | Keeps point, spot and directional lights on their model nodes, including nodes with no mesh |
| `KHR_mesh_quantization` | Reads integer and normalised attributes as floats |
| `KHR_texture_transform` | Applies the offset, rotation and scale to the mesh's UVs. Within one UV set of a material the first texture decides; others that differ warn |
| `KHR_materials_emissive_strength` | Multiplies the emissive colour |
| `KHR_materials_clearcoat` | Sets the clearcoat strength; coat roughness and textures are dropped with a warning |
| `KHR_materials_transmission`, `KHR_materials_ior` | Make the material blended glass with that index of refraction (1.5 by default). Partial transmission bakes as full, with a warning |
| `KHR_draco_mesh_compression`, `EXT_meshopt_compression`, `KHR_texture_basisu` | Fail when required: export uncompressed meshes and PNG or JPEG images |

Light rigs can be imported on their own. Each light inherits its node's
position and rotation. Spot and directional lights shine along local −Z.
The `scale` import setting converts explicit light ranges to metres. Node
scale leaves the range and intensity unchanged. The model stores intensity
in candela for point and spot lights and lux for directional lights.

The importer warns when it drops cameras and other `KHR_materials_*` extensions.

## Morph targets

The glTF importer keeps morph targets (blend shapes) with their names
(`extras.targetNames`), default weights and weight animations. Targets may
change positions, normals and tangents, and use sparse accessors. A mesh stores
only the vertices that move, as 16-bit steps of the largest delta: each
component is within 1/65534 of that delta. LODs and meshlets stay as they are
for the base shape. [Format](https://github.com/TrogonEngine/core/blob/main/contracts/assets/morph.go).

By default, a mesh with a single submesh and at least 2,048 triangles gets meshlets and a level-of-detail chain. Set `"no_lod": true` in the source's `.meta` settings to disable both. See the [LOD test](bake/gltf_lod_test.go) and the [morph tests](bake/morph_test.go).

## Test

```sh
GOWORK=off CGO_ENABLED=0 go test -short ./...
```

Omit `-short` to include the [conversion tests](link/programs_test.go). They run Blender, Inkscape and FFmpeg when those programs are installed.

## Releases and license

[Module version](VERSION) · [Release policy](https://trogonengine.github.io/docs/trogon/versions/)

No license has been chosen for this module yet.
