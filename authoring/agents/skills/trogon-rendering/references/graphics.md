# Graphics by effect

Follow the example that matches the project's renderer. Keep gameplay collision and animation on simulation ticks, and use interpolated state for drawing. Reuse geometry, textures, pipelines and material handles.

## Materials and geometry

Use `graphics/render/scene/surfaces` to generate reusable maps and meshes. `gfx.MaterialDesc` supplies parameters, textures and the optional `Surface` graph to `Renderer.CreateMaterial`. Use sRGB for color, linear data for height, roughness, metallic and normals. Check UV layout and tangent handedness. Parallax needs UVs and excludes triplanar projection. Start with a plain lit material, then enable one feature at a time. See `graphics/render/docs/materials.md` and `authoring/editor/docs/material-graph.md` for coverage, supported nodes and variants. Release materials before their textures when the last frame using them is done.

For authored images, lights and materials distinguish asset GUIDs from renderer handles. For large scenes consult `graphics/render/docs/objects.md`. Use `StaticBatch` for fixed areas, keep moving objects in ordinary instances, and append each area only once. Check culled instance counts, triangles, shadows, residency and frame time. For streaming see `graphics/render/resources/geometrypages/README.md` and `graphics/render/resources/virtualtexture/README.md`.

## Light and motion

- For entity extraction author `gfx.SceneLight`. For direct drawing fill `gfx.FramePacket.Lights`. Pair a visible emissive fixture with a light for actual illumination. Check direction, range, shadows and exposure before post effects. For sun shafts use a shadow-casting sun, positive fog density and nonzero linear RGB `SunShafts`. View through occluders toward the sun. See `graphics/render/docs/lighting.md` and `sky.md` in the same folder.
- For water create `Renderer.NewOcean` once, append `OceanFrame` with consistent time, waterline and wakes, then sample `HeightAt` on its owning thread. Close the ocean at teardown. See `examples/render/water` and `graphics/render/docs/coast.md`. For local liquids, storm cells and volumes use `graphics/render/docs/liquids.md`, `simulation.md` and `volumes.md`.
- For deterministic particles use `effects` emitters with a seed and simulation time. Verify `go test -run '^ExampleEmitter_Append$' ./graphics/effects` and inspect silhouettes, fade, draw order and light interaction in a capture.
- For camera tracks inspect `graphics/render/media/film/README.md`. For tone mapping and post effects use `graphics/render/docs/post-processing.md`. For GPU-specific behavior check `graphics/render/docs/high-end-rendering.md` and `graphics/render/cmd/qualify/README.md`. Verify what ran on the selected device.

To compare two poses without a window, run `go run ./examples/platforms -ticks 1 -out "$OUT/start.png"` and repeat at `-ticks 90` with a new filename. Port the same pattern to the requested game. Keep screenshots outside the asset root to avoid watcher feedback.
