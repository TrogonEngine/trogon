# UI clock and consumed events (U16, U2, local carry)

TrogonEngine/ui branch `integration/m3.10` carries both changes as independent commits on 588d65e. Neither exists in gogpu/ui `main`.

## U16 · Injectable clock (d5bbceb)

`app.WithClock(func() time.Time)` and `(*Window).SetClock` replace `time.Now` for `ctx.Now()` and `ctx.DeltaTime()`, so animations, transitions, hover delays and scroll momentum follow the host's fixed tick. Pointer events built from plain mouse callbacks take their timestamps from the same clock, so double-click timing is deterministic. `FrameStats` stays on the wall clock. `offscreen.Renderer` and the background animation pump still use wall time.

## U2 · Consumed events (6402e6f)

`HandleEvent`, `HandleIMEEvent` and `HandlePointerEvent` return whether an overlay, the focus manager, a captured widget or the widget tree consumed the event. A gesture that takes a pointer on Down consumes the press through Up or Cancel. `(*Window).TextInputFocused()` reports an enabled text input with focus. Letters typed into a focused field arrive as separate character events, so the host checks `TextInputFocused` before its own shortcuts.

## Tests

`app/clock_test.go` and `app/consumed_test.go`. The full suite with `GOWORK=off`, `go test -race ./app` and the API golden pass. Patch coverage is 61 of 61 lines.
