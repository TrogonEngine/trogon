package core

import (
	"errors"
	"fmt"
	"sync/atomic"
	"time"
)

// FrameConfig holds the settings of the frame loop that are fixed for a run.
// Set it with [App.SetFrameConfig] before Start. The zero FrameConfig is the
// default configuration.
type FrameConfig struct {
	// TickRate is the number of simulation ticks per second, from 1 to
	// 10000. Zero means [DefaultTickRate]. The rate is part of what makes a
	// run reproducible: a replay is only valid at the rate it was recorded
	// at.
	TickRate int
	// MaxTicksPerFrame is the most FixedUpdate ticks one frame runs, from 1
	// to 1000. Zero means [DefaultMaxTicksPerFrame]. It is also the
	// catch-up budget: a frame's real delta is clamped to this many tick
	// periods, and the excess is dropped (see [Clock]).
	MaxTicksPerFrame int
	// PauseUnfocused holds the simulation while the App is [AppUnfocused].
	PauseUnfocused bool
	// PauseOccluded holds the simulation while the App is [AppOccluded].
	PauseOccluded bool
}

// AppState is the state of the application as its host sees it: focused,
// in the background, hidden, or suspended. It decides whether a frame
// simulates and whether it draws. The driver reports it with
// [App.SetAppState].
//
// It is not the App's plugin lifecycle (Start and Shutdown), which the
// driver has nothing to do with.
type AppState uint8

// The application states, in order of decreasing activity. The zero AppState
// is AppActive.
//
// What core does in each state:
//
//	State          Simulation                        Draw half
//	AppActive      runs                              runs
//	AppUnfocused   runs, or held (PauseUnfocused)    runs
//	AppOccluded    runs, or held (PauseOccluded)     skipped
//	AppSuspended   held                              skipped
//
// A held simulation behaves like a paused clock: no time is accumulated and
// no tick comes due, while the other stages of the update half keep
// running, and ticks requested with [Clock.RequestTicks] or
// [World.RequestTicks] still run. What
// else a state means (audio ducking, releasing keys, frame caps, the
// watchdog) belongs to the plugins that own those things; they read
// [App.AppState].
const (
	// AppActive is a visible window with input focus.
	AppActive AppState = iota
	// AppUnfocused is a visible window without input focus.
	AppUnfocused
	// AppOccluded is a window that shows nothing: minimized, fully covered,
	// or on a hidden tab. Presenting to it may block, so the draw half is
	// skipped.
	AppOccluded
	// AppSuspended is a process the system has put to sleep or locked.
	AppSuspended

	appStateCount = iota // number of states
)

// String returns the state's name as written in code, such as
// "AppOccluded".
func (s AppState) String() string {
	switch s {
	case AppActive:
		return "AppActive"
	case AppUnfocused:
		return "AppUnfocused"
	case AppOccluded:
		return "AppOccluded"
	case AppSuspended:
		return "AppSuspended"
	}
	return fmt.Sprintf("AppState(%d)", uint8(s))
}

// frameState is everything the frame loop keeps on the App. The zero
// frameState is ready to use.
type frameState struct {
	updateScratch, drawScratch scratchArena
	drawing                    bool
	observeTick                func(time.Duration)
	drive                      TickDriver
	clock                      Clock
	events                     EventBus
	input                      Input

	pauseUnfocused bool
	pauseOccluded  bool
	state          AppState
	settle         bool // the app state changed and no update half has clamped its delta for it yet

	index         uint64        // update halves begun
	delta         time.Duration // the current frame's clamped real delta
	inputDelta    time.Duration // before catch-up and transition clamps
	inputScale    float64       // scale when the clock advanced
	inputSettling bool          // clamped for an app state transition
	ticks         int           // ticks the current frame has run so far

	// busy is set while a frame half runs. It is what makes a re-entrant or
	// concurrent call an error rather than a torn frame. A system that
	// panics leaves it set, like the schedule's own running flag.
	busy     atomic.Bool
	updating bool // unlike busy, clears on panic so the host can shut down
	quit     atomic.Bool

	// safePoint holds the functions run at the frame's safe point; see
	// addSafePoint.
	safePoint []func()
}

// held reports whether the app state holds the simulation.
func (f *frameState) held() bool {
	switch f.state {
	case AppUnfocused:
		return f.pauseUnfocused
	case AppOccluded:
		return f.pauseOccluded
	case AppSuspended:
		return true
	}
	return false
}

