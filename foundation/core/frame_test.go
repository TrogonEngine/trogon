package core_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// frameCall is one run of a system, with the clock reading it saw.
type frameCall struct {
	system string
	stage  core.Stage
	time   core.FrameTime
}

// String returns the system's name, followed by "@tick" for a FixedUpdate
// run.
func (c frameCall) String() string {
	if c.stage == core.FixedUpdate {
		return fmt.Sprintf("%s@%d", c.system, c.time.Tick)
	}
	return c.system
}

func callNames(trace []frameCall) []string {
	out := make([]string, len(trace))
	for i, c := range trace {
		out[i] = c.String()
	}
	return out
}

// tracedApp returns a started App with two systems in every stage,
// "<stage>.a" and "<stage>.b", registered out of order. Each appends its run
// to the returned trace.
func tracedApp(tb testing.TB, cfg core.FrameConfig) (*core.App, *[]frameCall) {
	tb.Helper()
	app := core.NewApp()
	if err := app.SetFrameConfig(cfg); err != nil {
		tb.Fatal(err)
	}
	trace := new([]frameCall)
	record := func(c *core.SystemCtx) {
		*trace = append(*trace, frameCall{system: c.System(), stage: c.Stage(), time: c.Time()})
	}
	for _, st := range slices.Backward(allStages) {
		for _, suffix := range []string{".b", ".a"} {
			if err := app.AddSystem(st, core.System{Name: strings.ToLower(st.String()) + suffix, Run: record}); err != nil {
				tb.Fatal(err)
			}
		}
	}
	if err := app.Start(); err != nil {
		tb.Fatalf("Start: %v", err)
	}
	return app, trace
}

// wantFrame is the specification of one frame: the names tracedApp's systems
// record, for a frame that runs ticks first..first+n-1.
func wantFrame(first uint64, n int) []string {
	out := []string{"preupdate.a", "preupdate.b"}
	for i := range n {
		tick := first + uint64(i)
		out = append(out, fmt.Sprintf("fixedupdate.a@%d", tick), fmt.Sprintf("fixedupdate.b@%d", tick))
	}
	return append(out,
		"update.a", "update.b",
		"postupdate.a", "postupdate.b",
		"render.a", "render.b",
		"postrender.a", "postrender.b",
	)
}

// TestFrameStageOrder is the exit evidence for the stage order: every frame
// runs PreUpdate, FixedUpdate once per tick, Update, PostUpdate, Render and
// PostRender, in that order, each stage in its canonical system order.
func TestFrameStageOrder(t *testing.T) {
	app, trace := tracedApp(t, core.FrameConfig{TickRate: 50})
	frames := []struct {
		dt    time.Duration
		first uint64 // first tick of the frame
		ticks int
		alpha float32
	}{
		{10 * ms, 1, 0, 0.5},
		{20 * ms, 1, 1, 0.5},
		{70 * ms, 2, 4, 0},
		{0, 6, 0, 0},
		{5 * time.Second, 6, 4, 0},
		{45 * ms, 10, 2, 0.25},
	}
	for i, f := range frames {
		*trace = (*trace)[:0]
		if err := app.Frame(f.dt); err != nil {
			t.Fatalf("frame %d: %v", i+1, err)
		}
		if got, want := callNames(*trace), wantFrame(f.first, f.ticks); !slices.Equal(got, want) {
			t.Errorf("frame %d (dt %v) ran\n\t%v\nwant\t%v", i+1, f.dt, got, want)
		}
		lastTick := f.first + uint64(f.ticks) - 1
		ticksSoFar := 0
		for _, c := range *trace {
			tm := c.time
			if tm.Frame != uint64(i+1) || tm.TickRate != 50 {
				t.Errorf("frame %d: %s saw frame %d at %d Hz", i+1, c, tm.Frame, tm.TickRate)
			}
			if want := min(f.dt, 80*ms); tm.Delta != want {
				t.Errorf("frame %d: %s saw delta %v, want %v", i+1, c, tm.Delta, want)
			}
			switch c.stage {
			case core.PreUpdate:
				if tm.Tick != f.first-1 || tm.Ticks != 0 {
					t.Errorf("frame %d: %s saw tick %d and %d ticks, want %d and 0", i+1, c, tm.Tick, tm.Ticks, f.first-1)
				}
			case core.FixedUpdate:
				if c.system == "fixedupdate.a" {
					ticksSoFar++
				}
				if tm.Ticks != ticksSoFar {
					t.Errorf("frame %d: %s saw %d ticks so far, want %d", i+1, c, tm.Ticks, ticksSoFar)
				}
			default:
				if tm.Tick != lastTick || tm.Ticks != f.ticks || tm.Alpha != f.alpha {
					t.Errorf("frame %d: %s saw tick %d, %d ticks, alpha %v; want %d, %d, %v",
						i+1, c, tm.Tick, tm.Ticks, tm.Alpha, lastTick, f.ticks, f.alpha)
				}
			}
		}
	}
}

// deltas returns n frame deltas drawn from seed: mostly near a 60 Hz frame,
// with zero-length frames, fast frames, slow frames and hitches mixed in.
func deltas(seed uint64, n int) []time.Duration {
	r := rand.New(rand.NewPCG(seed, 0x9e3779b97f4a7c15))
	out := make([]time.Duration, n)
	for i := range out {
		switch p := r.IntN(100); {
		case p < 5:
			out[i] = 0
		case p < 25:
			out[i] = time.Duration(r.Int64N(int64(5 * ms)))
		case p < 80:
			out[i] = 15*ms + time.Duration(r.Int64N(int64(4*ms)))
		case p < 95:
			out[i] = time.Duration(r.Int64N(int64(120 * ms)))
		default:
			out[i] = time.Duration(r.Int64N(int64(30 * time.Second)))
		}
	}
	return out
}

// frameSummary is what one frame did.
type frameSummary struct {
	tick  uint64 // tick counter after the frame
	ticks int
	alpha float32
}

