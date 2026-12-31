# Shading rates

On a device with `gfx.FeatureVariableRateShading` the material of a surface can run once for a block of up to 4x4 pixels. Coverage and depth keep the full resolution, so outlines stay sharp. Today that is Vulkan with `VK_KHR_fragment_shading_rate`. Elsewhere the options below change nothing.

## Following the viewer’s gaze

Enable adaptive shading and set each view’s `Foveation` before rendering.
For example, `gfx.Foveation{Center: mgl32.Vec2{.5,.5}, Radius: .1, Transition: .08}`
protects the central 10% radius measured against the shorter view dimension.
The centre uses normalized coordinates from the upper left. The region
sweeps across the last gaze interval and widens to cover partial tiles.
A transition band limits how quickly the shader can reduce the rate.
A zero radius restores ordinary adaptive shading. The application supplies
gaze samples, including any tracking calibration.

## By contrast and motion

```go
render.Config{AdaptiveShading: render.DefaultAdaptiveShading}
```

or `Renderer.SetAdaptiveShading` between frames. Before the opaque pass, a small pass picks a rate for each tile of 16x16 pixels. It looks at the last frame, moved to where the camera is now. A tile gets coarser where the error stays below what the eye notices at that brightness, and motion raises that limit. The method is from Yang and others, "Visually Lossless Content and Motion Adaptive Shading in Games", 2019.

A coarse tile shows less detail than there is. So each tile is shaded in full in every eighth frame, and only gets coarser right after that. It may get finer at any time.

Give independently moving parts stable, unique, nonzero `Instance.MotionID`
values. Adaptive shading compares poses in the same world origin and projects
both bounds into the current camera. It requests full rate over the moving
part and newly visible wall for one frame. A disappearing part also protects
the area it uncovered. Skinned parts protect their joint bounds every frame.
An unknown bound, such as an active morph or a dynamic mesh, conservatively
protects the whole view. Explicit coarse material rates can still override
the adaptive rate.

The number is the error that may go unseen. In the gallery of `cmd/devicefeatures` (14 area lights, ten with shadows, the camera walks and turns, 1920x1080, RTX 3070 Ti, no anti-aliasing):

| Threshold | Runs of the material | Opaque pass | GPU frame | PSNR |
| --- | --- | --- | --- | --- |
| 0 (off) | 100 % | 3.83 ms | 4.23 ms | |
| 0.01 (default) | 33 % | 1.74 ms | 2.23 ms | 51.1 dB |
| 0.02 | 29 % | 1.61 ms | 2.09 ms | 48.0 dB |
| 0.035 | 25 % | 1.52 ms | 2.00 ms | 44.3 dB |
| 0.07 | 21 % | 1.36 ms | 1.85 ms | 41.1 dB |

The pass that picks the rates takes 0.07 ms. From 0.02 on, blocks show in soft highlights when you look closely. The option helps where materials and lights are the cost, and does nothing for a scene of many small triangles. It is off by default because it changes the picture.

Limits:

- Only the opaque pass uses the adaptive rate texture. Traced light and the scene behind a portal keep the full rate.
- Alpha masks, fading objects and materials whose shader discards keep the full rate too.
- Untagged parts use camera motion only. They can lose detail as they enter previously smooth tiles.
- With 4x anti-aliasing the device may refuse the largest blocks and use smaller ones.

## By material

`MaterialDesc.ShadingRate` sets the rate wherever the material shows, without looking at the picture. It applies to opaque and transparent mesh draws, including ordered and optical transparency, projected decals and mesh particles. Use it for large smooth surfaces. It works with or without the option above, and the coarser of the two counts.
