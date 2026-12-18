# M11 and M12 in Trogon Studio

The local [Go workspace](go.work) runs Studio with the modified renderer. The two checkouts start at Editor `ee48d05` and Render `139ff36`. The parent workspace and its installed binaries are unchanged. Running with `GOWORK=off` in Editor selects its published Render dependency.

## Try a recording

Run these commands here with Go 1.27.1 and a desktop session.

```sh
cd editor
CGO_ENABLED=0 go run ./cmd/editor -scene scenes/platform.scene
```

1. Press **V**, select **Player** and click **Record route**. Use **Page Down** if the inspector is short.
2. Move with **Left** and **Right**. Press **Space** to jump.
3. Press **F5** to keep the recording as one edit or **Esc** to discard it.
4. Press **F5** to replay and **F5** again to stop. Edit the input and duration of individual holds in the inspector. **Ctrl+S** saves the route with the scene.

[View the Studio screenshot](studio-route.png) · [Read the 2D guide](editor/docs/2d.md)

## M11 rendering

Run `cd render && CGO_ENABLED=0 go run ./cmd/looks`. Use **Left/Right** to move between [post-process volumes](render/docs/post-processing.md) and **Space** to toggle the grade. Compare the same camera in [neutral](looks/neutral.png), [cool](looks/cool.png) and [warm](looks/warm.png) lighting.

[Dynamic resolution](render/docs/dynamic-resolution.md) adjusts scene scale at runtime based on measured frame costs. Native HUD and output sizes are preserved. The application supplies timing. Both headless and windowed startup now check the limits actually granted by the driver before using the adapter.

The image tests for both features passed on Mesa lavapipe and an RTX 3070 Ti with NVIDIA driver 620.85.02. The example also started on that card in an isolated Xvfb window. The current Waterworks aisle 6 check on lavapipe kept 1,977 of 42,074 meshlets visible and matched every pixel with occlusion disabled.

Vulkan now takes [SPIR-V for embedded shaders](render/docs/native-shaders.md). Project shaders and hot reloads keep WGSL validation. Offscreen work preserves the window's Vulkan synchronization. [Device limit checks](render/docs/limits.md) cover resource creation, pipelines, dispatches and resizing. Failed target allocations can be retried.

The renderer now shares built-in shader modules for matching expanded source. The default prewarm test counted 15 module creations for 23 named variants and 26 pipelines. This measures driver requests. It does not measure frame time.

On an RTX 3070 Ti, both shader paths produced identical pixels. Waterworks culled 95.3% of 42,074 meshlets without changing the image. The headless and windowed devices reported the same capabilities.

[Direct3D 12 and Metal](render/docs/native-shaders.md#direct3d-12-and-metal) can now use SPIR-V for eligible built-ins with `TROGON_CROSS_SPIRV=1`. The default remains WGSL. The portable check generated HLSL and MSL for 137 entry points each from all 62 SPIR-V modules. An integer expansion for `OpBitCount` covers the 18 morph variants. A Vulkan compute check verified 65,600 masks and sparse indices.

**Still open** — Window device creation remains in Platform. The Direct3D 12 and Metal checks need native adapters. [Six Waterworks traversals](render/docs/native-shaders.md#waterworks-traversal) showed a median p99 update interval of 57.906 ms before and 59.275 ms after (+2.4%). Median p99 draws stayed at 152. The runs used Xvfb before the last allocation recovery changes, and one run overlapped other builds. Repeat on an idle physical desktop to assess the final build's frame times.

### Remaining renderer work

| Area | Current implementation | Next work and a useful check |
| --- | --- | --- |
| Scene authoring | Programmatic post-process volumes | Save and edit volumes in Studio. Reopen a scene and compare camera samples along the same path. |
| [Temporal reconstruction](https://dev.epicgames.com/documentation/en-us/unreal-engine/temporal-super-resolution-in-unreal-engine) | Spatial scaling, FXAA and MSAA | Add motion vectors and per-view history. Check moving edges, disocclusion, camera cuts and changes in resolution. |
| [Virtualized geometry](https://dev.epicgames.com/documentation/en-us/unreal-engine/nanite-virtualized-geometry-in-unreal-engine) | Mesh LOD and meshlet culling | Add fine-grained geometry streaming and a residency budget. Track memory and missing detail on a repeatable traversal. |
| [Dynamic indirect lighting](https://dev.epicgames.com/documentation/en-us/unreal-engine/lumen-global-illumination-and-reflections-in-unreal-engine) | Uploaded irradiance volumes, probes and compute-traced reflections | Update indirect light as emitters and objects move. Test a moving light in a closed room. |

These are comparison points for planning. The current tests cover Trogon's own features.

## M12 map editing

Studio draws maps through the GPU `scene2d` pass with a matching UI fallback. Play and recording use the same `physics/flat` simulation. The route inspector writes `map2d.route` into the scene through the document journal. Tests cover matching replay hashes and undo and redo after reopening a saved scene.

[One-way platforms](ledge-1440.png) are available on solid tiles. From the editor directory, run `CGO_ENABLED=0 go run ./cmd/editor -scene scenes/ledge.scene`. Press **V** and **F5** to replay a jump onto the ledge and a drop to the goal. During recording, press **Down** to drop. Select a tile outside Play to change its **One-way platform** switch.

[Dynamic bodies](crate-1440.png) support boxes, circles and capsules. Run `CGO_ENABLED=0 go run ./cmd/editor -scene scenes/push-crate.scene` from the editor directory. Press **V** and select **Crate**, then press **F5** to watch the player push it. The [inspector](editor/docs/2d.md#dynamic-rigid-bodies) shows live velocity and rotation speed. Replay hashes include the moving bodies.

[Convex polygons](polygon-1440.png) use three to eight local vertices for solid tiles, one-way platforms, triggers and dynamic bodies. Run `CGO_ENABLED=0 go run ./cmd/editor -scene scenes/slope.scene`, press **V**, select **Ramp** and adjust the [vertices](editor/docs/2d.md#convex-polygons). **F5** replays the climb. The trapezoid replay test checks the same tick-180 state hash on Linux amd64 and emulated Linux arm64.

**Current limits** — One player, up to 256 holds and ten minutes per route. Mesh colliders are skipped. The 3D collision shape remains a box. Dynamic bodies require unparented solid tiles with static collider motion and the one-way option off.

## Verify the joint build

Run from the directory containing this file. The last command needs a Vulkan adapter or software Vulkan.

```sh
export GOWORK="$PWD/go.work" CGO_ENABLED=0
go test -short ./editor/... ./render/...
go vet ./editor/... ./render/...
GOD3_GFX_BACKEND=vulkan go test -count=1 ./editor/studio ./render ./render/wgpu \
    -run '^Test(MapPass|RecordRoute|RouteInspector|RouteInspectorPages|VulkanBuiltinParity|OffscreenSubmission|RayTraceLimitsFollowPresetAndScale|ClusterCullingOverflow)$'
```
