# Platforms: Go plugins in a running scene

Two plugins compiled into the engine. [Platforms](platforms.go) moves entities on the fixed tick and emits an event at each end of a track. `Stops` requires its capability and counts the events. Neither needs a window, so the [test](platforms_test.go) steps them directly. The same world and plugins also run live in a [window](window.go).

Run from the SDK root. The first command renders the start, the second renders 90 ticks later.

```sh
export CGO_ENABLED=0
go run ./examples/platforms -ticks 1 -out start.png
go run ./examples/platforms -out moved.png
go test ./examples/platforms
```

The second run prints `wrote moved.png after 90 ticks: 7 platforms, 2 arrivals`. The sphere has risen and the near row of cubes has slid toward the camera. Pass `-backend vulkan` to render on a GPU. The default renders on the CPU and takes a few seconds.

To watch it move, open a window. It needs a display and draws on the GPU.

```sh
go run ./examples/platforms -window
```

The sphere rises and falls once a second and the near row of cubes slides out and back every three seconds. The title bar counts the arrivals and each new count is printed, as in `tick 91: 9 arrivals`. Close the window to quit, or pass `-seconds 10` to quit after ten seconds. The last line printed is `window closed after 600 ticks and 600 frames drawn: 7 platforms, 55 arrivals`, with your own numbers. `-out`, `-ticks` and `-backend` do not apply with `-window`.

To check the sound without a sound card, run a [scenario](testdata/scenarios/arrivals.json) and read the report.

```sh
go run ./examples/platforms -listen examples/platforms/testdata/scenarios/arrivals.json
```

[Sounds](sound.go) plays a clip at each arrival and [listen.go](listen.go) records it. The scenario allows six voices, too few for the eight sounds at tick 90. The report shows which arrivals lost their voice, which were masked, and a chime that is heard 418 ms late because it had to wait for a free voice. Agents get the same report from [`audio.listen`](../../agents/GETTING_STARTED.md#check-the-sound-of-a-game).

What to copy into a game:

- Register per-world systems through `world.Systems` in `Build`. Declare every component the system writes, or start-up fails when another system touches it unordered.
- Order gameplay `Before: "world.propagate"` so children and the renderer see the move in the same tick.
- Derive motion from the tick number or from component state. Plugin fields are not part of a snapshot or the state hash.
- Send facts to other plugins as events. They arrive one tick later, which is why 90 ticks report two arrivals and not three.
- A window is the same App with other plugins around it: `window.New`, `wgpu.NewPlugin`, `scenerender.New` with `Surface: true`, then `win.Drive(ctx, app)` on the main thread. `Drive` starts the App, so spawn the scene in a plugin's `Init`.
- Gameplay systems run on play worlds only. An edit world runs derived systems, so the editor shows platforms at rest.
