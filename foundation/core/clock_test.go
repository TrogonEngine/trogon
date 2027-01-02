package core_test

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

const ms = time.Millisecond

// tickApp returns a started App whose only system counts FixedUpdate runs.
func tickApp(t testing.TB, cfg core.FrameConfig) (app *core.App, ran *int) {
	t.Helper()
	app = core.NewApp()
	if err := app.SetFrameConfig(cfg); err != nil {
		t.Fatalf("SetFrameConfig(%+v): %v", cfg, err)
	}
	ran = new(int)
	if err := app.AddSystem(core.FixedUpdate, core.System{Name: "sim.count", Run: func(*core.SystemCtx) { *ran++ }}); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return app, ran
}

// TestFrameTickCounts is the exit evidence for the fixed-timestep
// accumulator: for a table of frame-delta sequences, the number of
// FixedUpdate ticks each frame runs, the time left in the accumulator after
// it, and what was dropped. It covers the per-frame cap and what happens to
// the leftover when the cap is hit.
func TestFrameTickCounts(t *testing.T) {
	const unit = core.TickUnit
	hz50 := core.FrameConfig{TickRate: 50} // a 20 ms tick: round numbers
	type frame struct {
		dt    time.Duration
		ticks int
		acc   int64 // accumulator after the frame; unit is one tick
	}
	tests := []struct {
		name    string
		cfg     core.FrameConfig
		scale   float64 // time scale; 0 leaves the default
		frames  []frame
		dropped time.Duration
		drops   uint64
	}{
		{
			name:   "frame time equals the tick: one tick per frame",
			cfg:    hz50,
			frames: []frame{{20 * ms, 1, 0}, {20 * ms, 1, 0}, {20 * ms, 1, 0}},
		},
		{
			name: "default rate is 60 Hz with a cap of 4",
			frames: []frame{
				{16_666_667, 1, 20}, {16_666_667, 1, 40}, {16_666_667, 1, 60},
				{time.Second, 4, 60},
			},
			// 4 ticks at 60 Hz round up to 66_666_667 ns.
			dropped: time.Second - 66_666_667,
			drops:   1,
		},
		{
			name: "a frame a hair short of a tick runs none, and nothing is lost",
			frames: []frame{
				{16_666_666, 0, 999_999_960}, {16_666_666, 1, 999_999_920}, {16_666_666, 1, 999_999_880},
			},
		},
		{
			name: "240 Hz display, 60 Hz ticks: most frames run no tick",
			frames: []frame{
				{4_166_667, 0, 250_000_020}, {4_166_667, 0, 500_000_040}, {4_166_667, 0, 750_000_060}, {4_166_667, 1, 80},
				{4_166_667, 0, 250_000_100}, {4_166_667, 0, 500_000_120}, {4_166_667, 0, 750_000_140}, {4_166_667, 1, 160},
			},
		},
		{
			name:   "20 fps display, 50 Hz ticks: 2 and 3 ticks alternate",
			cfg:    hz50,
			frames: []frame{{50 * ms, 2, unit / 2}, {50 * ms, 3, 0}, {50 * ms, 2, unit / 2}, {50 * ms, 3, 0}},
		},
		{
			name:   "exactly the cap: four ticks, nothing dropped",
			cfg:    hz50,
			frames: []frame{{80 * ms, 4, 0}, {80 * ms, 4, 0}},
		},
		{
			name:   "the cap with a fraction already banked: four ticks, the fraction stays",
			cfg:    hz50,
			frames: []frame{{18 * ms, 0, unit * 9 / 10}, {80 * ms, 4, unit * 9 / 10}, {2 * ms, 1, 0}},
		},
		{
			name:    "one nanosecond over the cap is dropped",
			cfg:     hz50,
			frames:  []frame{{80*ms + 1, 4, 0}},
			dropped: 1,
			drops:   1,
		},
		{
			name: "a hitch is not caught up: four ticks, the excess is dropped, the banked fraction stays",
			cfg:  hz50,
			frames: []frame{
				{10 * ms, 0, unit / 2},
				{time.Second, 4, unit / 2},
				{10 * ms, 1, 0},
				{3 * time.Second, 4, 0},
				{20 * ms, 1, 0},
			},
			dropped: 920*ms + 2920*ms,
			drops:   2,
		},
		{
			name:    "the largest delta does not overflow, and the drop counter saturates",
			cfg:     hz50,
			frames:  []frame{{math.MaxInt64, 4, 0}, {math.MaxInt64, 4, 0}, {20 * ms, 1, 0}},
			dropped: math.MaxInt64,
			drops:   2,
		},
		{
			name:   "a zero or negative delta runs nothing and changes nothing",
			cfg:    hz50,
			frames: []frame{{10 * ms, 0, unit / 2}, {0, 0, unit / 2}, {-5 * time.Second, 0, unit / 2}, {math.MinInt64, 0, unit / 2}, {10 * ms, 1, 0}},
		},
		{
			name: "a configured cap of 2",
			cfg:  core.FrameConfig{TickRate: 100, MaxTicksPerFrame: 2},
			frames: []frame{
				{10 * ms, 1, 0},
				{25 * ms, 2, 0}, // 5 ms over the 20 ms budget
				{5 * ms, 0, unit / 2},
				{20 * ms, 2, unit / 2},
			},
			dropped: 5 * ms,
			drops:   1,
		},
		{
			name:    "a cap of 1 never runs two ticks",
			cfg:     core.FrameConfig{TickRate: 50, MaxTicksPerFrame: 1},
			frames:  []frame{{100 * ms, 1, 0}, {20 * ms, 1, 0}, {39 * ms, 1, 0}},
			dropped: 80*ms + 19*ms,
			drops:   2,
		},
		{
			name:    "1 Hz ticks",
			cfg:     core.FrameConfig{TickRate: 1},
			frames:  []frame{{500 * ms, 0, unit / 2}, {500 * ms, 1, 0}, {10 * time.Second, 4, 0}},
			dropped: 6 * time.Second,
			drops:   1,
		},
		{
			name:   "the highest rate and the highest cap",
			cfg:    core.FrameConfig{TickRate: 10_000, MaxTicksPerFrame: 1_000},
			frames: []frame{{100 * time.Microsecond, 1, 0}, {50 * ms, 500, 0}, {100 * ms, 1000, 0}},
		},
		{
			name:  "time scale 2: ticks come due twice as fast, and whole ticks beyond the cap are dropped",
			cfg:   hz50,
			scale: 2,
			frames: []frame{
				{10 * ms, 1, 0},
				{30 * ms, 3, 0},
				{5 * ms, 0, unit / 2},
				{80 * ms, 4, unit / 2},     // 8.5 ticks due: 4 run, 4 dropped, the half stays
				{time.Second, 4, unit / 2}, // clamped to 80 ms real first
			},
			// Simulation time: 80 ms beyond the cap; then 920 ms real beyond
			// the budget, doubled, plus another 80 ms beyond the cap.
			dropped: 80*ms + 1840*ms + 80*ms,
			drops:   2,
		},
		{
			name:   "time scale 0.5: a tick every other frame",
			cfg:    hz50,
			scale:  0.5,
			frames: []frame{{20 * ms, 0, unit / 2}, {20 * ms, 1, 0}, {20 * ms, 0, unit / 2}, {20 * ms, 1, 0}},
		},
		{
			name:   "time scale 0.5 halves what a hitch drops",
			cfg:    hz50,
			scale:  0.5,
			frames: []frame{{time.Second, 2, 0}},
			// 920 ms real beyond the budget is 460 ms of simulation time.
			dropped: 460 * ms,
			drops:   1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app, ran := tickApp(t, tt.cfg)
			c := app.Clock()
			if tt.scale != 0 {
				if err := c.SetTimeScale(tt.scale); err != nil {
					t.Fatal(err)
				}
			}
			total := 0
			for i, f := range tt.frames {
				before := *ran
				if err := app.Frame(f.dt); err != nil {
					t.Fatalf("frame %d: %v", i, err)
				}
				total += f.ticks
				if got := *ran - before; got != f.ticks {
					t.Errorf("frame %d (dt %v): FixedUpdate ran %d times, want %d", i, f.dt, got, f.ticks)
				}
				if got := app.Time().Ticks; got != f.ticks {
					t.Errorf("frame %d (dt %v): Time().Ticks = %d, want %d", i, f.dt, got, f.ticks)
				}
				if got := c.AccumulatorForTest(); got != f.acc {
					t.Errorf("frame %d (dt %v): accumulator = %d, want %d", i, f.dt, got, f.acc)
				}
				if got, want := c.Alpha(), float32(float64(f.acc)/float64(unit)); got != want {
					t.Errorf("frame %d (dt %v): alpha = %v, want %v", i, f.dt, got, want)
				}
				if got := c.Alpha(); got < 0 || got > 1 {
					t.Errorf("frame %d: alpha %v is outside [0, 1]", i, got)
				}
				if max := c.MaxTicksPerFrame(); f.ticks > max {
					t.Fatalf("frame %d: the table expects %d ticks, above the cap of %d", i, f.ticks, max)
				}
			}
			if got := c.Tick(); got != uint64(total) {
				t.Errorf("Tick() = %d, want %d", got, total)
			}
			if c.Dropped() != tt.dropped || c.Drops() != tt.drops {
				t.Errorf("dropped %v in %d frames, want %v in %d", c.Dropped(), c.Drops(), tt.dropped, tt.drops)
			}
		})
	}
}

