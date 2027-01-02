# Play an overlay

Build a `motion.Document` with a canvas size, frame rate, frame count and layers. Add keys with `Layer.Set`. The [frame test](motion_test.go) interpolates the position and opacity of a box between two keys.

1. Call `Document.Compile` with the filesystem that holds the referenced images. Use `nil` for the self-contained box example. Handle compilation errors before starting playback.
2. Create one `Canvas.Player()` per independent clock. Call `Player.Advance(dt)` once per update and handle any events it returns.
3. Use `Player.Draw` to draw into a Go image. For a GPU overlay, call `Player.NewSurface` once, update the surface when the frame changes, and close it before releasing the renderer.

Run the clock, frame and surface checks from the SDK root.

```sh
go test ./presentation/motion -run '^Test(PlayerClock|Frame|PlayerSurface)$'
```

The [renderer integration test](../../graphics/render/motion_surface_test.go) exercises the graphics contract without making the player depend on a rendering backend.