// SetFrameConfig sets the frame loop's fixed settings. A composition root
// calls it before Start; an App that never calls it runs with the defaults.
//
// It fails with [ErrFrameConfig] if a field is out of range, and with
// [ErrLifecycle] once Start has been called.
func (a *App) SetFrameConfig(cfg FrameConfig) error {
	if a.state != stateNew {
		return fmt.Errorf("%w: SetFrameConfig called on a %s app", ErrLifecycle, a.state)
	}
	if cfg.TickRate < 0 || cfg.TickRate > maxTickRate {
		return fmt.Errorf("%w: tick rate %d is not in [1, %d]", ErrFrameConfig, cfg.TickRate, maxTickRate)
	}
	if cfg.MaxTicksPerFrame < 0 || cfg.MaxTicksPerFrame > maxTickCap {
		return fmt.Errorf("%w: %d ticks per frame is not in [1, %d]", ErrFrameConfig, cfg.MaxTicksPerFrame, maxTickCap)
	}
	f := &a.frame
	f.clock.configure(cfg.TickRate, cfg.MaxTicksPerFrame)
	f.pauseUnfocused, f.pauseOccluded = cfg.PauseUnfocused, cfg.PauseOccluded
	return nil
}

// FrameConfig returns the frame loop's settings with the defaults filled
// in.
func (a *App) FrameConfig() FrameConfig {
	f := &a.frame
	return FrameConfig{
		TickRate:         f.clock.TickRate(),
		MaxTicksPerFrame: f.clock.MaxTicksPerFrame(),
		PauseUnfocused:   f.pauseUnfocused,
		PauseOccluded:    f.pauseOccluded,
	}
}

// Clock returns the simulation clock: tick counter, pause, time scale and
// explicit stepping. It is valid from the moment the App exists, so a
// composition root can pause the clock before the first frame.
//
// Ordinary play worlds share the App's tick counter. Step-only worlds keep
// their own counters. See [World.Tick] and [World.RequestTicks].
func (a *App) Clock() *Clock { return &a.frame.clock }

// ClockInput reports the elapsed time before clamping, the simulation speed
// and whether an app state change limited catch-up to one tick. Profilers
// read this after PreUpdate, once the clock has advanced. A system may
// already have changed the speed again by the end of the update.
func (a *App) ClockInput() (elapsed time.Duration, scale float64, settling bool) {
	f := &a.frame
	return f.inputDelta, f.inputScale, f.inputSettling
}

// Events returns the simulation event bus: the bus that [SystemCtx.Emit]
// and [SystemCtx.Events] use, swapped at the start of every fixed tick. A
// plugin uses it from Build to register an event type with explicit sizes
// (see [EventBus.Register]); saving and state hashing use it to reach the
// queued events. Every play world that ticks with the App shares it. A
// step-only world has a bus of its own; see [World.Events].
//
// The App owns the bus, rather than holding it as a resource, for three
// reasons. The frame must find it without a lookup. A resource can be
// replaced or removed by any system that declares a write, and the frame
// would then swap a bus nobody emits to. And as a resource every emitter
// would have to declare a write of the same *EventBus, which would make
// all emitters conflict, when events are exactly the thing that never
// conflicts.
func (a *App) Events() *EventBus { return &a.frame.events }

// Input returns the App's input queue and per-tick snapshot. Window,
// gamepad and replay plugins push events into it; systems read the
// snapshot as the resource *InputSnapshot. See [Input].
func (a *App) Input() *Input { return &a.frame.input }

// SetTickObserver installs an optional profiler before startup. It times
// individual ticks including command flush and end-of-tick hashing. The
// callback runs synchronously and must never modify simulation state.
func (a *App) SetTickObserver(fn func(time.Duration)) error {
	if a.state != stateNew {
		return fmt.Errorf("%w: tick observer requires a new app", ErrLifecycle)
	}
	a.frame.observeTick = fn
	return nil
}

// TickDriver decides which ticks a frame runs, in place of the App. It is
// called once in every update half, after PreUpdate, with the number of ticks
// that are due, and runs as many as it likes. An error ends the frame, and
// FrameUpdate returns it.
//
// It is for play over a network, which waits for others at times, and at times
// puts back a checkpoint and simulates some ticks again.
type TickDriver func(due int, ticks Ticks) error

// Ticks runs ticks within a frame. It is good during one call of a
// [TickDriver].
type Ticks struct{ app *App }

// Run runs the next n ticks: for each the counter is incremented, the events
// are swapped and the FixedUpdate stage runs.
func (t Ticks) Run(n int) error {
	for range n {
		if err := t.app.runTick(); err != nil {
			return err
		}
	}
	return nil
}

// Rewind makes tick the last one that ran, after the state at its end was
// restored. Unlike with [Clock.Restore], the time of the frame goes on. Every
// world that ticks with the App is affected.
func (t Ticks) Rewind(tick uint64) { t.app.frame.clock.tick = tick }

