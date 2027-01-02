package diagnostics

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
)

func TestLossUsesPreviousFrame(t *testing.T) {
	const ms = time.Millisecond
	var now time.Duration
	cfg := quietConfig(t)
	cfg.RingFrames = 3
	cfg.FrameBudget = 16 * ms
	d := NewPlugin(cfg)
	d.now = func() time.Duration { return now }
	step := core.System{Name: "test.step", Run: func(c *core.SystemCtx) {
		now += 2 * ms
	}}
	app := start(t, d, &systemsPlugin{systems: map[core.Stage][]core.System{core.Update: {step}}})
	advance := func(dt time.Duration, pacing perf.WindowTiming) {
		t.Helper()
		d.RecordPacing(pacing)
		if err := app.FrameUpdate(dt); err != nil {
			t.Fatal(err)
		}
	}
	advance(0, perf.WindowTiming{})
	now += 98 * ms
	w := perf.WindowTiming{Elapsed: 100 * ms, AfterDraw: 95 * ms}
	advance(100*ms, w)
	advance(2*ms, perf.WindowTiming{})
	got := d.Stats().Diagnosis
	loss := got.LargestDrop
	if got.Status != "dropped_time" || got.OverBudget != 0 || got.DropFrames != 1 ||
		loss.Frame != 2 || loss.Previous != 1 || loss.Work != 2*ms || loss.Outside != 98*ms ||
		loss.Signal != "after_draw" || loss.Stage != "Update" || loss.StageTime != 2*ms ||
		loss.Window != w || loss.Input != 100*ms || loss.Input-loss.Accepted != got.Dropped ||
		loss.Lost != got.Dropped || loss.Scale != 1 || loss.Ticks != loss.Limit || loss.Limit != core.DefaultMaxTicksPerFrame {
		t.Fatal(got)
	}
	var decoded perf.Diagnosis
	raw, err := json.Marshal(got)
	if err != nil || json.Unmarshal(raw, &decoded) != nil || decoded != got {
		t.Fatal("lost frame timing during JSON round trip", err, string(raw))
	}
	if n := testing.AllocsPerRun(50, func() { _ = d.Stats() }); n != 0 {
		t.Fatalf("Stats allocated %v times while reporting a loss", n)
	}
	advance(2*ms, perf.WindowTiming{})
	advance(2*ms, perf.WindowTiming{})
	if l := d.Stats().Diagnosis.LargestDrop; l.Frame != 2 || l.Previous != 0 || l.Window.Elapsed != 0 || l.Signal != "clock_input" {
		t.Fatal("paired with an evicted frame", l)
	}
	advance(2*ms, perf.WindowTiming{})
	if s := d.Stats().Diagnosis; s.Status != "ok" || s.LargestDrop != (perf.Drop{}) {
		t.Fatal("stale loss after eviction", s)
	}
}

func TestClockTransitionsAndSpeed(t *testing.T) {
	d := NewPlugin(quietConfig(t))
	var app *core.App
	update := core.System{Name: "test.restore-speed", Run: func(*core.SystemCtx) {
		if err := app.Clock().SetTimeScale(1); err != nil {
			t.Fatal(err)
		}
	}}
	app = start(t, d, &systemsPlugin{systems: map[core.Stage][]core.System{core.Update: {update}}})
	advance := func(dt time.Duration) {
		t.Helper()
		if err := app.FrameUpdate(dt); err != nil {
			t.Fatal(err)
		}
	}
	advance(0)
	if err := app.SetAppState(core.AppUnfocused); err != nil {
		t.Fatal(err)
	}
	advance(100 * time.Millisecond)
	advance(time.Millisecond)
	if s := d.Stats(); s.Last.Dropped == 0 || !s.Last.DropInput.Transition || s.Diagnosis.Dropped != 0 || s.Diagnosis.Status != "ok" {
		t.Fatal("transition clamp should only affect lifetime totals", s.Last, s.Diagnosis)
	}
	if err := app.Clock().SetTimeScale(8); err != nil {
		t.Fatal(err)
	}
	advance(16 * time.Millisecond)
	advance(time.Millisecond)
	if s := d.Stats().Diagnosis; s.DropFrames != 1 || s.LargestDrop.Scale != 8 || s.LargestDrop.Signal != "time_scale" {
		t.Fatal("used the speed after Update", s)
	}
}