// TestClockDoesNotDrift checks the claim that makes the integer accumulator
// worth having: frames that add up to a whole number of seconds run exactly
// that many seconds of ticks, at a rate whose period is not a whole number
// of nanoseconds.
func TestClockDoesNotDrift(t *testing.T) {
	for _, dt := range []time.Duration{ms, 2500 * time.Microsecond, 6_944_000 /* about 144 Hz */, 7 * ms, 16_666_600} {
		app, ran := tickApp(t, core.FrameConfig{})
		// At 60 Hz, frames of dt first add up to a whole number of ticks
		// after 1e9 / gcd(1e9, 60 dt) frames: 250,000 for the last entry.
		var elapsed time.Duration
		frames := 0
		for app.Clock().AccumulatorForTest() != 0 || frames == 0 {
			if err := app.Frame(dt); err != nil {
				t.Fatal(err)
			}
			elapsed += dt
			frames++
			if frames > 2_000_000 {
				t.Fatalf("dt %v: the accumulator never returned to zero", dt)
			}
		}
		// elapsed x 60 Hz, in ticks, must be exact.
		if got, want := int64(*ran)*core.TickUnit, int64(elapsed)*60; got != want {
			t.Errorf("dt %v: %d frames (%v) ran %d ticks, want exactly %d/1e9", dt, frames, elapsed, *ran, want)
		}
		if app.Clock().Drops() != 0 {
			t.Errorf("dt %v: dropped time", dt)
		}
	}
}

