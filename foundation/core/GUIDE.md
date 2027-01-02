# Run a simulation with Core

The runtime under every other Trogon module: the app and its plugins, the fixed-tick clock, the system scheduler, worlds and entities, scripts and replay. It opens no window and draws nothing.

[Documentation](https://trogonengine.github.io/docs/core/) · [All modules](https://trogonengine.github.io/docs/modules/) · [Changelog](https://trogonengine.github.io/docs/changelogs/core/)

## Install

```sh
go get github.com/trogonengine/trogon@latest
```

Needs Go 1.27 or later.

## Write a plugin

A game is a list of plugins. Each one registers systems, and the app runs them in a checked order.

```go
package main

import (
	"fmt"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// Bell rings once a second of simulation time.
type Bell struct {
	core.BasePlugin
	ticks int
}

func (*Bell) ID() string { return "game.bell" }

func (b *Bell) Build(app *core.App) error {
	return app.AddSystem(core.FixedUpdate, core.System{
		Name: "game.bell",
		Run: func(*core.SystemCtx) {
			if b.ticks++; b.ticks%60 == 0 {
				fmt.Println("ding at tick", b.ticks)
			}
		},
	})
}

func main() {
	app := core.NewApp(store.NewPlugin(), &Bell{})
	if err := app.Start(); err != nil {
		panic(err)
	}
	defer app.Shutdown()
	app.Clock().SetPaused(true) // ask for ticks instead of following real time
	for range 120 {
		app.Clock().RequestTicks(1)
		if err := app.Frame(0); err != nil {
			panic(err)
		}
	}
}
```

It prints `ding at tick 60` and `ding at tick 120` at the default tick rate. The [world plugin](store) provides entities and scene storage. You can omit it for a counter like this.

1. Embed [`core.BasePlugin`](plugin.go) and give the plugin a unique `ID`. Declare required capabilities in `Requires`. Each capability has one provider.
2. Register systems in `Build`. Each [system](system.go) lists the shared components and resources it reads and writes. Order conflicting systems in the same stage with `After` or `Before`, or the app refuses to start.
3. Acquire resources in `Init`. If it fails, release anything you acquired before returning the error. The app calls `Shutdown` on successfully initialized plugins in reverse order.

## Control simulation time

The [clock](clock.go) defaults to 60 ticks per second and a catch-up limit of four ticks per frame. Change these defaults with [`App.SetFrameConfig`](frame.go) before `Start`. Use the same tick rate when recording and replaying.

- For real-time play, pass elapsed time to `App.Frame`. Check `Clock.Dropped()` for simulation time discarded by the catch-up limit.
- For exact steps, pause the clock and call `RequestTicks(n)`. The clock ignores elapsed time while processing the queue. `RequestedTicks()` reports how many ticks remain queued. The [engine guide](https://trogonengine.github.io/docs/tutorials/first-program/) uses one tick per frame to simulate a falling crate.
- A custom [`TickDriver`](frame.go) receives the number of ticks due after `PreUpdate` and chooses how many to run. A networked game can wait for input or restore a checkpoint and simulate ticks again.

Run the [counter example](example_test.go) from this repository. It requests six ticks. With the default driver, the first frame runs four and leaves two for the next frame.

```sh
GOWORK=off CGO_ENABLED=0 go test -run '^ExampleClock_RequestTicks$' -v .
```

## Remap controls

Pass the game's defaults to [`core.ParseActionMap`](actions.go). In this example the player can change either jump button independently. The pause key stays available even if the player tries to assign it to another action.

```json
{
  "move_axes": [0, 1],
  "look_axes": [2, 3],
  "move_response": {"dead_zone": 0.25, "curve": 0},
  "contexts": [{
    "name": "play", "enabled": true,
    "bindings": [
      {"action": "jump",  "device": "keyboard", "code": 44},
      {"action": "jump",  "device": "gamepad",  "code": 0},
      {"action": "use",   "device": "keyboard", "code": 8},
      {"action": "pause", "device": "keyboard", "code": 41, "locked": true}
    ]
  }]
}
```

Call `m.Step(app.Input().Snapshot(), capture)` once per fixed tick after the UI marks any input it consumed. Apply edits on the simulation goroutine between ticks. A held button must be released and pressed again to trigger a newly assigned action.

1. Build the settings screen from `m.Bindings("play")`. Each row includes its current button, default button, lock state and ID. Slots count from zero for each action in a context, across devices. Keep the order of an action's slots stable when updating defaults.
2. Call `m.Rebind(row.ID, button)`. If `errors.As` finds a `*core.BindingConflict`, the map is unchanged. For an unlocked conflict, offer to swap. On confirmation call `m.SwapBindings(row.ID, conflict.Existing.ID)`. Cancel needs no further action.
3. Use `m.FirstBinding("", "jump", core.DeviceKeyboard)` for a prompt that follows active contexts and the player's edits.

Run the [swap example](bindings_test.go) from the Core repository to see the jump and use keys trade places.

```sh
GOWORK=off go test -run '^ExampleActionMap_Rebind$' -v .
```

Adjust the stick with [`m.SetMoveResponse`](stick.go). A dead zone of 0.25 treats the inner quarter of the stick's travel as neutral in every direction. At 0.625 travel the remaining range is halfway covered, so a linear curve (0) gives 0.5 speed and a cubic curve (1) gives 0.125. Intermediate values blend the two. After a menu captures a held stick, it must return to the neutral circle before movement resumes.

Save the JSON from [`m.MarshalProfile()`](bindings.go) in the player's settings. It contains only changes from the defaults. `m.LoadProfile(data)` replaces all overrides together and leaves the current settings intact on error. `m.ResetProfile()` restores the game's defaults without changing active contexts.

## Use controllers

A game that opens [`graphics/render/window`](../../graphics/render/window) needs no reader of its own. The buttons and sticks of every controller arrive as `core.DeviceGamepad` events, and the action map above works with them. For a game with one player nothing else is needed: any controller drives it, and a second one does not disturb the first.

[`contracts/platform`](contracts/platform/pads.go) names the codes. They follow the W3C Standard Gamepad and count by position, so `platform.PadSouth` is the bottom button on every controller.

- `move_axes` gives `MoveX` and `MoveY`, and `look_axes` gives `TurnX` and `TurnY`, from -1 to 1. `LookX` and `LookY` stay the distance of the mouse, so add the two: `yaw -= s.LookX*mouse + s.TurnX*speed*dt`.
- A trigger is a button (`platform.PadLT`, `platform.PadRT`) and an axis from 0 to 1 (`in.Axis(platform.PadLeftTrigger)`).
- The window hides the drift of a worn stick with a dead zone of 0.12. `SetStickDeadZone` changes it. The `dead_zone` of `move_response` comes on top.
- The left stick pushed far is also a button, `platform.PadStickUp` and so on, for menus. Do not offer these on a screen that changes the controls.
- When a controller is unplugged or the window loses the focus, all that was held is released. What is still held when the focus comes back acts only after it was let go.

`in.LastUsed()` tells which device the player used last, to show the right button name. `in.PadLost()` is true for one tick when that controller goes away.

```go
in := ctx.MustResource[*core.InputSnapshot]()
if in.PadLost() {
	pause()
}
device, family := in.LastUsed()
if code, ok := actions.FirstBinding("", "jump", device); ok && device == core.DeviceGamepad {
	hint = platform.PadLabel(family, code) // "A", "×" or "B"
}
```

For a settings screen, `win.(platform.Gamepads).Gamepads()` lists the connected controllers by name. Set `NoGamepads` in the window's settings if something else reads the controllers, such as [Steam Input](../../network/steam/README.md), or each press counts twice.

### Several players at one machine

[`core.NewPlayers`](players.go) gives each player devices and an action map of their own. Step it once per fixed tick in place of the action map.

```go
players, err := core.NewPlayers(config, 4)

// In each fixed tick:
for i, s := range players.Step(in, capture) {
	move(i, s) // the core.ActionSnapshot of player i
}
for _, device := range players.Joining() { // someone without a player pressed a button
	for i := range players.Len() {
		if players.Devices(i) == 0 {
			err = players.Assign(i, device)
			break
		}
	}
}
if len(players.Lost()) > 0 {
	pause()
}
```

- The keyboard and mouse are one device, `core.KeyboardMouse`. A player can have it together with a controller: `core.KeyboardMouse | core.PadDevice(1)`.
- The press that joins a player does nothing else in the game.
- An unplugged controller keeps its player. When one of the same model comes back, it gets its old number and plays on. To let the player take another controller, check `players.Missing(i)` before you look for a free place, and assign that player what `Joining` returns.
- `players.Actions(i)` is the action map of a player, for their own bindings, and `players.LastUsed(i)` tells which button names to show them.

The snapshots are plain values, so a recording or a networked game stores one per player and tick. A replay of the recorded events joins the same players again, as long as the game makes the same calls.

The window reads controllers on Linux, Windows, Android and in the browser, but not on macOS and iOS. On Linux the player needs read access to the controller's `/dev/input/event*` device, which desktops give by default. A browser shows a controller only after its first press. Motion sensors and touchpads are not read. No run on a real controller is recorded yet.

## Use a touch screen

Fingers arrive as `core.DeviceTouch`, whose codes count from 0. `Touches` lists them, with the ones lifted in this tick:

```go
in := ctx.MustResource[*core.InputSnapshot]()
for _, t := range in.Touches(nil) {
	if !t.Down && !t.Cancelled && t.Ticks < 15 && t.Distance() < 20 {
		tap(t.X, t.Y) // physical pixels, as in.Pointer
	}
}
if zoom, dx, dy, ok := in.Pinch(); ok { // two fingers
	camera.Zoom *= zoom
	camera.Pan(dx, dy)
}
```

The first finger also acts as the mouse, so menus work without other code. A game that reads both sets `NoTouchMouse` in the window's settings, or it counts one finger twice.

For a game that plays with a controller, [`graphics/render/touchpad`](../../graphics/render/touchpad/touchpad.go) puts one on the screen. The game reads it as any other controller:

```go
pad := touchpad.New(touchpad.Default()) // or your own list of controls
win := window.NewPlugin(window.Config{Title: "My game", TouchPad: pad})

// In a Render system, after render.SystemDraw:
w, h := win.FramebufferSize()
err := win.DrawOverlay(pad.Image(w, h, float32(win.ScaleFactor())))
```

Hide it with `pad.SetVisible(false)` in menus, where its controls would cover the buttons, and when `in.LastUsed()` says that the player took a real device. Fingers beside the controls still reach the game.

Pens count as fingers, without their pressure. No run on a real touch screen is recorded yet.

## Vibrate the controller

Open the window with `Vibration: true` and add the plugin of [`graphics/render/window/vibration`](../../graphics/render/window/vibration/vibration.go).

```go
win := window.NewPlugin(window.Config{Vibration: true})
pads := vibration.NewPlugin(vibration.Config{})
app := core.NewApp(win, pads)

pads.Play(vibration.Effect{Strong: 0.8, Weak: 0.3, Duration: 200 * time.Millisecond})
```

`Strong` is the heavy, slow motor and `Weak` the light, fast one, both from 0 to 1. When effects overlap, each motor follows the strongest. `Play` returns an ID for `Stop`, and `StopAll` ends everything. Give the player a setting from 0 to 100% and pass it to `SetStrength` as 0 to 1.

Effects end when the window loses the focus, when the game pauses and when it closes. An effect started during the pause does play, so a settings screen can give a sample. The controller used last vibrates. Without a controller, or with one that has no motors, nothing happens and nothing needs checking.

Vibration is output only. It runs on real time and is no part of the simulation, its state hash or a replay. Call `Play` from a presentation system that reads the game's events. When a tick is simulated again after a rollback, do not start its effects twice.

The window sends the effects to the controller on Linux, Windows and in the browser, but not on Android and macOS. On Linux the player needs write access to the controller's `/dev/input/event*` device. With several players the controller used last vibrates, whoever holds it. No run on a real controller is recorded yet.

## Build gameplay in Go

Import `github.com/trogonengine/trogon/foundation/core/gameplay/code` to define a scene and exercise it without opening a window. The following test sends a signal from a button to a platform. The signal reaches the platform one tick later.

```go
func TestPlatform(t *testing.T) {
    s := code.New("Platform")
    button := s.Entity("Button").Do(code.If(code.Interact(), code.Send(1)))
    platform := s.Entity("Platform").Do(code.If(code.Signal(1), code.Move(code.Y, 2)))

    trip := s.Test("Raise")
    trip.At(1).Interact(button).Pending(platform, 1)
    trip.At(2).Position(platform, code.Y, 2)
    if _, err := s.RunTests(); err != nil {
        t.Fatal(err)
    }
}
```

`s.Build()` returns a new store for each simulation. Use `gameplay.Mermaid(st)` to inspect its graph. To highlight the second tick of the test above, import `gameplay` and `gameplay/scenario` from Core and continue inside the test.

```go
st, err := s.Build()
if err != nil {
    t.Fatal(err)
}
run, err := scenario.StartReplay(st, s.Tests()[0].Inputs, 2)
if err != nil {
    t.Fatal(err)
}
if err := run.Step(st); err != nil {
    t.Fatal(err)
}
paths, err := run.StepTraced(st)
if err != nil {
    t.Fatal(err)
}
diagram, err := gameplay.MermaidTrace(st, paths)
if err != nil {
    t.Fatal(err)
}
t.Log(diagram)
```

Replay applies inputs before each tick and skips assertions. The runner reuses the path map. Copy a trace value before stepping again if you need to keep it.

To load the scene into a game, capture a fresh store with `world.Capture(st, core.ScenePersist)` and call `world.Instantiate` with the play store and the same mask. Register `gameplay.Plugin{}` alongside the world plugin and register `gfx.SceneLight` if the scene uses lights. Check the error and skipped component count before stepping the game.

## Packages

| Package | What it does |
| --- | --- |
| [`core`](..) | App, plugins, stages, clock, input, events, tasks and commands |
| [`store`](store) | The world plugin: entities, components, hierarchy and saves |
| [`contracts`](contracts) | Types that modules share without importing each other: `world`, `physics`, `gfx`, `assets`, `audio`, `platform`, `ui`, `perf` and `agent` |
| [`gameplay/code`](gameplay/code) | Go definitions for scenes, bounded gameplay programs and fixed-tick tests |
| [`saves`](saves/README.md) | Save slots with pictures, backups and a folder for each player |
| [`online`](online/README.md) | Cloud saves and achievements that also work offline |
| [`script`](script) | Coroutines that belong to an entity and run in spawn order |
| [`exact`](exact) | Math for matching simulation results across processors |
| [`vec`](vec) | Batch math for hot loops |
| [`tools/schemagen`](tools/schemagen) | Generates component schemas, accessors and serializers |

## Change a component

The shared interfaces and component IDs live in [contracts](contracts). Run `go generate ./...` and review the generated files and [schema.lock](schema.lock). The lock records every component and field ID ever issued.

## Morph targets

[`gfx.morph_weights`](contracts/gfx/morph.go) blends an entity's mesh towards
its morph targets, by name. Any code may set the weights, each tick and without
allocating:

```go
w, err := gfx.NewMorphWeights("smile", "blink") // up to 64 names
if err != nil {
	return err
}
w.Set("smile", .5)
blink := w.Index("blink") // look a name up once when many are set
w.SetAt(blink, 1)
```

Names that the mesh lacks are ignored, and targets that are not named keep the
mesh's default weight. An instance shows the 16 weights with the largest absolute values. If you look up a name supplied at runtime, check that `Index` returned a nonnegative index before calling `SetAt`.

## Same results on every processor

A replay and an online game need the simulation to give the same bits on amd64
and arm64. Go may fuse `x*y + z` into one instruction that rounds once, and
does so on arm64, so a simulation:

- writes `float64(x*y) + z`, and converts a product that a function returns;
- takes `Sin`, `Cos`, `Atan2` and `Hypot` from `foundation/core/exact`, not from `math`;
- does without the `mgl32` functions that sum products, such as `Len`, `Cross`
  and `Quat.Rotate`.

[`exacttest.Check(t, []string{"./..."})`](exact/exacttest) compiles the packages for arm64 and
fails for each place that breaks these rules. Run the tests without `-short` to include this check.

## Test

```sh
GOWORK=off CGO_ENABLED=0 go test -short ./...
```

## Releases and license

Trogon is before 1.0, so a release can change an API or a file format in place. The engine modules share one [version](../../VERSION) and tag. See the [release policy](https://trogonengine.github.io/docs/trogon/versions/).

[GPL v3](../../LICENSE).
