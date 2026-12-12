package core

import (
	"context"
	"fmt"
	"time"
)

// FrameDriver is whatever calls an App's frames. The engine never owns a
// loop of its own: it exposes [App.FrameUpdate] and [App.FrameDraw], which
// never block, and a driver decides when they run. Which driver a program
// uses is its composition root's choice; nothing else in the engine cares.
//
// The kinds of driver (blueprint §3):
//
//   - Host callback: the windowing library owns the loop. It calls an update
//     callback and a draw callback, possibly on different threads, and the
//     driver forwards them to FrameUpdate and FrameDraw. This is the desktop
//     case, and it also covers the modal loop Windows runs while a window is
//     dragged or resized, which such a library drives through the same
//     callbacks.
//   - Browser: the animation-frame callback calls both halves.
//   - Own loop: a GPU device with no window; the driver loops over
//     [App.Frame].
//   - Headless: a tight loop or explicit steps, with made-up time. That is
//     [ManualDriver], the only driver in this package; the others live with
//     the window they are bound to.
//
// Every driver keeps to the same contract:
//
//   - The App is started before Drive and shut down after it, by the
//     caller. Drive does neither. The one exception is a host that
//     creates the GPU device inside its own loop (gogpu): its driver
//     takes an App that has not been started, starts it once the host is
//     ready, shuts it down before the host releases the device, and says
//     so in its documentation (plugins/window).
//   - The halves never overlap, and no half is called from inside a system.
//     They may run on different goroutines or OS threads only if something
//     orders them (a host whose main thread waits for its render thread
//     does). Everything else on the App that is not documented as safe from
//     any goroutine is called from the goroutine that calls FrameUpdate.
//   - dt is real elapsed time since the previous FrameUpdate, from a
//     monotonic source, measured by the driver or its host. The App clamps
//     it; the driver does not need to.
//   - FrameDraw may be skipped, or called again without an update between.
//     FrameUpdate is called even when nothing will be drawn, because queued
//     requests are served there.
//   - Changes of application state are reported with [App.SetAppState].
//     While [App.Rendering] is false the driver must not spin: with no
//     presentation to wait for, it sleeps or waits for host events.
//   - An error from a half ends the run: Drive stops calling frames and
//     returns it.
//   - Drive also ends, returning nil, when [App.QuitRequested] becomes true
//     or the host closes; and when ctx is done, returning ctx's error. It
//     checks both at least once per frame.
type FrameDriver interface {
	// Drive calls app's frames until the run is over, and returns why it
	// ended: nil for a requested or natural end, ctx's error if ctx was
	// done first, or the error of the frame half that failed.
	Drive(ctx context.Context, app *App) error
}

// ManualDriver drives an App with made-up time and no pacing: frames run as
// fast as the caller asks for them, and each one advances the clock by the
// same amount. Tests, tools and headless runs use it; because the App reads
// no clock of its own, a run driven this way is the same every time.
//
// The zero ManualDriver steps exactly one tick per frame, without end.
type ManualDriver struct {
	// Delta is the real time each frame is told has passed.
	//
	// Zero, the default, selects exact stepping: every frame runs exactly
	// one tick, through [Clock.RequestTicks], whatever the tick rate and
	// whether or not the clock is paused. The interpolation alpha is then
	// always 1, so a frame draws exactly the state its tick produced.
	//
	// A positive Delta is fed to the accumulator like a host's measured
	// time, so a frame runs zero or more ticks and the App behaves as it
	// would under a display with that frame time, pause and time scale
	// included.
	Delta time.Duration
	// Frames is the number of frames Drive runs before it returns. Zero
	// means no limit: Drive runs until the App asks to quit or ctx is done.
	Frames uint64
}

// Step runs one frame: both halves, on the calling goroutine. It returns
// the frame's error, or an [ErrFrameConfig] error if Delta is negative.
func (d ManualDriver) Step(app *App) error {
	if d.Delta < 0 {
		return fmt.Errorf("%w: ManualDriver.Delta is %v", ErrFrameConfig, d.Delta)
	}
	step := 0
	if d.Delta == 0 {
		step = 1
	}
	if err := app.updateHalf("ManualDriver.Step", d.Delta, step); err != nil {
		return err
	}
	return app.FrameDraw()
}

// Drive runs frames in a tight loop until Frames frames have run, the App
// asks to quit, or ctx is done, checking the last two before every frame.
// See [FrameDriver] for what it returns.
func (d ManualDriver) Drive(ctx context.Context, app *App) error {
	for n := uint64(0); d.Frames == 0 || n < d.Frames; n++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if app.QuitRequested() {
			return nil
		}
		if err := d.Step(app); err != nil {
			return err
		}
	}
	return nil
}
