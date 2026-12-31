# Interactive 3D scenes

`scene3d` is a Go API for static models, procedural meshes, camera controls and picking. It uses Trogon's renderer on desktop. The compact browser build uses WebGL 2. The [viewer](../examples/viewer) runs the same scene code in both.

## A first scene

Run `go run ./examples/viewer` from the module root to open the radio. For a smaller program, put this in a new command in the module.

```go
package main

import (
    "log"

    "github.com/trogonengine/trogon/scene3d"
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

Drag to orbit, right-drag to pan and scroll to zoom. WebGL also supports two-finger pan and pinch. Assign `app.OnPick` to receive the nearest visible mesh on click or nil on a miss. Picking tests triangles and skips hidden subtrees. It ignores texture transparency.

## Load and save

To show a model, replace the ring setup with the following block and use `app.Run(nil)` for a static scene.

```go
model, err := scene.LoadGLB("car.glb")
if err != nil {
    log.Fatal(err)
}
camera.Fit(model, float32(app.Width)/float32(app.Height))
if err := scene.Environment("studio.hdr"); err != nil {
    log.Fatal(err)
}
```

- `LoadGLB` accepts local paths on desktop and HTTP or HTTPS URLs. Relative browser URLs resolve against the document. The server must allow the browser to read them. Load before entering the frame loop. A synchronous browser event handler must return before a fetch can complete.
- `scene.LoadGLBBytes` attaches a model from memory. `scene3d.DecodeGLB` returns a detached group. Decode a replacement before removing the old model. Use `Object.Visit` to inspect every part.
- `Environment` prefilters a 2:1 Radiance HDR image with Trogon's IBL baker. `EnvironmentHDR` accepts bytes. The WebGL viewer uses the lighting for surfaces and keeps the configured solid background.
- `object.WriteGLB(w)` writes visible rigid parts in world space, sharing repeated meshes and embedding textures as PNGs. It flattens the original hierarchy. `WriteOBJ` and `WriteSTL` export triangle geometry in scene units. All three take an `io.Writer`.

### Model coverage

Use self-contained GLB 2.0 files with an active scene and an embedded binary buffer. Supported data includes indexed and non-indexed triangles, node hierarchies, matrices, vertex colors, two distinct UV mappings including `KHR_texture_transform`, and float TRS arrays in `EXT_mesh_gpu_instancing`. Texture transforms are baked into UVs. Base color, normal, metallic-roughness and emissive maps accept embedded JPEG, PNG and WebP images. The viewer builds tangents from UVs.

The loader limits files to 64 MiB, JSON to 8 MiB, decoded images to 16 megapixels total, geometry to 2 million vertices and indexed geometry to 6 million indices. It rejects unsupported required extensions, sparse accessors, skinning, morphs and animations. Optional extensions, authored samplers, occlusion maps, embedded cameras and lights are outside this viewer's material and scene model. For compressed assets, animation or advanced materials, use the [engine import pipeline](../assets/GUIDE.md).

## Scene ownership

Use `Group` or `Mesh` to create objects. An object has one parent. `Add` reparents it and rejects cycles. `Remove` detaches it. Positions are in world units, Y is up and rotations use radians. A camera's vertical field of view uses degrees. `Camera.Fit` frames a visible subtree at a given width-to-height ratio.

Share geometry and material pointers across instances. Keep their data and textures immutable after upload. To edit a part, copy its material, change the copy and assign its address to that part. Transforms and visibility can change every frame. Make changes on the frame thread. A native host can call `NewRenderer(deviceRenderer).Append` with an empty frame packet. Keep the adapter across frames and close it before closing the renderer. Use the default 64-pixel probe size for HDR lighting.

`Box`, `Sphere`, `Cylinder`, `Cone`, `Torus` and `Lathe` create reusable geometry. Supply positive dimensions. `Triangles` accepts indexed positions and optional normals and UVs. `Tube` follows a polyline, including samples of `Bezier` or `CatmullRom`. `Extrude` takes a strictly convex 2D polygon.

## Web viewer

With Go and gzip on PATH, run from the module root.

```sh
./examples/viewer/build-web.sh
python3 -m http.server 8080 --directory dist/viewer
```

In the shared TrogonEngine checkout, set `GO=../forks/trogon-go/trogon/go` when running the script from the trogon module. The output path is relative to that module. The viewer can also run from `dist/viewer/Trogon-Viewer.html` without a server in browsers with WebGL 2 and gzip decompression.

Open [the viewer](http://localhost:8080/) and pick the radio, ceramic vessels, trefoil knot, material grid or wave field. Click a part to edit its material. Use **Open GLB** to read a file locally and **Save GLB** to download the modified scene. The hosted version also accepts `?model=car.glb&hdr=studio.hdr`. The compact renderer batches adjacent opaque instances, uses a directional light and image-based or studio fill, and omits Trogon's shadow maps and post-processing passes.

To include the experimental Trogon WebGPU build, set `WEBGPU=1` when building. Request it with `?renderer=webgpu` on localhost or HTTPS. The launcher switches to WebGL 2 if WebGPU is unavailable, reports a fallback adapter or fails to start. Reloading the page resets unsaved edits. WebGPU needs independent validation on physical hardware.

## Verification

```sh
go test ./scene3d ./examples/viewer
GOOS=js GOARCH=wasm go test -exec="$(go env GOROOT)/lib/wasm/go_js_wasm_exec" ./scene3d
node examples/viewer/smoke.cjs dist/viewer chromium
node examples/viewer/smoke.cjs dist/viewer firefox
```

The browser tests need Playwright and its browsers. They serve the build on a temporary loopback port and write screenshots and an exported GLB one directory above the build. They check camera interaction, editing, import from file and URL, HDR lighting, the offline launch and a 2,304-instance WebGL draw.