// runFrames drives a fresh tracedApp through dts with frame and returns
// everything observable: the call trace, a summary per frame, and the
// clock's drop counters.
func runFrames(t *testing.T, dts []time.Duration, frame func(*core.App, time.Duration) error) ([]frameCall, []frameSummary, time.Duration) {
	t.Helper()
	app, trace := tracedApp(t, core.FrameConfig{})
	sums := make([]frameSummary, len(dts))
	for i, dt := range dts {
		if err := frame(app, dt); err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
		tm := app.Time()
		sums[i] = frameSummary{tick: tm.Tick, ticks: tm.Ticks, alpha: tm.Alpha}
	}
	return *trace, sums, app.Clock().Dropped()
}

func unitFrame(app *core.App, dt time.Duration) error { return app.Frame(dt) }

func splitFrame(app *core.App, dt time.Duration) error {
	if err := app.FrameUpdate(dt); err != nil {
		return err
	}
	return app.FrameDraw()
}

// TestFrameDeterminism is the exit evidence for determinism: the same
// sequence of deltas gives the same tick count per frame, the same sequence
// of system calls and the same alpha, run after run. Nothing in a frame
// reads a clock, so there is nothing else for a run to depend on.
func TestFrameDeterminism(t *testing.T) {
	const frames = 2000
	dts := deltas(1, frames)
	trace, sums, dropped := runFrames(t, dts, unitFrame)

	// The sequence must exercise what the test is about.
	var perFrame [core.DefaultMaxTicksPerFrame + 1]int
	for _, s := range sums {
		perFrame[s.ticks]++
	}
	for n, count := range perFrame {
		if count == 0 {
			t.Fatalf("no frame ran %d ticks; the delta sequence is too tame: %v", n, perFrame)
		}
	}
	if dropped == 0 {
		t.Fatal("no frame dropped time; the delta sequence is too tame")
	}

	for run := range 3 {
		trace2, sums2, dropped2 := runFrames(t, dts, unitFrame)
		if !slices.Equal(sums, sums2) {
			t.Fatalf("run %d: tick counts or alphas differ from the first run", run)
		}
		if !slices.Equal(trace, trace2) {
			t.Fatalf("run %d: the system call sequence differs from the first run", run)
		}
		if dropped != dropped2 {
			t.Fatalf("run %d: dropped %v, first run dropped %v", run, dropped2, dropped)
		}
	}

	// And the comparison can tell two runs apart.
	if _, other, _ := runFrames(t, deltas(2, frames), unitFrame); slices.Equal(sums, other) {
		t.Fatal("a different delta sequence gave the same frames")
	}
}

// TestFrameSplitMatchesUnit is the exit evidence for the split form: the
// update half followed by the draw half makes exactly the calls Frame makes,
// with the same clock readings, whether the halves run on one goroutine or
// on two that take turns (the windowing library's main and render threads).
func TestFrameSplitMatchesUnit(t *testing.T) {
	dts := deltas(7, 500)
	trace, sums, dropped := runFrames(t, dts, unitFrame)
	if len(trace) == 0 {
		t.Fatal("the unit form ran nothing")
	}

	t.Run("same goroutine", func(t *testing.T) {
		trace2, sums2, dropped2 := runFrames(t, dts, splitFrame)
		if !slices.Equal(trace, trace2) || !slices.Equal(sums, sums2) || dropped != dropped2 {
			t.Errorf("FrameUpdate + FrameDraw differs from Frame")
		}
	})

	t.Run("update and draw on two goroutines", func(t *testing.T) {
		// The draw goroutine draws when told and reports back; the update
		// side waits for it, as a host's main thread waits for its render
		// thread.
		var app *core.App
		draw := make(chan struct{})
		drawn := make(chan error)
		go func() {
			for range draw {
				drawn <- app.FrameDraw()
			}
		}()
		defer close(draw)
		trace2, sums2, dropped2 := runFrames(t, dts, func(a *core.App, dt time.Duration) error {
			app = a
			if err := a.FrameUpdate(dt); err != nil {
				return err
			}
			draw <- struct{}{}
			return <-drawn
		})
		if !slices.Equal(trace, trace2) || !slices.Equal(sums, sums2) || dropped != dropped2 {
			t.Errorf("halves on two goroutines differ from Frame")
		}
	})

	t.Run("the halves are independent", func(t *testing.T) {
		app, trace := tracedApp(t, core.FrameConfig{TickRate: 50})
		// A redraw before any update, three updates with no draw between
		// (a host that draws only when something changed), two draws.
		steps := []struct {
			draw bool
			dt   time.Duration
			want []string
		}{
			{draw: true, want: wantFrame(1, 0)[6:]},
			{dt: 20 * ms, want: wantFrame(1, 1)[:8]},
			{dt: 40 * ms, want: wantFrame(2, 2)[:10]},
			{dt: 0, want: wantFrame(4, 0)[:6]},
			{draw: true, want: wantFrame(1, 0)[6:]},
			{draw: true, want: wantFrame(1, 0)[6:]},
		}
		for i, s := range steps {
			*trace = (*trace)[:0]
			var err error
			if s.draw {
				err = app.FrameDraw()
			} else {
				err = app.FrameUpdate(s.dt)
			}
			if err != nil {
				t.Fatalf("step %d: %v", i, err)
			}
			if got := callNames(*trace); !slices.Equal(got, s.want) {
				t.Errorf("step %d ran %v, want %v", i, got, s.want)
			}
		}
		if got := app.Time(); got.Frame != 3 || got.Tick != 3 {
			t.Errorf("after three update halves: frame %d, tick %d; want 3 and 3 (a draw half is not a frame)", got.Frame, got.Tick)
		}
	})
}

