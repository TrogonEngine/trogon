# Show a loading screen

Package [`graphics/render/loading`](../loading/loading.go) holds the game still until its scene can be drawn whole. It waits for files, for shaders to be built, and for light probes and global illumination.

```go
bar := &loading.Bar{}
screen := loading.NewPlugin(loading.Config{Show: func(s loading.Status) error {
	w, h := win.FramebufferSize()
	return win.DrawOverlay(bar.Image(w, h, s.Fraction))
}})
app := core.NewApp(win, device, renderer, assets, scene, game, screen)
```

`Show` draws the screen over each frame. `Bar` is a plain one. For your own, draw any image or screen from `Status`: `Fraction` goes from 0 to 1 and never back, and `Files`, `Shaders`, `Probes` and `Work` are what is left of each.

No tick runs while the screen is up, and the clock stays paused afterwards if it was paused before.

| Setting | What it does |
| --- | --- |
| `Work` | Says how many steps of the game's own are left, such as rooms to generate |
| `Done` | Runs when the game goes on |
| `Shortest` | Keeps the screen up at least this long, so that it does not flash by |
| `Longest` | Starts the game anyway after this time, a minute by default. `Status.Late` is then set and the log says what is missing |
| `Manual` | Shows no screen at the start of the app |

Call `screen.Start()` for another level, right after its scene is in the world.

## Limits

- It counts things, not bytes. One large file moves the bar as much as a small one.
- It waits for what the camera of the first picture needs. What is only seen later loads later.
- Mesh colliders load with the first tick, after the screen. Until they are there physics moves nothing, so nobody falls through the floor.
