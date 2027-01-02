package app

import "time"

// WithClock sets the clock the window reads UI time from.
//
// Everything in the UI that depends on time reads it from this clock:
// [widget.Context.Now] and [widget.Context.DeltaTime] (animations,
// transitions, tooltip and hover delays, scroll momentum), and the
// timestamps of the pointer events the window synthesizes from mouse
// callbacks (double- and triple-click timing). When nil, or when the option
// is not given, the clock is [time.Now].
//
// A host that runs its own loop, such as a game engine with a fixed tick,
// passes a clock that advances with that loop so the UI moves in step with
// it; a test passes one it steps by hand. Pointer timestamps are measured in
// Unix nanoseconds, so the clock should return times between the years 1678
// and 2262 — a fixed start time plus the elapsed ticks, for example.
//
// See [Window.SetClock] to change the clock after the App is created.
func WithClock(now func() time.Time) Option {
	return func(c *appConfig) {
		c.clock = now
	}
}

// SetClock sets the clock the window reads UI time from, or restores the
// wall clock ([time.Now]) when now is nil. See [WithClock] for what reads it.
//
// The context's frame timing is rebased on the new clock, so the DeltaTime
// of the next [Window.Frame] is measured on it rather than across the two
// clocks.
func (w *Window) SetClock(now func() time.Time) {
	w.clock = now
	w.ctx.BeginFrame(w.now())
}

// now returns the current time on the window's clock.
func (w *Window) now() time.Time {
	if w.clock != nil {
		return w.clock()
	}
	return time.Now()
}