// TestFrameEventsNextTick is the exit evidence for the per-tick event bus:
// the frame swaps it at the start of every tick, so an event emitted in tick
// T through a SystemCtx is read in tick T+1, by systems on both sides of the
// emitter, however the ticks fall into frames.
func TestFrameEventsNextTick(t *testing.T) {
	type seen struct {
		tick uint64
		hits []hitEvent
		sfx  []sfxEvent
	}
	var early, late []seen
	var view [][]hitEvent // per frame, what the Update stage read
	hit, sfx := core.T[hitEvent](), core.T[sfxEvent]()

	app := newApp(t, []reg{
		// Outside input arrives in PreUpdate, once per frame.
		in(core.PreUpdate, "host.input", emits(sfx), run(func(c *core.SystemCtx) {
			c.Emit(sfxEvent{clip: uint32(c.Time().Frame)})
		})),
		fixed("a.early", consumes(hit, sfx), run(func(c *core.SystemCtx) {
			early = append(early, seen{c.Time().Tick, slices.Clone(c.Events[hitEvent]()), slices.Clone(c.Events[sfxEvent]())})
		})),
		fixed("m.emit", emits(hit), run(func(c *core.SystemCtx) {
			tick := uint32(c.Time().Tick)
			if !c.Emit(hitEvent{a: tick, b: 0}) || !c.Emit(hitEvent{a: tick, b: 1}) {
				t.Error("Emit reported a drop")
			}
		})),
		fixed("z.late", consumes(hit), run(func(c *core.SystemCtx) {
			late = append(late, seen{tick: c.Time().Tick, hits: slices.Clone(c.Events[hitEvent]())})
		})),
		in(core.Update, "view.read", consumes(hit), run(func(c *core.SystemCtx) {
			view = append(view, slices.Clone(c.Events[hitEvent]()))
		})),
	})
	if err := app.SetFrameConfig(core.FrameConfig{TickRate: 50}); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	if got, want := app.SystemOrder(core.FixedUpdate), []string{"a.early", "m.emit", "z.late"}; !slices.Equal(got, want) {
		t.Fatalf("FixedUpdate order = %v, want %v", got, want)
	}

	// Ticks per frame: 0, 1, 3, 0, 3. Ticks 1..7 in all.
	for i, dt := range []time.Duration{10 * ms, 20 * ms, 60 * ms, 0, 50 * ms} {
		if err := app.Frame(dt); err != nil {
			t.Fatalf("frame %d: %v", i+1, err)
		}
	}

	hitsOf := func(tick uint64) []hitEvent {
		if tick == 0 {
			return nil
		}
		return []hitEvent{{a: uint32(tick), b: 0}, {a: uint32(tick), b: 1}}
	}
	if len(early) != 7 || len(late) != 7 {
		t.Fatalf("FixedUpdate ran %d and %d times, want 7", len(early), len(late))
	}
	for i := range 7 {
		tick := uint64(i + 1)
		for name, s := range map[string]seen{"a.early": early[i], "z.late": late[i]} {
			if s.tick != tick {
				t.Errorf("%s run %d was tick %d, want %d", name, i, s.tick, tick)
			}
			if want := hitsOf(tick - 1); !slices.Equal(s.hits, want) {
				t.Errorf("%s in tick %d read %v, want the events of tick %d: %v", name, tick, s.hits, tick-1, want)
			}
		}
	}

	// Events emitted between ticks reach the next tick that runs, and only
	// that one: frames 1 and 2 emitted before tick 1, frame 3 before tick
	// 2, frames 4 and 5 before tick 5.
	wantSfx := [][]sfxEvent{{{clip: 1}, {clip: 2}}, {{clip: 3}}, nil, nil, {{clip: 4}, {clip: 5}}, nil, nil}
	for i, s := range early {
		if !slices.Equal(s.sfx, wantSfx[i]) {
			t.Errorf("tick %d read input events %v, want %v", s.tick, s.sfx, wantSfx[i])
		}
	}

	// Outside FixedUpdate a reader sees what the frame's last tick saw: a
	// frame with no tick sees the same events again, and a frame with
	// several ticks sees only the last one's. This is why presentation code
	// that must not miss an event reads it in FixedUpdate.
	wantView := [][]hitEvent{nil, nil, hitsOf(3), hitsOf(3), hitsOf(6)}
	if len(view) != len(wantView) {
		t.Fatalf("Update ran %d times, want %d", len(view), len(wantView))
	}
	for i := range view {
		if !slices.Equal(view[i], wantView[i]) {
			t.Errorf("frame %d: the Update stage read %v, want %v", i+1, view[i], wantView[i])
		}
	}

	// The bus the systems used is the App's, and what tick 7 emitted is
	// still queued on it for tick 8: the part of the bus a save must keep.
	if got, want := app.Events().Queued[hitEvent](), hitsOf(7); !slices.Equal(got, want) {
		t.Errorf("queued after the last frame: %v, want %v", got, want)
	}
}

// probeFrame starts an App holding one system, "probe", in stage, with the
// given declaration and body, runs one frame of one tick, and returns what
// the frame panicked with, or nil.
func probeFrame(t *testing.T, checks bool, stage core.Stage, decl func(*core.System), body func(*core.SystemCtx)) (app *core.App, panicked any) {
	t.Helper()
	app = core.NewApp()
	if err := app.SetAccessChecks(checks); err != nil {
		t.Fatal(err)
	}
	sys := core.System{Name: "probe", Run: body}
	if decl != nil {
		decl(&sys)
	}
	if err := app.AddSystem(stage, sys); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { panicked = recover() }()
	if err := (core.ManualDriver{}).Step(app); err != nil {
		t.Fatalf("Step: %v", err)
	}
	return app, nil
}