// SetTickDriver installs what decides the ticks of each frame, or takes it
// away with nil. It must not be called while a frame runs.
func (a *App) SetTickDriver(d TickDriver) error {
	if a.frame.busy.Load() {
		return fmt.Errorf("%w: SetTickDriver called while a frame runs", ErrLifecycle)
	}
	a.frame.drive = d
	return nil
}

// Time returns the current reading of the clocks; see [FrameTime]. Systems
// use [SystemCtx.Time].
func (a *App) Time() FrameTime {
	f := &a.frame
	return FrameTime{
		Tick:     f.clock.tick,
		TickRate: f.clock.TickRate(),
		Frame:    f.index,
		Delta:    f.delta,
		Alpha:    f.clock.alpha,
		Ticks:    f.ticks,
	}
}

// AppState returns the application state last reported with
// [App.SetAppState]. A new App is [AppActive].
func (a *App) AppState() AppState { return a.frame.state }

// SetAppState reports a change of application state. The driver calls it,
// on the goroutine that calls FrameUpdate, when the host tells it the window
// lost or gained focus, was hidden or shown, or the process was suspended or
// resumed. A window plugin may equally call it while it drains host events
// in PreUpdate.
//
// Every change of state resets the accumulator and clamps the delta of the
// next update half to one tick period: the time around a transition says
// nothing about how far the simulation should move, so it is dropped (and
// counted in [Clock.Dropped] if the simulation is running) instead of being
// caught up in a burst. If the call comes during PreUpdate, the update half
// that is clamped is the one running.
//
// Reporting the state the App is already in does nothing. An unknown state
// fails with [ErrFrameConfig].
func (a *App) SetAppState(s AppState) error {
	if s >= appStateCount {
		return fmt.Errorf("%w: SetAppState(%s)", ErrFrameConfig, s)
	}
	f := &a.frame
	if s == f.state {
		return nil
	}
	f.state = s
	f.settle = true
	f.clock.resetAccumulator()
	return nil
}

// Rendering reports whether the draw half runs in the current application
// state. While it is false, [App.FrameDraw] does nothing, and a driver whose
// pacing came from presenting must pace itself some other way (a sleeping
// limiter), or the loop spins.
func (a *App) Rendering() bool {
	return a.frame.state == AppActive || a.frame.state == AppUnfocused
}

// RequestQuit asks whatever drives the App to stop calling frames; see
// [FrameDriver]. It only sets a flag: nothing stops until the driver looks,
// and Shutdown is still the caller's job. It is safe to call from any
// goroutine, including from a system.
func (a *App) RequestQuit() { a.frame.quit.Store(true) }

// QuitRequested reports whether [App.RequestQuit] has been called. It is
// safe to call from any goroutine.
func (a *App) QuitRequested() bool { return a.frame.quit.Load() }

// Frame runs one whole frame: the update half and then the draw half. It is
// [App.FrameUpdate] followed by [App.FrameDraw], for callers that have both
// on one goroutine: headless runs, tests and tools. A host whose windowing
// library calls an update callback and a draw callback separately calls the
// two halves instead; the systems cannot tell the difference.
//
// dt is the real time since the previous frame. The App never reads a wall
// clock: whoever drives it measures the time, or makes it up.
func (a *App) Frame(dt time.Duration) error {
	if err := a.FrameUpdate(dt); err != nil {
		return err
	}
	return a.FrameDraw()
}

// FrameUpdate runs the update half of a frame. In order:
//
//  1. the safe point: queued requests from outside the frame run here, with
//     no system running;
//  2. the PreUpdate stage;
//  3. the clock advances and reports zero to [Clock.MaxTicksPerFrame]
//     ticks due. A custom [TickDriver] may run fewer or more;
//  4. for each tick the counter advances, the simulation event bus is
//     swapped and the FixedUpdate stage runs;
//  5. the Update stage, then the PostUpdate stage, with the frame's
//     interpolation alpha known.
//
// dt is the real time since the previous update half, measured by the
// caller. A negative dt counts as zero.
//
// FrameUpdate never blocks and never starts a goroutine, and it allocates
// nothing itself. It may be called any number of times between draw halves:
// a host that redraws only when something changed still updates.
//
// It fails with [ErrLifecycle] unless the App is running, and when a frame
// half is already running: from inside a system or a safe-point function,
// or from two goroutines at once. A panic in a system propagates unchanged
// and poisons the App: every later frame half fails with [ErrLifecycle].
func (a *App) FrameUpdate(dt time.Duration) error {
	return a.updateHalf("FrameUpdate", dt, 0)
}

