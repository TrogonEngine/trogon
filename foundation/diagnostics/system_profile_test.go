package diagnostics

import (
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
)

func TestSystemProfileRanksRealFrames(t *testing.T) {
	const ms = time.Millisecond
	cfg := quietConfig(t)
	cfg.MeasureSystems = true
	cfg.RingFrames = 100
	var now time.Duration
	d := NewPlugin(cfg)
	d.now = func() time.Duration { return now }
	app := start(t, d, &systemsPlugin{systems: map[core.Stage][]core.System{
		core.Update: {{Name: "game.variable", Run: func(c *core.SystemCtx) { now += time.Duration(c.Time().Frame) * ms }}},
		core.Render: {{Name: "game.render", Run: func(*core.SystemCtx) { now += ms }}},
	}})
	d.BeginScene("one")
	step := func() {
		now += time.Second
		if err := (core.ManualDriver{}).Step(app); err != nil {
			t.Fatal(err)
		}
	}
	for range 101 {
		step()
	}
	s := d.SystemProfile()
	if s.Diagnosis != d.Stats().Diagnosis || len(s.Frames) != 100 || len(s.Systems) != 2 || s.Frames[0].Frame != 1 || s.Frames[99].Top.Name != "game.variable" {
		t.Fatal(s.Diagnosis, s.Systems)
	}
	if got := s.Diagnosis.Work; got != (perf.Distribution{P50: 51 * ms, P95: 96 * ms, P99: 100 * ms}) {
		t.Fatal(got)
	}
	row := s.Systems[0]
	if row.Name != "game.variable" || row.Plugin != "test.systems" || row.Stage != "Update" || row.Frames != 100 || row.Calls != 100 || row.Total != 5050*ms || row.PeakFrame != 100 || row.PeakCall != 100*ms || row.OnWorst != 100*ms || row.PerFrame.P95 != 95*ms || s.Systems[1].OnWorst != ms {
		t.Fatal(row)
	}
	if w := s.Diagnosis.WorstSystem; w.Name != row.Name || w.Total != row.OnWorst || w.Calls != 1 {
		t.Fatal(w)
	}
	step()
	next := d.SystemProfile()
	if next.Systems[0].PerFrame.P95 != 96*ms || next.Frames[0].Frame != 2 || s.Frames[0].Frame != 1 || s.Systems[0].Calls != 100 {
		t.Fatal("snapshot mutated on ring wrap")
	}
	if n := testing.AllocsPerRun(20, func() { step(); _ = d.Stats() }); n != 0 {
		t.Fatalf("frame and stats allocated %v", n)
	}
	d.BeginScene("two")
	step()
	if got := d.SystemProfile(); got.Diagnosis.Frames != 0 || len(got.Systems) != 0 || len(got.Frames) != 0 || got.Diagnosis.WorstSystem.Calls != 0 {
		t.Fatal("transition counted", got)
	}
	step()
	if got := d.SystemProfile(); len(got.Frames) != 1 || got.Systems[0].Calls != 1 || got.Diagnosis.Scene != "two" {
		t.Fatal(got)
	}
}

func TestSystemProfileTicksAndRedraws(t *testing.T) {
	cfg := quietConfig(t)
	cfg.RingFrames = 1
	if d := NewPlugin(cfg); d.SystemProfile() != nil {
		t.Fatal("profiling enabled by default")
	}
	cfg.MeasureSystems = true
	d := NewPlugin(cfg)
	var now time.Duration
	d.now = func() time.Duration { return now }
	app := start(t, d, &systemsPlugin{systems: map[core.Stage][]core.System{
		core.FixedUpdate: {{Name: "game.tick", Run: func(*core.SystemCtx) { now += 3 * time.Millisecond }}},
		core.Render:      {{Name: "game.draw", Run: func(*core.SystemCtx) { now += time.Millisecond }}},
	}})
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(app.FrameUpdate(55 * time.Millisecond))
	check(app.FrameDraw())
	check(app.FrameDraw())
	check(app.FrameUpdate(0))
	p := d.SystemProfile()
	if len(p.Systems) != 2 || p.Systems[0].Calls != 3 || p.Systems[0].PeakCall != 3*time.Millisecond || p.Systems[0].PerFrame.P50 != 9*time.Millisecond || p.Systems[1].Calls != 2 || p.Frames[0].Work != 11*time.Millisecond {
		t.Fatal(p)
	}
	check(app.FrameUpdate(0))
	if s := d.SystemProfile(); len(s.Systems) != 0 || s.Frames[0].Top.Calls != 0 {
		t.Fatal("stale slot", s)
	}
}

func TestSystemProfileRecordingVisitBoundaries(t *testing.T) {
	cfg := quietConfig(t)
	cfg.MeasureSystems = true
	cfg.RingFrames = 3
	d := NewPlugin(cfg)
	var now time.Duration
	d.now = func() time.Duration { return now }
	app := start(t, d, &systemsPlugin{systems: map[core.Stage][]core.System{
		core.Update: {{Name: "game.logic", Run: func(*core.SystemCtx) { now += time.Millisecond }}},
	}})
	step := func() {
		t.Helper()
		if err := (core.ManualDriver{}).Step(app); err != nil {
			t.Fatal(err)
		}
	}
	d.BeginScene("level")
	step()
	w := newRecordWindow(len(d.costs), time.Second)
	w.start = now
	d.capture = w
	for range 360 {
		step()
	}
	d.BeginScene("level")
	for range 200 {
		step()
	}
	d.capture = nil
	result := w.report(cfg)
	if len(result.Scenes) != 2 || result.Capacity != 480 || result.Omitted != 78 || len(d.SystemProfile().Frames) != 3 {
		t.Fatalf("segments %d, cap %d, omitted %d", len(result.Scenes), result.Capacity, result.Omitted)
	}
	first, last := result.Scenes[0], result.Scenes[1]
	if first.Diagnosis.First != 2 || first.Diagnosis.Last != 360 || first.Systems[0].Calls != 359 || last.Diagnosis.First != 362 || last.Systems[0].Calls != 121 || last.Diagnosis.Last != 482 {
		t.Fatal(first.Diagnosis, last.Diagnosis)
	}
}
