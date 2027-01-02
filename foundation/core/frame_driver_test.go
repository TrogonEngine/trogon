package core_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

var _ core.FrameDriver = core.ManualDriver{}

func TestManualDriverStep(t *testing.T) {
	t.Run("the zero driver steps exactly one tick per frame", func(t *testing.T) {
		for _, rate := range []int{0, 50, 60, 144, 1000} {
			app, trace := tracedApp(t, core.FrameConfig{TickRate: rate})
			var want []string
			for i := range 5 {
				if err := (core.ManualDriver{}).Step(app); err != nil {
					t.Fatalf("%d Hz, step %d: %v", rate, i, err)
				}
				want = append(want, wantFrame(uint64(i+1), 1)...)
				tm := app.Time()
				if tm.Tick != uint64(i+1) || tm.Frame != uint64(i+1) || tm.Ticks != 1 {
					t.Errorf("%d Hz, step %d: tick %d, frame %d, %d ticks; want %d, %d, 1", rate, i, tm.Tick, tm.Frame, tm.Ticks, i+1, i+1)
				}
				// The stepped state is drawn exactly, not blended with the
				// one before it.
				if tm.Alpha != 1 || tm.Delta != 0 {
					t.Errorf("%d Hz, step %d: alpha %v, delta %v; want 1 and 0", rate, i, tm.Alpha, tm.Delta)
				}
			}
			if got := callNames(*trace); !slices.Equal(got, want) {
				t.Errorf("%d Hz: ran\n\t%v\nwant\t%v", rate, got, want)
			}
			if c := app.Clock(); c.RequestedTicks() != 0 || c.AccumulatorForTest() != 0 || c.Drops() != 0 {
				t.Errorf("%d Hz: exact stepping left %d requested ticks, accumulator %d, %d drops", rate, c.RequestedTicks(), c.AccumulatorForTest(), c.Drops())
			}
		}
	})

	t.Run("exact stepping ignores pause, time scale and app state", func(t *testing.T) {
		app, ran := tickApp(t, core.FrameConfig{})
		app.Clock().SetPaused(true)
		if err := app.Clock().SetTimeScale(0); err != nil {
			t.Fatal(err)
		}
		if err := app.SetAppState(core.AppSuspended); err != nil {
			t.Fatal(err)
		}
		for range 10 {
			if err := (core.ManualDriver{}).Step(app); err != nil {
				t.Fatal(err)
			}
		}
		if *ran != 10 {
			t.Errorf("ran %d ticks, want 10", *ran)
		}
	})

	t.Run("a fixed delta goes through the accumulator", func(t *testing.T) {
		app, ran := tickApp(t, core.FrameConfig{TickRate: 50})
		d := core.ManualDriver{Delta: 10 * ms}
		var got []int
		for range 6 {
			before := *ran
			if err := d.Step(app); err != nil {
				t.Fatal(err)
			}
			got = append(got, *ran-before)
		}
		if want := []int{0, 1, 0, 1, 0, 1}; !slices.Equal(got, want) {
			t.Errorf("ticks per frame = %v, want %v", got, want)
		}
		if tm := app.Time(); tm.Delta != 10*ms || tm.Alpha != 0 {
			t.Errorf("delta %v, alpha %v; want 10ms and 0", tm.Delta, tm.Alpha)
		}
		// So it respects pause, as a display-driven run would.
		app.Clock().SetPaused(true)
		if err := d.Step(app); err != nil {
			t.Fatal(err)
		}
		if err := d.Step(app); err != nil {
			t.Fatal(err)
		}
		if *ran != 3 {
			t.Errorf("a paused clock ran ticks under a fixed delta: %d in all, want 3", *ran)
		}
	})

	t.Run("a negative delta is refused", func(t *testing.T) {
		app, ran := tickApp(t, core.FrameConfig{})
		d := core.ManualDriver{Delta: -ms}
		if err := d.Step(app); !errors.Is(err, core.ErrFrameConfig) {
			t.Errorf("Step = %v, want ErrFrameConfig", err)
		}
		if err := d.Drive(context.Background(), app); !errors.Is(err, core.ErrFrameConfig) {
			t.Errorf("Drive = %v, want ErrFrameConfig", err)
		}
		if *ran != 0 || app.Time().Frame != 0 {
			t.Errorf("a refused step ran %d ticks in %d frames", *ran, app.Time().Frame)
		}
	})
}

