---
name: trogon-rendering
description: Build, light, capture and debug Trogon 2D or 3D visuals in Go. Use for scene3d, graphics/render/scene/scene2d, cameras, mesh and material rendering, shaders, particles, water, weather and GPU or software rendering.
---

# Trogon rendering

Resolve the SDK selected by the game. Examples below run at its module root, with `go` standing for the absolute `forks/trogon-go/trogon/go` wrapper in the shared workspace. Identify how the project currently draws before choosing an API.

| Goal | Starting point |
| --- | --- |
| Model viewer, interactive scene or browser demo | `graphics/scene3d/README.md` and `examples/viewer`. Build on `scene3d.New()`, the app's scene, camera and `Run` callback. |
| Game with authored entities | `cmd/newgame/template/view.go`, `look.go` and `examples/platforms/window.go`. Register assets, store and `graphics/render/scene/scenerender` for the right world. |
| Sprite game or mixed 2D/3D | `examples/lantern/view.go` and `examples/render/scene2d`. Use `graphics/render/scene/scene2d`. |
| Custom frame submission, materials, lights or GPU effects | `foundation/core/contracts/gfx`, `graphics/render/docs/graphics.md` and the matching `examples/render` command. Read [references/graphics.md](references/graphics.md). |

## Draw a playable scene

- For desktop game hosts follow the sample's main-thread ownership. `window.NewPlugin`, `wgpu.NewPlugin` and `render.NewPlugin` supply the window, device and renderer. `win.Drive(ctx, app)` handles startup and shutdown. Use plugin `Init` for creation that needs live resources. For a custom packet producer declare writes to `*gfx.Packets` before `render.SystemPublish` as in Lantern.
- In 2D set a camera with `Scene.Fit` on resize. `scene2d.Rect` uses a top-left origin. Convert upward-positive authored XY positions explicitly. Higher layers draw last. `SortY` orders within layers by feet. Confirm `Scene.Hit` and dragging after scaling and scrolling. Transparent sprite pixels can still hit. Set `Light` for receiving light, `Height` for shadows and `Glow` for bloom. Add a light to illuminate neighbours.
- In 3D check the active camera, clipping, world transforms, scale, lighting and the view target. Use `graphics/render/scene/camera.Follow` with player collision layers excluded and `Alone` on a system that queries the physics space. Call `Cut` across teleports. Use `graphics/render/docs/cameras.md` for input angles, occlusion and switching views.
- For a viewer, load models before entering the frame loop, then call `camera.Fit(model, aspect)`. For browser loads let event handlers return so fetch and worker callbacks can complete. `WriteSceneGLB` retains hierarchy and animation. `WriteGLB` flattens the current visible pose.

## Check pixels

```sh
OUT=$(mktemp -d)
go run ./cmd/headless -backend software -width 320 -height 180 -out "$OUT/cubes.png"
go test -short -count=1 ./graphics/render/scene/scene2d ./examples/lantern/...
```

The first command checks the SDK's built-in scene. For the requested project use its own render path, test harness or live `play.look` with a picture. Inspect actual images at the intended aspect ratio and compare the same camera, simulation tick, exposure and backend. For motion inspect several ticks. A null backend yields blank pixels. Use a supported physical device to verify hardware-specific effects and timing. Report any fallback or untested target.