func TestLossEvidenceAndPriority(t *testing.T) {
	const ms = time.Millisecond
	for _, test := range []struct {
		signal                         string
		work, afterDraw, limiter, idle time.Duration
	}{
		{"frame_work", 90 * ms, 0, 0, 0},
		{"outside_work", 3 * ms, 0, 0, 0},
		{"after_draw", 3 * ms, 85 * ms, 0, 0},
		{"fps_limit", 3 * ms, 0, 90 * ms, 0},
		{"idle", 3 * ms, 0, 0, 90 * ms},
	} {
		t.Run(test.signal, func(t *testing.T) {
			const budget = 15 * ms
			var a analysis
			a.add(&perf.FrameStats{Frame: 5, Update: 200 * ms, Dropped: 10 * ms}, budget)
			w := perf.WindowTiming{Elapsed: 100 * ms, AfterDraw: test.afterDraw, Limiter: test.limiter, Idle: test.idle}
			a.add(&perf.FrameStats{Frame: 4, Dropped: 33 * ms, DropInput: perf.DropInput{Window: w}}, budget)
			f := perf.FrameStats{Frame: 3, Period: 100 * ms, Draw: test.work}
			f.Stages[core.Render] = test.work
			a.add(&f, budget)
			a.add(&perf.FrameStats{Frame: 2, Dropped: 33 * ms}, budget)
			got := a.finish("launch", budget, 0, gfx.MemoryStats{})
			if got.DropFrames != 3 || got.Dropped != 76*ms || got.WorstFrame != 5 || got.LargestDrop.Frame != 4 || got.LargestDrop.Stage != "Render" || got.LargestDrop.Signal != test.signal || got.Next == "" {
				t.Fatal(got)
			}
			if s := a.finish("launch", budget, 0, gfx.MemoryStats{Budget: 1, Total: 2}); s.Status != "vram_budget" || s.LargestDrop != got.LargestDrop {
				t.Fatal("memory warning hid timing evidence", s)
			}
		})
	}
}

func TestRecurringWaitSurvivesOneLargerSpike(t *testing.T) {
	const ms = time.Millisecond
	const budget = 100 * ms
	var a analysis
	for n := uint64(4); n > 0; n-- {
		f := perf.FrameStats{Frame: n, Period: budget, Update: ms}
		if n > 1 {
			f.Dropped = 33 * ms
			f.DropInput.Window = perf.WindowTiming{Elapsed: budget, Limiter: 90 * ms}
		}
		if n == 2 {
			f.DropInput.Window = perf.WindowTiming{Elapsed: 200 * ms}
			f.Dropped = 133 * ms
		}
		if n == 1 {
			f.Period, f.Draw = 200*ms, 180*ms
		}
		a.add(&f, budget)
	}
	s := a.finish("menu", budget, 0, gfx.MemoryStats{})
	if s.LargestDrop.Signal != "frame_work" || s.DropSignal != "fps_limit" || s.SignalFrames != 2 || s.DropFrames != 3 || s.Next != "Compare the FPS cap with the simulation tick rate and catch-up limit." {
		t.Fatal(s)
	}
}

func TestLossSkipsHiddenAndMissingPredecessors(t *testing.T) {
	for _, prior := range []perf.FrameStats{{Frame: 8, Settling: true}, {Frame: 8, State: core.AppOccluded}, {Frame: 7}} {
		var a analysis
		a.add(&perf.FrameStats{Frame: 9, Dropped: time.Millisecond}, time.Millisecond)
		prior.Period = time.Second
		a.add(&prior, time.Millisecond)
		if got := a.finish("", time.Millisecond, 0, gfx.MemoryStats{}); got.LargestDrop.Previous != 0 || got.LargestDrop.Signal != "clock_input" {
			t.Fatal(got)
		}
	}
}