// TestClockPauseAndStep covers pause and explicit stepping: a paused clock
// accumulates nothing and keeps its alpha, the rest of the frame still runs,
// and requested ticks run exactly, with alpha forced to 1.
func TestClockPauseAndStep(t *testing.T) {
	const unit = core.TickUnit
	var app *core.App
	var updates, draws, fixedRuns int
	pauseAtFrame := uint64(0)
	app = start(t, []reg{
		in(core.PreUpdate, "host.events", run(func(c *core.SystemCtx) {
			if pauseAtFrame != 0 && c.Time().Frame == pauseAtFrame {
				app.Clock().SetPaused(true)
			}
		})),
		fixed("sim.count", run(func(*core.SystemCtx) { fixedRuns++ })),
		in(core.Update, "view.count", run(func(*core.SystemCtx) { updates++ })),
		in(core.Render, "draw.count", run(func(*core.SystemCtx) { draws++ })),
	})
	if err := app.SetFrameConfig(core.FrameConfig{TickRate: 50}); !errors.Is(err, core.ErrLifecycle) {
		t.Fatalf("SetFrameConfig after Start = %v, want ErrLifecycle", err)
	}
	c := app.Clock()

	frames := 0
	frame := func(dt time.Duration, wantTicks int, wantAcc int64, wantAlpha float32) {
		t.Helper()
		before := fixedRuns
		if err := app.Frame(dt); err != nil {
			t.Fatalf("Frame: %v", err)
		}
		frames++
		if got := fixedRuns - before; got != wantTicks {
			t.Errorf("frame %d: ran %d ticks, want %d", frames, got, wantTicks)
		}
		if got := c.AccumulatorForTest(); got != wantAcc {
			t.Errorf("frame %d: accumulator = %d, want %d", frames, got, wantAcc)
		}
		if got := c.Alpha(); got != wantAlpha {
			t.Errorf("frame %d: alpha = %v, want %v", frames, got, wantAlpha)
		}
		if updates != frames || draws != frames {
			t.Errorf("frame %d: Update ran %d times and Render %d: paused or not, every frame runs them", frames, updates, draws)
		}
	}

	// The default clock: 60 Hz, so 25 ms is a tick and a half.
	frame(25*ms, 1, unit/2, 0.5)

	c.SetPaused(true)
	if !c.Paused() {
		t.Fatal("Paused() = false after SetPaused(true)")
	}
	frame(25*ms, 0, unit/2, 0.5) // nothing accumulates; alpha keeps its value
	frame(10*time.Second, 0, unit/2, 0.5)
	if c.Dropped() != 0 || c.Drops() != 0 {
		t.Errorf("a paused clock dropped %v: time that passes while paused is not catch-up", c.Dropped())
	}
	if got, want := app.Time().Delta, 66_666_667*time.Nanosecond; got != want {
		t.Errorf("Delta while paused = %v, want %v: presentation time keeps flowing, clamped to the budget", got, want)
	}

	// Single-step while paused: exactly one tick, and alpha 1 so the stepped
	// state is what is drawn.
	c.RequestTicks(1)
	frame(25*ms, 1, unit/2, 1)
	frame(25*ms, 0, unit/2, 1) // still paused, still showing the stepped state
	if got := c.Tick(); got != 2 {
		t.Errorf("Tick() = %d, want 2", got)
	}

	// More requested ticks than the cap spread over frames.
	c.RequestTicks(4)
	c.RequestTicks(2)
	c.RequestTicks(0)
	c.RequestTicks(-7)
	if got := c.RequestedTicks(); got != 6 {
		t.Fatalf("RequestedTicks() = %d, want 6", got)
	}
	frame(0, 4, unit/2, 1)
	if got := c.RequestedTicks(); got != 2 {
		t.Errorf("RequestedTicks() = %d after a frame at the cap, want 2", got)
	}
	frame(0, 2, unit/2, 1)
	frame(0, 0, unit/2, 1)

	// Resume: the accumulator continues from where it stopped.
	c.SetPaused(false)
	frame(10*ms, 1, unit/10, 0.1)

	// A request on a running clock overrides the frame's delta.
	c.RequestTicks(1)
	frame(time.Second, 1, unit/10, 1)
	if c.Drops() != 0 {
		t.Errorf("a stepped frame dropped time; its delta is ignored, not caught up")
	}
	frame(15*ms, 1, 0, 0)

	// A pause made during PreUpdate applies to the frame that is running.
	pauseAtFrame = app.Time().Frame + 1
	frame(50*ms, 0, 0, 0)
	if !c.Paused() {
		t.Error("the PreUpdate system did not pause the clock")
	}

	// A request far beyond what fits in an int saturates instead of
	// wrapping.
	c.RequestTicks(math.MaxInt)
	c.RequestTicks(math.MaxInt)
	if got := c.RequestedTicks(); got != math.MaxInt {
		t.Errorf("RequestedTicks() = %d, want it saturated at %d", got, math.MaxInt)
	}
}