// TestFrameUndeclaredEvent is the exit evidence for event access checks: in
// checked mode a system that emits an event type it did not list in Emits,
// or reads one it did not list in Consumes, panics with an *AccessError
// naming the system; and a system that keeps to its declaration does not.
func TestFrameUndeclaredEvent(t *testing.T) {
	hit, sfx := core.T[hitEvent](), core.T[sfxEvent]()
	emitHit := func(c *core.SystemCtx) { c.Emit(hitEvent{}) }
	readHit := func(c *core.SystemCtx) { _ = c.Events[hitEvent]() }
	both := func(c *core.SystemCtx) { emitHit(c); readHit(c) }

	tests := []struct {
		name      string
		stage     core.Stage
		decl      func(*core.System)
		body      func(*core.SystemCtx)
		wantWrite bool   // the refused access is an emit
		wantMsg   string // "" means no panic
	}{
		{name: "declared emit", stage: core.FixedUpdate, decl: emits(hit), body: emitHit},
		{name: "declared consume", stage: core.FixedUpdate, decl: consumes(hit), body: readHit},
		{name: "declared both", stage: core.FixedUpdate, decl: func(s *core.System) { emits(hit)(s); consumes(hit)(s) }, body: both},
		{name: "exclusive may do both", stage: core.FixedUpdate, decl: exclusive, body: both},
		{name: "time needs no declaration", stage: core.FixedUpdate, body: func(c *core.SystemCtx) { _ = c.Time() }},
		{
			name: "undeclared emit", stage: core.FixedUpdate, body: emitHit, wantWrite: true,
			wantMsg: `core: undeclared access: system "probe" (FixedUpdate) emits event core_test.hitEvent; declare it in Emits`,
		},
		{
			name: "undeclared consume", stage: core.FixedUpdate, body: readHit,
			wantMsg: `core: undeclared access: system "probe" (FixedUpdate) consumes event core_test.hitEvent; declare it in Consumes`,
		},
		{
			name: "consuming does not allow emitting", stage: core.FixedUpdate, decl: consumes(hit), body: emitHit, wantWrite: true,
			wantMsg: `core: undeclared access: system "probe" (FixedUpdate) emits event core_test.hitEvent; declare it in Emits`,
		},
		{
			name: "emitting does not allow consuming", stage: core.FixedUpdate, decl: emits(hit), body: readHit,
			wantMsg: `core: undeclared access: system "probe" (FixedUpdate) consumes event core_test.hitEvent; declare it in Consumes`,
		},
		{
			name: "another event type does not count", stage: core.Update, decl: func(s *core.System) { emits(sfx)(s); consumes(sfx)(s) }, body: emitHit, wantWrite: true,
			wantMsg: `core: undeclared access: system "probe" (Update) emits event core_test.hitEvent; declare it in Emits`,
		},
		{
			name: "a resource or component of the same type does not count", stage: core.PreUpdate,
			decl: func(s *core.System) { writes(hit)(s); writesRes(hit)(s) }, body: readHit,
			wantMsg: `core: undeclared access: system "probe" (PreUpdate) consumes event core_test.hitEvent; declare it in Consumes`,
		},
		{
			name: "the draw half is checked too", stage: core.Render, body: emitHit, wantWrite: true,
			wantMsg: `core: undeclared access: system "probe" (Render) emits event core_test.hitEvent; declare it in Emits`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app, got := probeFrame(t, true, tt.stage, tt.decl, tt.body)
			if tt.wantMsg == "" {
				if got != nil {
					t.Fatalf("panicked with %v, want no panic", got)
				}
				return
			}
			ae, ok := got.(*core.AccessError)
			if !ok {
				t.Fatalf("panicked with %T (%v), want *core.AccessError", got, got)
			}
			want := core.AccessError{System: "probe", Stage: tt.stage, Key: eventKey(hit), Write: tt.wantWrite}
			if *ae != want {
				t.Errorf("AccessError = %+v, want %+v", *ae, want)
			}
			if !errors.Is(ae, core.ErrUndeclaredAccess) {
				t.Errorf("errors.Is(%v, ErrUndeclaredAccess) = false", ae)
			}
			if ae.Error() != tt.wantMsg {
				t.Errorf("message:\n\t%s\nwant\t%s", ae.Error(), tt.wantMsg)
			}
			// The refused emit queued nothing, and the App is poisoned like
			// after any system panic.
			if n := len(app.Events().Queued[hitEvent]()); n != 0 {
				t.Errorf("%d events were queued by a refused emit", n)
			}
			if err := app.Frame(0); !errors.Is(err, core.ErrLifecycle) {
				t.Errorf("Frame after the panic = %v, want ErrLifecycle", err)
			}
		})
	}

	t.Run("checks off", func(t *testing.T) {
		var read []hitEvent
		app, got := probeFrame(t, false, core.FixedUpdate, nil, func(c *core.SystemCtx) {
			read = slices.Clone(c.Events[hitEvent]())
			c.Emit(hitEvent{a: uint32(c.Time().Tick)})
		})
		if got != nil {
			t.Fatalf("panicked with %v, want no panic with checks off", got)
		}
		if err := app.Frame(0); err != nil { // no tick: nothing is delivered yet
			t.Fatal(err)
		}
		if len(read) != 0 {
			t.Errorf("tick 1 read %v", read)
		}
		if err := (core.ManualDriver{}).Step(app); err != nil {
			t.Fatal(err)
		}
		if want := []hitEvent{{a: 1}}; !slices.Equal(read, want) {
			t.Errorf("tick 2 read %v, want %v: undeclared events still flow with checks off", read, want)
		}
	})
}

// eventFrameApp returns a started App that does in every stage what real
// systems will: emit and read events, read the clock, and touch resources,
// all through their contexts. The returned counter grows as systems read.
func eventFrameApp(tb testing.TB, checks bool) (*core.App, *tickClock) {
	tb.Helper()
	const hitsPerTick = 64
	app := core.NewApp()
	if err := app.SetAccessChecks(checks); err != nil {
		tb.Fatal(err)
	}
	if err := app.SetFrameConfig(core.FrameConfig{TickRate: 50}); err != nil {
		tb.Fatal(err)
	}
	sum := &tickClock{}
	app.SetResource(sum)
	// One input event is emitted per frame and a frame may run no tick, so
	// the queue is sized for a pause, the way a plugin would in Build.
	if _, err := app.Events().Register[sfxEvent](core.EventOptions{Reserve: 4096}); err != nil {
		tb.Fatal(err)
	}
	hit, sfx, res := core.T[hitEvent](), core.T[sfxEvent](), core.T[*tickClock]()
	add := func(stage core.Stage, s core.System) {
		tb.Helper()
		if err := app.AddSystem(stage, s); err != nil {
			tb.Fatal(err)
		}
	}
	add(core.PreUpdate, core.System{Name: "host.input", Emits: core.Types(sfx), Run: func(c *core.SystemCtx) {
		c.Emit(sfxEvent{clip: uint32(c.Time().Frame)})
	}})
	add(core.FixedUpdate, core.System{Name: "sim.hit", Emits: core.Types(hit), Run: func(c *core.SystemCtx) {
		tick := uint32(c.Time().Tick)
		for i := range uint32(hitsPerTick) {
			c.Emit(hitEvent{a: tick, b: i})
		}
	}})
	add(core.FixedUpdate, core.System{Name: "sim.react", Consumes: core.Types(hit, sfx), WritesRes: core.Types(res), Run: func(c *core.SystemCtx) {
		s := c.MustResource[*tickClock]()
		for _, h := range c.Events[hitEvent]() {
			s.tick += uint64(h.b)
		}
		s.tick += uint64(len(c.Events[sfxEvent]()))
	}})
	add(core.FixedUpdate, core.System{Name: "sim.world", Exclusive: true, After: []string{"sim.react"}, Run: func(c *core.SystemCtx) {
		c.Emit(sfxEvent{})
		c.MustResource[*tickClock]().tick += uint64(len(c.Events[hitEvent]()))
	}})
	add(core.Update, core.System{Name: "view.camera", Consumes: core.Types(hit), WritesRes: core.Types(res), Run: func(c *core.SystemCtx) {
		tm := c.Time()
		c.MustResource[*tickClock]().tick += uint64(len(c.Events[hitEvent]())) + uint64(tm.Ticks) + uint64(tm.Alpha)
	}})
	add(core.PostUpdate, core.System{Name: "view.extract", ReadsRes: core.Types(res), Run: func(c *core.SystemCtx) {
		_ = c.MustResource[*tickClock]().tick + uint64(c.Time().Delta)
	}})
	add(core.Render, core.System{Name: "draw.submit", ReadsRes: core.Types(res), Run: func(c *core.SystemCtx) {
		_ = c.HasResource[*tickClock]()
	}})
	add(core.PostRender, core.System{Name: "draw.metrics", Emits: core.Types(sfx), Run: func(c *core.SystemCtx) {
		_ = c.Time().Frame
	}})
	if err := app.Start(); err != nil {
		tb.Fatalf("Start: %v", err)
	}
	// Warm up: both buffers of every queue grow to a full tick's events.
	for range 4 {
		if err := app.Frame(80 * ms); err != nil {
			tb.Fatal(err)
		}
	}
	return app, sum
}