func TestManualDriverDrive(t *testing.T) {
	t.Run("runs the frames asked for", func(t *testing.T) {
		app, trace := tracedApp(t, core.FrameConfig{})
		if err := (core.ManualDriver{Frames: 7}).Drive(context.Background(), app); err != nil {
			t.Fatalf("Drive: %v", err)
		}
		var want []string
		for i := range 7 {
			want = append(want, wantFrame(uint64(i+1), 1)...)
		}
		if got := callNames(*trace); !slices.Equal(got, want) {
			t.Errorf("ran\n\t%v\nwant\t%v", got, want)
		}
		// A second Drive continues the same run.
		if err := (core.ManualDriver{Frames: 3, Delta: 50 * ms}).Drive(context.Background(), app); err != nil {
			t.Fatalf("Drive: %v", err)
		}
		if tm := app.Time(); tm.Frame != 10 || tm.Tick != 7+9 {
			t.Errorf("after 3 more frames of 3 ticks: frame %d, tick %d; want 10 and 16", tm.Frame, tm.Tick)
		}
	})

	t.Run("stops when the app asks to quit", func(t *testing.T) {
		var app *core.App
		app = start(t, []reg{fixed("sim.scenario", run(func(c *core.SystemCtx) {
			if c.Time().Tick == 5 {
				app.RequestQuit()
			}
		}))})
		if app.QuitRequested() {
			t.Fatal("QuitRequested() = true on a new app")
		}
		if err := (core.ManualDriver{}).Drive(context.Background(), app); err != nil {
			t.Fatalf("Drive: %v", err)
		}
		if tm := app.Time(); tm.Tick != 5 || tm.Frame != 5 || !app.QuitRequested() {
			t.Errorf("stopped at tick %d, frame %d (quit requested: %v); want 5 and 5", tm.Tick, tm.Frame, app.QuitRequested())
		}
		// The request stands: another Drive runs nothing.
		if err := (core.ManualDriver{Frames: 3}).Drive(context.Background(), app); err != nil {
			t.Fatalf("Drive: %v", err)
		}
		if got := app.Time().Frame; got != 5 {
			t.Errorf("Drive ran %d frames after a quit request", got-5)
		}
	})

	t.Run("stops when the context is done", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		app := start(t, []reg{in(core.PostRender, "host.signal", run(func(c *core.SystemCtx) {
			if c.Time().Frame == 3 {
				cancel()
			}
		}))})
		if err := (core.ManualDriver{}).Drive(ctx, app); !errors.Is(err, context.Canceled) {
			t.Errorf("Drive = %v, want context.Canceled", err)
		}
		if got := app.Time().Frame; got != 3 {
			t.Errorf("ran %d frames, want 3", got)
		}
		if err := (core.ManualDriver{Frames: 1}).Drive(ctx, app); !errors.Is(err, context.Canceled) {
			t.Errorf("Drive with a context already done = %v, want context.Canceled", err)
		}
		if got := app.Time().Frame; got != 3 {
			t.Errorf("Drive ran a frame with a context already done")
		}
	})

	t.Run("returns the error of a frame", func(t *testing.T) {
		app := core.NewApp()
		if err := (core.ManualDriver{}).Drive(context.Background(), app); !errors.Is(err, core.ErrLifecycle) {
			t.Errorf("Drive on an app that never started = %v, want ErrLifecycle", err)
		}
		// Drive does not start the app, and it does not shut it down.
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		if err := (core.ManualDriver{Frames: 2}).Drive(context.Background(), app); err != nil {
			t.Fatalf("Drive: %v", err)
		}
		if err := app.Frame(0); err != nil {
			t.Errorf("Frame after Drive returned = %v: Drive must leave the app running", err)
		}
	})

	t.Run("two runs are the same run", func(t *testing.T) {
		// The headless form of the determinism evidence: no time comes from
		// anywhere but the driver.
		var traces [2][]frameCall
		for i := range traces {
			app, trace := tracedApp(t, core.FrameConfig{TickRate: 144})
			if err := (core.ManualDriver{Frames: 100, Delta: 7 * ms}).Drive(context.Background(), app); err != nil {
				t.Fatal(err)
			}
			if err := (core.ManualDriver{Frames: 100}).Drive(context.Background(), app); err != nil {
				t.Fatal(err)
			}
			traces[i] = *trace
		}
		if len(traces[0]) == 0 || !slices.Equal(traces[0], traces[1]) {
			t.Errorf("two identical runs differ (%d and %d calls)", len(traces[0]), len(traces[1]))
		}
	})
}