// FrameDraw runs the draw half of a frame: the Render stage, then the
// PostRender stage. It draws whatever the last update half left behind, so
// it may be called without an update in between (a redraw), and it may run
// on a different goroutine from the update half as long as the two never
// overlap. A host whose main thread waits while its render thread draws
// satisfies that.
//
// While the application state stops rendering (see [App.Rendering]) it does
// nothing and returns nil, so a host can keep calling it.
//
// It fails with [ErrLifecycle] under the same conditions as
// [App.FrameUpdate], and a panic in a system has the same effect.
func (a *App) FrameDraw() error {
	if err := a.enterFrame("FrameDraw"); err != nil {
		return err
	}
	a.frame.drawScratch.reset()
	a.frame.drawing = true
	var err error
	if a.Rendering() {
		if err = a.RunStage(Render); err == nil {
			err = a.RunStage(PostRender)
		}
	}
	a.frame.drawing = false
	a.frame.busy.Store(false)
	return err
}

// enterFrame claims the frame for one half, or says why it cannot.
func (a *App) enterFrame(method string) error {
	if !a.frame.busy.CompareAndSwap(false, true) {
		return fmt.Errorf("%w: %s called while a frame half is running (from inside a system or a safe-point function, or from two goroutines at once), or after a system panicked", ErrLifecycle, method)
	}
	if a.state != stateRunning {
		a.frame.busy.Store(false)
		return fmt.Errorf("%w: %s called on a %s app", ErrLifecycle, method, a.state)
	}
	return nil
}

// updateHalf is FrameUpdate with step exact ticks requested first. The
// request is made only once the frame is certain to run, so a refused call
// leaves nothing behind.
func (a *App) updateHalf(method string, dt time.Duration, step int) error {
	if err := a.enterFrame(method); err != nil {
		return err
	}
	a.frame.clock.RequestTicks(step)
	err := a.runUpdate(dt)
	if a.sched.shutdown.Load() {
		err = errors.Join(err, a.Shutdown())
	}
	a.frame.busy.Store(false)
	return err
}

// runUpdate is the body of the update half.
func (a *App) runUpdate(dt time.Duration) error {
	f := &a.frame
	f.updateScratch.reset()
	f.drawScratch.reset()
	f.updating = true
	defer func() { f.updating = false }()
	c := &f.clock
	f.index++
	f.ticks = 0
	delta, excess := c.clampDelta(dt, c.MaxTicksPerFrame())
	f.delta = delta

	for i := range f.safePoint {
		f.safePoint[i]()
	}
	if err := a.RunStage(PreUpdate); err != nil {
		return err
	}

	// The clock advances after PreUpdate, so that a pause, a tick request
	// or a change of app state made there (they arrive as queued requests
	// and host events) applies to this frame.
	f.inputDelta, f.inputScale, f.inputSettling = max(dt, 0), c.TimeScale(), f.settle
	if f.settle {
		f.settle = false
		var more time.Duration
		delta, more = c.clampDelta(delta, 1)
		excess += more
		f.delta = delta
	}
	hold := f.held()
	if hold || c.paused || c.TimeScale() == 0 {
		// No tick comes due, but the ones asked of step-only worlds run.
		c.requested = max(c.requested, int64(min(a.stepsAsked(), c.MaxTicksPerFrame())))
	}
	due, ticks := c.advance(delta, excess, hold), Ticks{a}
	if f.drive != nil {
		if err := f.drive(due, ticks); err != nil {
			return err
		}
	} else if err := ticks.Run(due); err != nil {
		return err
	}

	if err := a.RunStage(Update); err != nil {
		return err
	}
	return a.RunStage(PostUpdate)
}

// runTick runs one tick.
func (a *App) runTick() error {
	f := &a.frame
	var start time.Time
	if f.observeTick != nil {
		start = time.Now()
	}
	f.clock.beginTick()
	f.ticks++
	f.events.Swap()
	f.input.tick(f.clock.tick) // this tick's input snapshot (input.go)
	a.tickBegin()              // due command batches apply (command.go, world.go)
	if err := a.RunStage(FixedUpdate); err != nil {
		return err
	}
	a.tickEnd() // automatic state hashes (world.go)
	if f.observeTick != nil {
		f.observeTick(time.Since(start))
	}
	return nil
}

// addSafePoint registers f to run at the frame's safe point: at the start
// of every update half, before the PreUpdate stage's systems, on the
// goroutine that called FrameUpdate. No system is running there and the
// world is consistent, which is what app.Do needs to run its queued thunks
// (blueprint §5.5, §5.6). Functions run in the order they were added.
//
// It is the hook for the app.Do queue, which is not part of this file: the
// queue calls addSafePoint once, with its drain function, before the first
// frame. The drain function must return within its own time budget; nothing
// here bounds it. While it runs, a.frame.busy is set, so a thunk that calls
// a frame half gets [ErrLifecycle]; a.sched.running is false, which tells a
// safe point from a system.
func (a *App) addSafePoint(f func()) {
	a.frame.safePoint = append(a.frame.safePoint, f)
}
