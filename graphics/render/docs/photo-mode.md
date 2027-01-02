# Screenshots and photo mode

Package [`graphics/render/media/photo`](../media/photo/photo.go) saves pictures of a game and gives it a photo mode: the simulation stands still while the player flies a camera around. It works with any game that draws through the render plugin.

```go
pics := photo.NewPlugin(photo.Config{Name: "Harbor", Saved: func(r photo.Result) {
	// r.Path is the PNG file, or r.Err says why there is none.
}})
app := core.NewApp(win, renderer, game, pics)
```

## Take a screenshot

`pics.Screenshot()` saves the next frame as the player sees it. The frame thread only reads the pixels back. Encoding and writing happen on a task, and `Saved` gets the result some frames later. When the game closes it first finishes the pictures that are on their way.

Pictures go into a folder with the game's name in the player's pictures folder. On Linux that is the folder that the desktop has set, whatever its language. `Config.Dir` names another place, and on Android and in the browser one is needed. A file is called `Harbor 2026-12-25 09.05.07.png`. Characters that some system does not allow in the name become dashes, and an existing file is never replaced.

## Preserve HDR

Set `photo.Config.HDR10` when the chosen view uses packed HDR10 or linear
scRGB. The file worker saves an opaque, full-range PQ PNG with BT.2020
primaries and ten significant bits in each 16-bit channel. Packed HDR10
codes are preserved. With scRGB the worker applies the same colour and
transfer conversion as the HDR10 output shader. The view must be HDR.
An SDR source reports `gfx.ErrUnsupported` through the capture result.
Use a viewer that supports PNG colour metadata to see the highlights.

## Add a photo mode

| Call | What it does |
| --- | --- |
| `Enter(options)` | Pauses the clock and starts with the game's view |
| `Move(controls, delta)` | Moves, turns, rolls and zooms by what the player did in this frame |
| `Settings()`, `Set(settings)` | Speed, field of view, roll and depth of field, for a panel with sliders |
| `ShowUI(true)` | Shows the interface, for that panel. Pictures are always without it |
| `Leave()` | Gives the view back, and resumes unless the game was paused before |

```go
eye := player.Position.Add(mgl32.Vec3{0, 1.6, 0})
space, _ := physics.SpaceOf(world)
err := pics.Enter(photo.Options{Subject: &eye, MaxDistance: 8, Space: space, Layers: physics.AllLayers &^ playerLayer})
```

The camera stays within `MaxDistance` of the subject, 10 metres by default. With a `Space` it stops at colliders and slides along them. Without one it passes through everything.

Input snapshots stand still in a pause, so read the photo mode's controls from the window or the controller. What is pressed during the visit never reaches the simulation, and buttons that are still held count as released when the game goes on.

The photo mode changes only the view inside the frame packet that is about to be drawn. It writes nothing to the world, so the state hash is the same before and after, and the game's camera is where it was to the last bit. Do not resume the clock or request ticks during the visit.

## Limits

- An interface drawn with `window.DrawFrame` or `window.DrawOverlay` lands on the window after the renderer. It is not in a picture, and the game must hide it itself in the photo mode. Screens of `graphics/render/scene/screenui`, other passes from `gfx.PassUI` on and the surface HUD are covered.
- What the game prepares for its own camera stays that way: mirrors and portals keep showing the view for the game's camera, and world partition cells and impostors are chosen around it. Keep `MaxDistance` moderate.
- A picture has the colours before the [colour blindness filter](camera-looks.md#colour-blindness) when the game draws into the window. With the default settings an HDR window is converted to SDR and highlights are limited to white.
- One screenshot waits for the graphics card to finish the frame, which can take a few milliseconds.
- Motion blur is off in the photo mode, as only the camera moves.

## Verify

```sh
GOWORK=off CGO_ENABLED=0 go test ./graphics/render/media/photo ./cmd/internal/walk -run 'Photo|Visit|Screenshot'
GOWORK=off CGO_ENABLED=0 GOD3_GFX_BACKEND=vulkan go test ./graphics/render -run 'PhotoMode|KeepViews'
```

With `GOD3_CAPTURE_DIR` set to a folder, the test in `cmd/internal/walk` draws on Vulkan and leaves its two pictures there.