// A headless run: no window, no wall clock. The manual driver steps one
// tick per frame, so the output is the same on every run.
func ExampleManualDriver() {
	app := core.NewApp()
	err := app.AddSystem(core.FixedUpdate, core.System{
		Name: "sim.report",
		Run: func(c *core.SystemCtx) {
			tm := c.Time()
			fmt.Printf("tick %d at %.3f s\n", tm.Tick, tm.Seconds())
			if tm.Tick == 3 {
				c.Emit(hitEvent{})
			}
		},
		Emits: core.Types(core.T[hitEvent]()),
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	if err := app.SetFrameConfig(core.FrameConfig{TickRate: 50}); err != nil {
		fmt.Println(err)
		return
	}
	if err := app.Start(); err != nil {
		fmt.Println(err)
		return
	}
	defer func() {
		if err := app.Shutdown(); err != nil {
			fmt.Println(err)
		}
	}()

	driver := core.ManualDriver{Frames: 3}
	if err := driver.Drive(context.Background(), app); err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("queued for tick 4:", len(app.Events().Queued[hitEvent]()))
	// Output:
	// tick 1 at 0.020 s
	// tick 2 at 0.040 s
	// tick 3 at 0.060 s
	// queued for tick 4: 1
}

// A window-bound driver calls the two halves from its host's callbacks. This
// sketch stands in for the host with a loop; the time it passes is the
// host's measured frame time.
func ExampleApp_FrameUpdate() {
	app := core.NewApp()
	var ran []string
	record := func(c *core.SystemCtx) { ran = append(ran, fmt.Sprintf("%s (tick %d)", c.Stage(), c.Time().Tick)) }
	for _, st := range []core.Stage{core.FixedUpdate, core.Update, core.Render} {
		if err := app.AddSystem(st, core.System{Name: "log." + st.String(), Run: record}); err != nil {
			fmt.Println(err)
			return
		}
	}
	if err := app.Start(); err != nil {
		fmt.Println(err)
		return
	}

	onUpdate := func(dt time.Duration) error { return app.FrameUpdate(dt) } // the host's main thread
	onDraw := func() error { return app.FrameDraw() }                       // the host's render thread

	for _, dt := range []time.Duration{8 * time.Millisecond, 9 * time.Millisecond, 34 * time.Millisecond} {
		ran = ran[:0]
		if err := onUpdate(dt); err != nil {
			fmt.Println(err)
			return
		}
		if err := onDraw(); err != nil {
			fmt.Println(err)
			return
		}
		fmt.Println(strings.Join(ran, ", "))
	}
	// Output:
	// Update (tick 0), Render (tick 0)
	// FixedUpdate (tick 1), Update (tick 1), Render (tick 1)
	// FixedUpdate (tick 2), FixedUpdate (tick 3), Update (tick 3), Render (tick 3)
}