func TestClockDefaultsAndSettings(t *testing.T) {
	t.Run("the zero App has a usable clock", func(t *testing.T) {
		app := new(core.App)
		c := app.Clock()
		if c.TickRate() != 60 || c.MaxTicksPerFrame() != 4 || c.TimeScale() != 1 || c.Paused() ||
			c.Tick() != 0 || c.Alpha() != 0 || c.RequestedTicks() != 0 || c.Dropped() != 0 || c.Drops() != 0 {
			t.Errorf("zero clock = %+v", c)
		}
		want := core.FrameConfig{TickRate: core.DefaultTickRate, MaxTicksPerFrame: core.DefaultMaxTicksPerFrame}
		if got := app.FrameConfig(); got != want {
			t.Errorf("FrameConfig() = %+v, want %+v", got, want)
		}
		if got := app.Time(); got != (core.FrameTime{TickRate: 60}) {
			t.Errorf("Time() = %+v", got)
		}
		// Pausing before Start holds from the first frame.
		c.SetPaused(true)
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		if err := app.Frame(time.Second); err != nil {
			t.Fatal(err)
		}
		if c.Tick() != 0 {
			t.Errorf("a clock paused before Start ran %d ticks", c.Tick())
		}
	})

	t.Run("SetFrameConfig", func(t *testing.T) {
		for _, cfg := range []core.FrameConfig{
			{TickRate: -1}, {TickRate: 10_001}, {MaxTicksPerFrame: -1}, {MaxTicksPerFrame: 1_001},
		} {
			app := core.NewApp()
			if err := app.SetFrameConfig(cfg); !errors.Is(err, core.ErrFrameConfig) {
				t.Errorf("SetFrameConfig(%+v) = %v, want ErrFrameConfig", cfg, err)
			}
			if got := app.FrameConfig(); got.TickRate != 60 || got.MaxTicksPerFrame != 4 {
				t.Errorf("a rejected config changed the settings to %+v", got)
			}
		}
		app := core.NewApp()
		cfg := core.FrameConfig{TickRate: 120, MaxTicksPerFrame: 8, PauseUnfocused: true, PauseOccluded: true}
		if err := app.SetFrameConfig(cfg); err != nil {
			t.Fatal(err)
		}
		if got := app.FrameConfig(); got != cfg {
			t.Errorf("FrameConfig() = %+v, want %+v", got, cfg)
		}
		if app.Clock().TickRate() != 120 || app.Clock().MaxTicksPerFrame() != 8 {
			t.Errorf("the clock did not take the configuration")
		}
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		if err := app.SetFrameConfig(core.FrameConfig{}); !errors.Is(err, core.ErrLifecycle) {
			t.Errorf("SetFrameConfig after Start = %v, want ErrLifecycle", err)
		}
		if got := app.FrameConfig(); got != cfg {
			t.Errorf("a refused SetFrameConfig changed the settings to %+v", got)
		}
	})

	t.Run("SetTimeScale", func(t *testing.T) {
		c := core.NewApp().Clock()
		for _, bad := range []float64{-1, -0.001, 1000.5, math.Inf(1), math.Inf(-1), math.NaN()} {
			if err := c.SetTimeScale(bad); !errors.Is(err, core.ErrFrameConfig) {
				t.Errorf("SetTimeScale(%v) = %v, want ErrFrameConfig", bad, err)
			}
			if c.TimeScale() != 1 {
				t.Errorf("a rejected time scale was stored: %v", c.TimeScale())
			}
		}
		for _, ok := range []float64{0, 0.25, 1, 1000} {
			if err := c.SetTimeScale(ok); err != nil || c.TimeScale() != ok {
				t.Errorf("SetTimeScale(%v) = %v, TimeScale() = %v", ok, err, c.TimeScale())
			}
		}
	})

	t.Run("time scale 0 stops time without pausing", func(t *testing.T) {
		app, ran := tickApp(t, core.FrameConfig{TickRate: 50})
		if err := app.Frame(10 * ms); err != nil {
			t.Fatal(err)
		}
		if err := app.Clock().SetTimeScale(0); err != nil {
			t.Fatal(err)
		}
		for _, dt := range []time.Duration{20 * ms, time.Second} {
			if err := app.Frame(dt); err != nil {
				t.Fatal(err)
			}
		}
		c := app.Clock()
		if *ran != 0 || c.AccumulatorForTest() != core.TickUnit/2 || c.Alpha() != 0.5 || c.Dropped() != 0 {
			t.Errorf("at time scale 0: %d ticks, accumulator %d, alpha %v, dropped %v", *ran, c.AccumulatorForTest(), c.Alpha(), c.Dropped())
		}
	})

	t.Run("FrameTime", func(t *testing.T) {
		ft := core.FrameTime{Tick: 216_000, TickRate: 60}
		if got := ft.Seconds(); got != 3600 {
			t.Errorf("Seconds() = %v, want 3600", got)
		}
		if got := ft.TickSeconds(); got != 1.0/60 {
			t.Errorf("TickSeconds() = %v, want 1/60", got)
		}
		// Ten hours in: tick / rate stays exact to the tick, where summing
		// float32 seconds would not.
		ft.Tick = 10*3600*60 + 1
		if got, want := ft.Seconds()-36000, 1.0/60; math.Abs(got-want) > 1e-9 {
			t.Errorf("one tick past ten hours is %v s past, want %v", got, want)
		}
	})
}
