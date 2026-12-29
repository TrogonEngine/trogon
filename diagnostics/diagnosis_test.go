package diagnostics

import (
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/perf"
)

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
	if got.Status != "recurring" || got.Scene != "garden" || got.OverBudget != 3 || got.Frames != 30 || got.WorstStage != "FixedUpdate" || got.StageTime != 22*time.Millisecond || got.Next == "" {
		t.Fatalf("unexpected diagnosis: %+v", got)
	}
	step()
	if next := d.Stats().Diagnosis; next.Status != "spike" || next.OverBudget != 2 || next.First != 2 {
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