// TestFrameZeroAllocs is the allocation gate for the frame: a warmed-up
// frame with systems in every stage that emit and read events allocates
// nothing, with access checks off (the release path) and on, in the unit
// form, the split form and through the manual driver.
func TestFrameZeroAllocs(t *testing.T) {
	forms := []struct {
		name  string
		frame func(*core.App) error
		ticks int // per frame
	}{
		{"Frame, two ticks", func(a *core.App) error { return a.Frame(40 * ms) }, 2},
		{"Frame, no tick", func(a *core.App) error { return a.Frame(0) }, 0},
		{"Frame, hitch", func(a *core.App) error { return a.Frame(time.Minute) }, 4},
		{"FrameUpdate and FrameDraw", func(a *core.App) error {
			if err := a.FrameUpdate(20 * ms); err != nil {
				return err
			}
			return a.FrameDraw()
		}, 1},
		{"ManualDriver exact step", func(a *core.App) error { return core.ManualDriver{}.Step(a) }, 1},
		{"ManualDriver fixed delta", func(a *core.App) error { return core.ManualDriver{Delta: 60 * ms}.Step(a) }, 3},
	}
	for _, checks := range []bool{false, true} {
		for _, form := range forms {
			t.Run(fmt.Sprintf("checks=%v/%s", checks, form.name), func(t *testing.T) {
				app, sum := eventFrameApp(t, checks)
				tick, read := app.Clock().Tick(), sum.tick
				const runs = 200
				allocs := testing.AllocsPerRun(runs, func() {
					if err := form.frame(app); err != nil {
						panic(err)
					}
				})
				if allocs != 0 {
					t.Errorf("a frame allocates %v times, want 0", allocs)
				}
				// AllocsPerRun calls the function once more to warm up.
				if got, want := app.Clock().Tick()-tick, uint64((runs+1)*form.ticks); got != want {
					t.Errorf("the frames ran %d ticks, want %d", got, want)
				}
				if form.ticks > 0 && sum.tick == read {
					t.Error("the systems read nothing")
				}
				if n := app.Events().Dropped(); n != 0 {
					t.Errorf("%d events were dropped", n)
				}
			})
		}
	}
}

