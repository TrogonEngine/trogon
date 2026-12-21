# Film sequences

Use this SDK package to drive an offscreen perspective camera and render linear EXR files. Start with a populated frame packet, one view, a fixed scene revision and a Vulkan renderer with full-resolution scene targets. For reference work choose `render.AAOff` so the ray samples control their own pixel jitter. Prewarm the materials and built-ins before starting the job.

```go
shot := film.Sequence{
    FPS: 24,
    Lens: render.StandardCamera(),
    Tracks: []film.Track{
        {Kind: film.Camera, Keys: []film.Key{
            {Frame: 0, Value: mgl32.Vec4{0, 1, 5}},
            {Frame: 48, Value: mgl32.Vec4{2, 1, 4}},
            {Frame: 49, Value: mgl32.Vec4{-2, 2, 3}, Cut: true},
        }},
        {Kind: film.Aim, Keys: []film.Key{
            {Frame: 0, Value: mgl32.Vec4{0, 1, 0}},
        }},
    },
}
return shot.Run(ctx, renderer, packet, outputDir, film.Job{
    SceneKey: sceneDigest, First: 0, Last: 72,
    Warmup: 2, Subframes: 4, Samples: 8, Bounces: 3, Seed: 71,
})
```

## Tracks and playback

Call `shot.Sample(packet, 12.5)` to seek directly to a fractional output frame. Each seek starts from the same packet. Keys have increasing nonnegative integer frame numbers. Values interpolate linearly, hold before a cut and hold after the final key. Camera cuts reset history. A camera aim also sets focus. A character animation system can provide the base pose.

| Kind | Target | Key value |
| --- | --- | --- |
| Camera, Aim | 0 | World XYZ |
| Focal | 0 | Lens length in mm in X |
| Actor | Instance index | Translation XYZ |
| Morph | Morph index | Weight in X |
| Tint | Instance index | RGBA multiplier |
| Lamp | Light index | XYZ and intensity |
| FX | GPU emitter index | XYZ and opacity, inactive before the first key |
| Sound | Mixer channel 0–255 | Gain in X, clip identifier in Name |

Sound cues carry the asset name, gain and seek offset in seconds. Route them to the game mixer during playback. Batch receipts store cues for the first shutter sample. Audio mixing and video encoding are separate steps.

## Resuming work

Use a dedicated directory for each job. Change `SceneKey` when any scene input or rendering configuration changes. The inclusive frame range, dimensions, tracks, camera and job settings form part of each receipt. After cancellation or interruption rerun the same job. It checks each EXR digest, repairs missing or damaged frames and leaves intact frames in place. A different job or an untracked file at the same path causes an error.

## Reading the image

Each file uses uncompressed scanlines and 27 channels. Linear RGB sums Direct, Indirect and Emission. Raster holds the pre-tone-map real-time scene, including raster-only effects. Additional passes are Albedo, Roughness, Sun visibility, view depth Z in metres, world normal N, Motion and integer ID. ID zero is background. Other IDs are packet instance indices plus one. Motion points to the previous frame in pixels, with positive Y down. Use stable, unique MotionID values for moving rigid parts. Bone and morph deformation are excluded from the offline motion pass.

Lighting and Raster are averaged over the shutter interval. Geometric passes use the first subframe. The GPU integrator uses the scene's ray geometry and coverage tests, diffuse sampling and approximate glossy metal bounces. Transparent layers, particles and full raster shading can differ from the reference. Sampling is bounded to 1–1,024 samples, 1–12 bounces and 1–256 subframes. The [example test](sequence_test.go) renders a three-frame job and proves that a damaged frame is reproducible.

```sh
GOD3_GFX_BACKEND=vulkan go test -count=1 -tags trogon_rayquery -v -run '^Test(Scrub|VulkanBatch)$' ./film
```