func TestDiagnosisWorkAndSceneBoundaries(t *testing.T) {
	var now time.Duration
	system := core.System{Name: "test.step", Run: func(c *core.SystemCtx) {
		if c.Time().Frame <= 3 {
			now += 22 * time.Millisecond
		}
	}}
	cfg := quietConfig(t)
	cfg.FrameBudget = 15 * time.Millisecond
	cfg.RingFrames = 30
	d := NewPlugin(cfg)
	d.now = func() time.Duration { return now }
	app := start(t, d, &systemsPlugin{systems: map[core.Stage][]core.System{core.FixedUpdate: {system}}})
	driver := core.ManualDriver{}
	step := func() {
		t.Helper()
		now += time.Second // an idle host is not a slow simulation
		if err := driver.Step(app); err != nil {
			t.Fatal(err)
		}
	}
	d.BeginScene("garden")
	for range 31 {
		step()
	}
	got := d.Stats().Diagnosis
	if got.Status != "recurring" || got.Scene != "garden" || got.OverBudget != 3 || got.FixedOverBudget != 3 || got.Frames != 30 || got.WorstStage != "FixedUpdate" || got.StageTime != 22*time.Millisecond || got.Next == "" {
		t.Fatalf("unexpected diagnosis: %+v", got)
	}
	step()
	if next := d.Stats().Diagnosis; next.Status != "spike" || next.OverBudget != 2 || next.FixedOverBudget != 2 || next.First != 2 {
		t.Fatal("window did not wrap", next)
	}
	d.BeginScene("cave")
	if got := d.Stats().Diagnosis; got.Status != "no_data" || got.Frames != 0 {
		t.Fatal("carried old evidence into new scene", got)
	}
	step()
	step()
	if s := d.Stats(); s.Diagnosis.Status != "ok" || s.Diagnosis.Scene != "cave" || s.Diagnosis.Frames != 1 || s.Recent.Frames != 30 {
		t.Fatal("old frames or host waits affected new scene", s.Diagnosis)
	}
}

func TestDiagnosisEvidence(t *testing.T) {
	const budget = 16 * time.Millisecond
	var a analysis
	frame := perf.FrameStats{Frame: 100, Update: 40 * time.Millisecond, PipelineCompiles: 1, GCPauses: 2, Settling: true}
	a.add(&frame, budget)
	frame.Settling = false
	frame.State = core.AppOccluded
	a.add(&frame, budget)
	if a.d.Frames != 0 {
		t.Fatal("transition or hidden frame counted")
	}
	frame.State = core.AppActive
	a.add(&frame, budget)
	got := a.finish("", budget, 0, gfx.MemoryStats{})
	if got.Status != "spike" || got.SlowWithCompiles != 1 || got.SlowWithGC != 1 || got.Next == "" {
		t.Fatal(got)
	}
	if got := a.finish("", budget, 0, gfx.MemoryStats{Budget: 10, Total: 11}); got.Status != "vram_budget" {
		t.Fatal(got)
	}
	a = analysis{}
	for i, n := range []uint64{40, 36, 32, 28} {
		// Repeated reads without a new GC cannot establish growth.
		f := perf.FrameStats{Frame: uint64(10 - i), HeapLive: n << 20}
		a.add(&f, budget)
		f.GCCycles = 1
		a.add(&f, budget)
		if i < 3 && a.d.HeapGrowth != 0 {
			t.Fatal("premature growth alert")
		}
	}
	got = a.finish("", budget, 0, gfx.MemoryStats{})
	if got.Status != "heap_growth" || got.HeapGrowth != 12<<20 || got.HeapLive != 40<<20 {
		t.Fatal(got)
	}
	if got := a.finish("", budget, 20<<20, gfx.MemoryStats{}); got.Status != "heap_budget" {
		t.Fatal(got)
	}
	a = analysis{}
	for _, n := range []uint64{40, 36, 38, 28, 24, 20} {
		a.add(&perf.FrameStats{HeapLive: n << 20, GCCycles: 1}, budget)
	}
	if a.d.HeapGrowth != 0 {
		t.Fatal("falling heap reported as rising")
	}
	a.add(&perf.FrameStats{Dropped: time.Millisecond}, budget)
	if got := a.finish("", budget, 0, gfx.MemoryStats{}); got.Status != "dropped_time" {
		t.Fatal(got)
	}
}