func BenchmarkFrame(b *testing.B) {
	for _, checks := range []bool{false, true} {
		b.Run(fmt.Sprintf("checks=%v", checks), func(b *testing.B) {
			app, _ := eventFrameApp(b, checks)
			b.ReportAllocs()
			for b.Loop() {
				if err := app.Frame(20 * ms); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// TestFrameLifecycle covers when a frame half is refused.
func TestFrameLifecycle(t *testing.T) {
	halves := []struct {
		name string
		call func(*core.App) error
	}{
		{"Frame", func(a *core.App) error { return a.Frame(20 * ms) }},
		{"FrameUpdate", func(a *core.App) error { return a.FrameUpdate(20 * ms) }},
		{"FrameDraw", func(a *core.App) error { return a.FrameDraw() }},
		{"ManualDriver.Step", func(a *core.App) error { return core.ManualDriver{}.Step(a) }},
	}

	t.Run("a frame needs a running app", func(t *testing.T) {
		ran := 0
		count := run(func(*core.SystemCtx) { ran++ })
		app := newApp(t, []reg{fixed("sim", count), in(core.Update, "view", count), in(core.Render, "draw", count)})
		for _, h := range halves {
			if err := h.call(app); !errors.Is(err, core.ErrLifecycle) {
				t.Errorf("%s before Start = %v, want ErrLifecycle", h.name, err)
			}
		}
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		// The refused exact step left no tick request behind.
		if err := app.Frame(0); err != nil {
			t.Fatal(err)
		}
		if got := app.Time(); got.Tick != 0 || got.Frame != 1 || ran != 2 {
			t.Errorf("first frame after refused calls: tick %d, frame %d, %d system runs; want 0, 1, 2", got.Tick, got.Frame, ran)
		}
		if err := app.Shutdown(); err != nil {
			t.Fatal(err)
		}
		for _, h := range halves {
			if err := h.call(app); !errors.Is(err, core.ErrLifecycle) {
				t.Errorf("%s after Shutdown = %v, want ErrLifecycle", h.name, err)
			}
		}
		if got := app.Time(); got.Tick != 0 || got.Frame != 1 || ran != 2 {
			t.Errorf("a refused frame ran something: tick %d, frame %d, %d system runs", got.Tick, got.Frame, ran)
		}
	})

	t.Run("frames do not run during Init", func(t *testing.T) {
		var initErr error
		p := &fake{id: "p", onInit: func(app *core.App) error {
			initErr = app.Frame(20 * ms)
			return nil
		}}
		app := core.NewApp(p)
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(initErr, core.ErrLifecycle) {
			t.Errorf("Frame in Init = %v, want ErrLifecycle", initErr)
		}
		if err := app.Frame(20 * ms); err != nil {
			t.Errorf("Frame after Start = %v", err)
		}
	})

	t.Run("a frame half is not re-entrant", func(t *testing.T) {
		for _, stage := range []core.Stage{core.PreUpdate, core.FixedUpdate, core.PostUpdate, core.Render} {
			var app *core.App
			var inner []error
			app = start(t, []reg{in(stage, "outer", run(func(*core.SystemCtx) {
				for _, h := range halves {
					inner = append(inner, h.call(app))
				}
			}))})
			if err := app.Frame(20 * ms); err != nil {
				t.Fatalf("%s: Frame: %v", stage, err)
			}
			if len(inner) != len(halves) {
				t.Fatalf("%s: the system made %d calls, want %d", stage, len(inner), len(halves))
			}
			for i, err := range inner {
				if !errors.Is(err, core.ErrLifecycle) {
					t.Errorf("%s from a %s system = %v, want ErrLifecycle", halves[i].name, stage, err)
				}
			}
			// The refused calls changed nothing: one frame ran, and the
			// next one runs.
			if got := app.Time(); got.Frame != 1 || got.Tick != 1 {
				t.Errorf("%s: after the frame: frame %d, tick %d; want 1 and 1", stage, got.Frame, got.Tick)
			}
			if err := app.Frame(20 * ms); err != nil {
				t.Errorf("%s: the next Frame = %v", stage, err)
			}
		}
	})

	t.Run("two goroutines cannot run halves at once", func(t *testing.T) {
		entered, release := make(chan struct{}), make(chan struct{})
		app := start(t, []reg{in(core.Update, "slow", run(func(*core.SystemCtx) {
			close(entered)
			<-release
		}))})
		done := make(chan error)
		go func() { done <- app.FrameUpdate(20 * ms) }()
		<-entered
		for _, h := range halves {
			if err := h.call(app); !errors.Is(err, core.ErrLifecycle) {
				t.Errorf("%s while another goroutine is in FrameUpdate = %v, want ErrLifecycle", h.name, err)
			}
		}
		close(release)
		if err := <-done; err != nil {
			t.Errorf("the running FrameUpdate = %v", err)
		}
		if err := app.FrameDraw(); err != nil {
			t.Errorf("FrameDraw once the update half returned = %v", err)
		}
	})

	t.Run("a panicking system poisons the frame", func(t *testing.T) {
		for _, stage := range []core.Stage{core.FixedUpdate, core.Render} {
			var log []string
			app := start(t, []reg{
				in(core.PreUpdate, "first", run(func(*core.SystemCtx) { log = append(log, "first") })),
				in(stage, "bad", run(func(*core.SystemCtx) { panic("boom") })),
				in(core.PostRender, "last", run(func(*core.SystemCtx) { log = append(log, "last") })),
			})
			got := func() (v any) {
				defer func() { v = recover() }()
				_ = app.Frame(20 * ms)
				return nil
			}()
			if got != "boom" {
				t.Fatalf("%s: recovered %v, want the system's own panic value", stage, got)
			}
			for _, h := range halves {
				if err := h.call(app); !errors.Is(err, core.ErrLifecycle) {
					t.Errorf("%s after a panic in %s = %v, want ErrLifecycle", h.name, stage, err)
				}
			}
			if want := []string{"first"}; !slices.Equal(log, want) {
				t.Errorf("%s: ran %v, want %v (nothing runs after the panic)", stage, log, want)
			}
			if err := app.Shutdown(); err != nil {
				t.Errorf("Shutdown of a poisoned app = %v, want nil", err)
			}
		}
	})

	t.Run("an app shut down mid-frame stops the frame", func(t *testing.T) {
		var app *core.App
		var log []string
		app = start(t, []reg{
			in(core.PreUpdate, "quit", run(func(*core.SystemCtx) {
				log = append(log, "quit")
				if err := app.Shutdown(); err != nil {
					t.Errorf("Shutdown: %v", err)
				}
			})),
			in(core.Update, "view", run(func(*core.SystemCtx) { log = append(log, "view") })),
		})
		if err := app.Frame(20 * ms); !errors.Is(err, core.ErrLifecycle) {
			t.Errorf("Frame = %v, want ErrLifecycle", err)
		}
		if want := []string{"quit"}; !slices.Equal(log, want) {
			t.Errorf("ran %v, want %v", log, want)
		}
	})
}

// TestAppStates covers the application states as far as the frame loop owns
// them: which states simulate, which draw, and what a transition does to
// the clock.
func TestAppStates(t *testing.T) {
	type counts struct{ pre, fixed, update, post, render, postRender int }
	stateApp := func(t *testing.T, cfg core.FrameConfig) (*core.App, *counts) {
		t.Helper()
		n := new(counts)
		app := newApp(t, []reg{
			in(core.PreUpdate, "pre", run(func(*core.SystemCtx) { n.pre++ })),
			fixed("fixed", run(func(*core.SystemCtx) { n.fixed++ })),
			in(core.Update, "update", run(func(*core.SystemCtx) { n.update++ })),
			in(core.PostUpdate, "post", run(func(*core.SystemCtx) { n.post++ })),
			in(core.Render, "render", run(func(*core.SystemCtx) { n.render++ })),
			in(core.PostRender, "postrender", run(func(*core.SystemCtx) { n.postRender++ })),
		})
		if cfg.TickRate == 0 {
			cfg.TickRate = 50
		}
		if err := app.SetFrameConfig(cfg); err != nil {
			t.Fatal(err)
		}
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		return app, n
	}

	t.Run("which states simulate and draw", func(t *testing.T) {
		tests := []struct {
			state     core.AppState
			cfg       core.FrameConfig
			simulates bool
			draws     bool
		}{
			{core.AppActive, core.FrameConfig{}, true, true},
			{core.AppActive, core.FrameConfig{PauseUnfocused: true, PauseOccluded: true}, true, true},
			{core.AppUnfocused, core.FrameConfig{}, true, true},
			{core.AppUnfocused, core.FrameConfig{PauseOccluded: true}, true, true},
			{core.AppUnfocused, core.FrameConfig{PauseUnfocused: true}, false, true},
			{core.AppOccluded, core.FrameConfig{}, true, false},
			{core.AppOccluded, core.FrameConfig{PauseUnfocused: true}, true, false},
			{core.AppOccluded, core.FrameConfig{PauseOccluded: true}, false, false},
			{core.AppSuspended, core.FrameConfig{}, false, false},
		}
		for _, tt := range tests {
			t.Run(fmt.Sprintf("%s %+v", tt.state, tt.cfg), func(t *testing.T) {
				app, n := stateApp(t, tt.cfg)
				if err := app.SetAppState(tt.state); err != nil {
					t.Fatal(err)
				}
				if app.AppState() != tt.state || app.Rendering() != tt.draws {
					t.Errorf("AppState() = %s, Rendering() = %v; want %s, %v", app.AppState(), app.Rendering(), tt.state, tt.draws)
				}
				const frames = 5
				for range frames {
					if err := app.Frame(20 * ms); err != nil {
						t.Fatal(err)
					}
				}
				want := counts{pre: frames, update: frames, post: frames}
				if tt.simulates {
					want.fixed = frames
				}
				if tt.draws {
					want.render, want.postRender = frames, frames
				}
				if *n != want {
					t.Errorf("stage runs = %+v, want %+v", *n, want)
				}
				if app.Clock().Paused() {
					t.Error("holding the simulation for the app state set the clock's own pause")
				}
				if got := app.Clock().Dropped(); got != 0 {
					t.Errorf("dropped %v", got)
				}

				// A held simulation still runs requested ticks, so an agent
				// can step a minimized editor.
				app.Clock().RequestTicks(2)
				before := n.fixed
				if err := app.Frame(0); err != nil {
					t.Fatal(err)
				}
				if got := n.fixed - before; got != 2 {
					t.Errorf("ran %d requested ticks, want 2", got)
				}

				// A draw half the host calls anyway does nothing while
				// rendering is stopped.
				before = n.render
				if err := app.FrameDraw(); err != nil {
					t.Fatal(err)
				}
				if got := n.render - before; (got == 1) != tt.draws {
					t.Errorf("FrameDraw ran Render %d times; draws = %v", got, tt.draws)
				}
			})
		}
	})

	t.Run("a transition resets the accumulator and clamps the next delta", func(t *testing.T) {
		app, n := stateApp(t, core.FrameConfig{})
		c := app.Clock()
		frame := func(dt time.Duration, wantTicks int, wantAcc int64, wantDelta time.Duration) {
			t.Helper()
			before := n.fixed
			if err := app.Frame(dt); err != nil {
				t.Fatal(err)
			}
			if got := n.fixed - before; got != wantTicks {
				t.Errorf("ran %d ticks, want %d", got, wantTicks)
			}
			if got := c.AccumulatorForTest(); got != wantAcc {
				t.Errorf("accumulator = %d, want %d", got, wantAcc)
			}
			if got := app.Time().Delta; got != wantDelta {
				t.Errorf("Delta = %v, want %v", got, wantDelta)
			}
		}
		const unit = core.TickUnit
		frame(10*ms, 0, unit/2, 10*ms)

		// Alt-tab away: the half tick that was banked is discarded, and the
		// long frame that follows is one tick, not a burst of four.
		if err := app.SetAppState(core.AppUnfocused); err != nil {
			t.Fatal(err)
		}
		if got := c.AccumulatorForTest(); got != 0 {
			t.Errorf("accumulator = %d after a transition, want 0", got)
		}
		frame(time.Second, 1, 0, 20*ms)
		if c.Dropped() != 980*ms || c.Drops() != 1 {
			t.Errorf("dropped %v in %d frames, want 980ms in 1", c.Dropped(), c.Drops())
		}
		// Only that one frame: the next long frame gets the usual budget.
		frame(time.Second, 4, 0, 80*ms)
		frame(30*ms, 1, unit/2, 30*ms)

		// Reporting the same state again is not a transition.
		if err := app.SetAppState(core.AppUnfocused); err != nil {
			t.Fatal(err)
		}
		frame(50*ms, 3, 0, 50*ms)

		// Sleep and resume. While suspended nothing accumulates or drops.
		frame(10*ms, 0, unit/2, 10*ms)
		dropped := c.Dropped()
		if err := app.SetAppState(core.AppSuspended); err != nil {
			t.Fatal(err)
		}
		frame(time.Hour, 0, 0, 20*ms)
		frame(time.Hour, 0, 0, 80*ms)
		if c.Dropped() != dropped {
			t.Errorf("a suspended app dropped %v: held time is not catch-up", c.Dropped()-dropped)
		}
		if err := app.SetAppState(core.AppActive); err != nil {
			t.Fatal(err)
		}
		frame(8*time.Hour, 1, 0, 20*ms)
		if got, want := c.Dropped()-dropped, 8*time.Hour-20*ms; got != want {
			t.Errorf("resuming dropped %v, want %v", got, want)
		}
		frame(20*ms, 1, 0, 20*ms)

		// A short first frame after a transition is not stretched.
		if err := app.SetAppState(core.AppOccluded); err != nil {
			t.Fatal(err)
		}
		frame(5*ms, 0, unit/4, 5*ms)
	})

	t.Run("a transition reported in PreUpdate applies to that frame", func(t *testing.T) {
		var app *core.App
		ticks := 0
		resumeAt := uint64(2)
		app = newApp(t, []reg{
			in(core.PreUpdate, "host.events", run(func(c *core.SystemCtx) {
				if c.Time().Frame == resumeAt {
					if err := app.SetAppState(core.AppActive); err != nil {
						t.Error(err)
					}
				}
			})),
			fixed("sim", run(func(*core.SystemCtx) { ticks++ })),
		})
		if err := app.SetFrameConfig(core.FrameConfig{TickRate: 50}); err != nil {
			t.Fatal(err)
		}
		if err := app.SetAppState(core.AppSuspended); err != nil { // before Start: a window that opens hidden
			t.Fatal(err)
		}
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		if err := app.Frame(20 * ms); err != nil {
			t.Fatal(err)
		}
		if ticks != 0 {
			t.Fatalf("a suspended app ran %d ticks", ticks)
		}
		// The host wakes after a long sleep; the window plugin learns of it
		// while draining events in this very frame's PreUpdate.
		if err := app.Frame(10 * time.Hour); err != nil {
			t.Fatal(err)
		}
		if ticks != 1 || app.Time().Delta != 20*ms {
			t.Errorf("the frame that resumed ran %d ticks with delta %v, want 1 tick and 20ms", ticks, app.Time().Delta)
		}
	})

	t.Run("unknown states are refused", func(t *testing.T) {
		app, _ := stateApp(t, core.FrameConfig{})
		for _, s := range []core.AppState{4, 200} {
			if err := app.SetAppState(s); !errors.Is(err, core.ErrFrameConfig) {
				t.Errorf("SetAppState(%s) = %v, want ErrFrameConfig", s, err)
			}
		}
		if app.AppState() != core.AppActive {
			t.Errorf("AppState() = %s after refused calls", app.AppState())
		}
	})

	t.Run("String", func(t *testing.T) {
		want := []string{"AppActive", "AppUnfocused", "AppOccluded", "AppSuspended", "AppState(4)"}
		for i, w := range want {
			if got := core.AppState(i).String(); got != w {
				t.Errorf("AppState(%d).String() = %q, want %q", i, got, w)
			}
		}
	})
}

// TestFrameSafePoint covers the hook the app.Do queue will use: functions
// registered at the safe point run at the start of every update half, before
// the PreUpdate systems, and never in the draw half.
func TestFrameSafePoint(t *testing.T) {
	var app *core.App
	var log []string
	var inner error
	app = start(t, []reg{
		in(core.PreUpdate, "pre", run(func(*core.SystemCtx) { log = append(log, "pre") })),
		fixed("fixed", run(func(*core.SystemCtx) { log = append(log, "fixed") })),
		in(core.Render, "render", run(func(*core.SystemCtx) { log = append(log, "render") })),
	})
	app.AddSafePointForTest(func() {
		log = append(log, "safe.1")
		// What a queued request can do here applies to this frame.
		if app.Time().Frame == 2 {
			app.Clock().RequestTicks(1)
		}
	})
	app.AddSafePointForTest(func() {
		log = append(log, "safe.2")
		inner = app.Frame(0)
	})

	if err := app.Frame(0); err != nil {
		t.Fatal(err)
	}
	if want := []string{"safe.1", "safe.2", "pre", "render"}; !slices.Equal(log, want) {
		t.Errorf("frame 1 ran %v, want %v", log, want)
	}
	if !errors.Is(inner, core.ErrLifecycle) {
		t.Errorf("Frame from a safe-point function = %v, want ErrLifecycle", inner)
	}

	log = log[:0]
	if err := app.FrameUpdate(0); err != nil {
		t.Fatal(err)
	}
	if want := []string{"safe.1", "safe.2", "pre", "fixed"}; !slices.Equal(log, want) {
		t.Errorf("frame 2 ran %v, want %v", log, want)
	}

	log = log[:0]
	if err := app.FrameDraw(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"render"}; !slices.Equal(log, want) {
		t.Errorf("the draw half ran %v, want %v", log, want)
	}

	// Paused and suspended, the safe point still runs: requests from
	// outside are served whatever the simulation is doing.
	app.Clock().SetPaused(true)
	if err := app.SetAppState(core.AppSuspended); err != nil {
		t.Fatal(err)
	}
	log = log[:0]
	if err := app.Frame(20 * ms); err != nil {
		t.Fatal(err)
	}
	if want := []string{"safe.1", "safe.2", "pre"}; !slices.Equal(log, want) {
		t.Errorf("a paused, suspended frame ran %v, want %v", log, want)
	}
}

func TestTickObserverCoversCatchUp(t *testing.T) {
	a := core.NewApp()
	if err := a.SetFrameConfig(core.FrameConfig{TickRate: 50}); err != nil {
		t.Fatal(err)
	}
	var seen []uint64
	if err := a.SetTickObserver(func(dt time.Duration) {
		if dt < 0 {
			t.Fatal("negative tick time")
		}
		seen = append(seen, a.Time().Tick)
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown()
	if err := a.SetTickObserver(nil); !errors.Is(err, core.ErrLifecycle) {
		t.Fatal(err)
	}
	for _, dt := range []time.Duration{0, 60 * time.Millisecond, 5 * time.Millisecond} {
		if err := a.Frame(dt); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(seen, []uint64{1, 2, 3}) {
		t.Fatal(seen)
	}
}

func TestTickDriver(t *testing.T) {
	var ran []uint64
	app := core.NewApp()
	if err := app.AddSystem(core.FixedUpdate, core.System{Name: "count", Run: func(ctx *core.SystemCtx) { ran = append(ran, ctx.Time().Tick) }}); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	}()
	fail := errors.New("no more")
	var dues []int
	if err := app.SetTickDriver(func(due int, ticks core.Ticks) error {
		if err := app.SetTickDriver(nil); !errors.Is(err, core.ErrLifecycle) {
			t.Error("changed during a frame:", err)
		}
		switch dues = append(dues, due); len(dues) {
		case 2:
			return nil // waits
		case 3: // simulates the last two again, and goes on
			ticks.Rewind(1)
			return ticks.Run(3)
		case 4:
			return fail
		}
		return ticks.Run(due + 2)
	}); err != nil {
		t.Fatal(err)
	}
	for i := range 4 {
		err := app.Frame(time.Second/60 + time.Millisecond)
		if i < 3 && err != nil || i == 3 && !errors.Is(err, fail) {
			t.Fatal(i, err)
		}
	}
	if !slices.Equal(ran, []uint64{1, 2, 3, 2, 3, 4}) || !slices.Equal(dues, []int{1, 1, 1, 1}) {
		t.Errorf("ran %v, due %v", ran, dues)
	}
	if a := app.Clock().Alpha(); a < .2 || a > .3 {
		t.Errorf("alpha %v: the time of the frames was lost", a)
	}
	if err := app.SetTickDriver(nil); err != nil {
		t.Fatal(err)
	}
	if err := app.Frame(time.Second / 60); err != nil || ran[len(ran)-1] != 5 {
		t.Error(err, ran)
	}
}
