package diagnostics

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/pprof"
	"runtime/trace"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
)

// syncBuffer is a bytes.Buffer safe for the plugin's goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// fakeRenderer is a gfx.Renderer whose counters a test sets.
type fakeRenderer struct {
	gfx.Renderer // nil; only Stats and Caps are called
	stats        gfx.RenderStats
}

func (r *fakeRenderer) Stats() gfx.RenderStats { return r.stats }
func (r *fakeRenderer) Caps() gfx.Caps         { return gfx.Caps{Backend: gfx.BackendNull} }

// rendererPlugin provides gfx.CapRenderer with a fakeRenderer.
type rendererPlugin struct {
	core.BasePlugin
	r *fakeRenderer
}

func (*rendererPlugin) ID() string                  { return "fake.render" }
func (*rendererPlugin) Provides() []core.Capability { return []core.Capability{gfx.CapRenderer} }
func (p *rendererPlugin) Init(app *core.App) error {
	app.SetResource[gfx.Renderer](p.r)
	return nil
}

// systemsPlugin registers the given systems.
type systemsPlugin struct {
	core.BasePlugin
	systems map[core.Stage][]core.System
}

func (*systemsPlugin) ID() string { return "test.systems" }
func (p *systemsPlugin) Build(app *core.App) error {
	for st, list := range p.systems {
		for _, s := range list {
			if err := app.AddSystem(st, s); err != nil {
				return err
			}
		}
	}
	return nil
}

// start starts an App with d and the other plugins, and shuts it down when
// the test ends.
func start(t *testing.T, d *Plugin, others ...core.Plugin) *core.App {
	t.Helper()
	app := core.NewApp(append([]core.Plugin{d}, others...)...)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	return app
}

func quietConfig(t *testing.T) Config {
	return Config{Dir: t.TempDir(), HangLimit: -1, HitchThreshold: -1, Stderr: io.Discard}
}

func TestTimingSystemsSitAtTheStageEdges(t *testing.T) {
	sys := func(name string) core.System { return core.System{Name: name, Run: func(*core.SystemCtx) {}} }
	others := &systemsPlugin{systems: map[core.Stage][]core.System{
		core.PreUpdate:  {sys("a.first"), sys("zz.last"), sys("0.digit")},
		core.Update:     {sys("a.update")},
		core.PostUpdate: {sys("b.post"), {Name: "c.post", After: []string{"b.post"}, Run: func(*core.SystemCtx) {}}},
		core.Render:     {sys("render.draw")},
		core.PostRender: {sys("render.end")},
	}}
	app := start(t, NewPlugin(quietConfig(t)), others)
	for _, e := range edges() {
		order := app.SystemOrder(e.stage)
		at := len(order) - 1
		if e.first {
			at = 0
		}
		if order[at] != e.name {
			t.Errorf("%s: order %v, want %s at %d", e.stage, order, e.name, at)
		}
	}
	if order := app.SystemOrder(core.FixedUpdate); len(order) != 0 {
		t.Errorf("FixedUpdate has systems %v; the plugin must not add any", order)
	}
}

func TestInitRejectsASystemThatSortsPastTheEdge(t *testing.T) {
	others := &systemsPlugin{systems: map[core.Stage][]core.System{
		core.PreUpdate: {{Name: " early", Run: func(*core.SystemCtx) {}}},
	}}
	app := core.NewApp(NewPlugin(quietConfig(t)), others)
	err := app.Start()
	if err == nil || !strings.Contains(err.Error(), "must run first in PreUpdate") {
		t.Fatalf("Start = %v, want an error about the PreUpdate edge", err)
	}
}

// TestStatsWithAFakeClock checks every timing with made-up time: each
// test system advances the clock by a known amount.
func TestStatsWithAFakeClock(t *testing.T) {
	var now time.Duration
	adv := func(name string, d time.Duration) core.System {
		return core.System{Name: name, Run: func(*core.SystemCtx) { now += d }}
	}
	others := &systemsPlugin{systems: map[core.Stage][]core.System{
		core.PreUpdate:   {adv("t.pre", 1*time.Millisecond)},
		core.FixedUpdate: {adv("t.fixed", 2*time.Millisecond)},
		core.Update:      {adv("t.update", 3*time.Millisecond)},
		core.PostUpdate:  {adv("t.post", 4*time.Millisecond)},
		core.Render:      {adv("t.render", 5*time.Millisecond)},
		core.PostRender:  {adv("t.postrender", 6*time.Millisecond)},
	}}
	fr := &fakeRenderer{}
	d := NewPlugin(quietConfig(t))
	d.now = func() time.Duration { return now }
	app := start(t, d, others, &rendererPlugin{r: fr})

	drv := core.ManualDriver{}
	for i := range 5 {
		fr.stats.Draws += 10
		fr.stats.Device.DriverCalls += 7
		fr.stats.Pipelines.InFrame += uint64(i % 2)
		if err := drv.Step(app); err != nil {
			t.Fatal(err)
		}
		now += 10 * time.Millisecond // the host's time between frames
	}
	// A redraw without an update counts in the same frame.
	if err := app.FrameDraw(); err != nil {
		t.Fatal(err)
	}

	frames := d.Frames(nil)
	if len(frames) != 4 { // the fifth frame is still open
		t.Fatalf("got %d frames, want 4", len(frames))
	}
	f := frames[2]
	want := [perf.StageCount]time.Duration{1e6, 2e6, 3e6, 4e6, 5e6, 6e6}
	if f.Stages != want {
		t.Errorf("stages = %v, want %v", f.Stages, want)
	}
	if f.Update != 10*time.Millisecond || f.Draw != 11*time.Millisecond || f.Period != 31*time.Millisecond {
		t.Errorf("update %v draw %v period %v, want 10ms 11ms 31ms", f.Update, f.Draw, f.Period)
	}
	if f.Frame != 3 || f.Ticks != 1 || f.DrawHalves != 1 {
		t.Errorf("frame %d ticks %d halves %d, want 3 1 1", f.Frame, f.Ticks, f.DrawHalves)
	}
	if frames[1].Draws != 10 || frames[1].DriverCalls != 7 || frames[1].PipelineCompiles != 1 || frames[2].PipelineCompiles != 0 {
		t.Errorf("render deltas: %+v, %+v", frames[1], frames[2])
	}

	s := d.Stats()
	if s.Frames != 4 || s.Recent.Frames != 4 || s.Last.Frame != 4 || s.Tick != 4 || s.TickRate != core.DefaultTickRate {
		t.Errorf("stats: frames %d recent %d last %d tick %d rate %d", s.Frames, s.Recent.Frames, s.Last.Frame, s.Tick, s.TickRate)
	}
	if s.Recent.UpdateAvg != 10*time.Millisecond || s.Recent.TicksTotal != 4 || s.Render.Draws != 40 {
		t.Errorf("window %+v, render draws %d", s.Recent, s.Render.Draws)
	}
	if s.Goroutines == 0 || s.SchedLatencyP99 == 0 {
		t.Errorf("runtime figures missing: %+v", s)
	}

	// perf.stats is served as JSON; it must round-trip.
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var back perf.Stats
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.Last != s.Last || back.Recent != s.Recent {
		t.Errorf("JSON round trip changed the stats:\n%s", data)
	}

	src, ok := app.Resource[perf.Source]()
	if !ok || src != perf.Source(d) {
		t.Error("the perf.Source resource is not the plugin")
	}
}

func TestFirstFrameIncludesEveryDraw(t *testing.T) {
	fr := &fakeRenderer{}
	draw := func(*core.SystemCtx) {
		fr.stats.Draws += 3
		fr.stats.Instances += 5
		fr.stats.Device.Submits++
		fr.stats.Device.DriverCalls += 4
		fr.stats.Pipelines.InFrame++
	}
	draw(nil) // counters accumulated before the first frame
	others := &systemsPlugin{systems: map[core.Stage][]core.System{
		core.Render: {{Name: "test.draw", Run: draw}},
	}}
	d := NewPlugin(quietConfig(t))
	app := start(t, d, others, &rendererPlugin{r: fr})
	driver := core.ManualDriver{}
	if err := driver.Step(app); err != nil {
		t.Fatal(err)
	}
	if err := app.FrameDraw(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Step(app); err != nil {
		t.Fatal(err)
	}
	f := d.Stats().Last
	if f.Frame != 1 || f.DrawHalves != 2 || f.Draws != 6 || f.Instances != 10 ||
		f.Submits != 2 || f.DriverCalls != 8 || f.PipelineCompiles != 2 {
		t.Fatalf("first frame should include both draws and exclude startup work: %+v", f)
	}
}

func TestDroppedTimeAndSettling(t *testing.T) {
	d := NewPlugin(quietConfig(t))
	var now time.Duration
	d.now = func() time.Duration { return now }
	app := start(t, d)
	drv := core.ManualDriver{Delta: time.Second} // far past the catch-up budget
	for range 3 {
		if err := drv.Step(app); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.SetAppState(core.AppOccluded); err != nil {
		t.Fatal(err)
	}
	if err := drv.Step(app); err != nil {
		t.Fatal(err)
	}
	if err := drv.Step(app); err != nil {
		t.Fatal(err)
	}
	frames := d.Frames(nil)
	if frames[0].Dropped <= 0 || frames[0].Ticks != core.DefaultMaxTicksPerFrame {
		t.Errorf("frame 1: dropped %v ticks %d", frames[0].Dropped, frames[0].Ticks)
	}
	if !frames[2].Settling || frames[3].Settling || frames[3].DrawHalves != 0 || frames[3].State != core.AppOccluded {
		t.Errorf("settling: %+v", frames)
	}
	if s := d.Stats(); s.DroppedTicks == 0 || s.Drops == 0 {
		t.Errorf("stats dropped ticks %d drops %d", s.DroppedTicks, s.Drops)
	}
}

func TestRingKeepsTheLastFrames(t *testing.T) {
	cfg := quietConfig(t)
	cfg.RingFrames = 4
	d := NewPlugin(cfg)
	app := start(t, d)
	if err := (core.ManualDriver{Frames: 11}).Drive(t.Context(), app); err != nil {
		t.Fatal(err)
	}
	frames := d.Frames(nil)
	if len(frames) != 4 || frames[0].Frame != 7 || frames[3].Frame != 10 {
		t.Fatalf("frames %v", frames)
	}
}

// TestSteadyStateCollectionDoesNotAllocate runs whole frames with the
// plugin, a renderer and tracing off, and counts allocations.
func TestSteadyStateCollectionDoesNotAllocate(t *testing.T) {
	if trace.IsEnabled() {
		t.Skip("a trace is recording")
	}
	cfg := quietConfig(t)
	cfg.HitchThreshold = time.Hour // hitch detection on, never firing
	cfg.HangLimit = time.Hour      // watchdog running
	d := NewPlugin(cfg)
	app := start(t, d, &rendererPlugin{r: &fakeRenderer{}})
	drv := core.ManualDriver{}
	for range 10 {
		if err := drv.Step(app); err != nil {
			t.Fatal(err)
		}
	}
	if n := testing.AllocsPerRun(200, func() {
		if err := drv.Step(app); err != nil {
			t.Fatal(err)
		}
	}); n != 0 {
		t.Errorf("a frame allocates %v times with the plugin", n)
	}
	if n := testing.AllocsPerRun(50, func() { _ = d.Stats() }); n != 0 {
		t.Errorf("Stats allocates %v times", n)
	}
}

// TestExactAllocCounts checks that ExactAllocs attributes a frame's
// allocations to that frame. The counter it reads is process-wide, so stray
// allocations by other goroutines (the runtime, or ones a previous test left
// behind) land in whatever frame is running. The test therefore makes the
// signal large and allows a little noise; the zero-allocation claims are
// checked separately with testing.AllocsPerRun.
func TestExactAllocCounts(t *testing.T) {
	const want, noise = 1000, 64
	cfg := quietConfig(t)
	cfg.ExactAllocs = true
	d := NewPlugin(cfg)
	var sink [][]byte
	others := &systemsPlugin{systems: map[core.Stage][]core.System{
		core.Update: {{Name: "t.alloc", Run: func(c *core.SystemCtx) {
			if c.Time().Frame == 3 {
				for range want {
					sink = append(sink[:0], make([]byte, 64))
				}
			}
		}}},
	}}
	app := start(t, d, others)
	if err := (core.ManualDriver{Frames: 5}).Drive(t.Context(), app); err != nil {
		t.Fatal(err)
	}
	frames := d.Frames(nil)
	if got := frames[2].Allocs; got < want || got > want+noise {
		t.Errorf("frame 3 allocated %d objects, want %d to %d (frames %+v)", got, want, want+noise, frames)
	}
	if got := frames[1].Allocs; got > noise {
		t.Errorf("frame 2 allocated %d objects, want at most %d of background noise", got, noise)
	}
	_ = sink
}

func TestRegionsAreFreeWhenTracingIsOff(t *testing.T) {
	if trace.IsEnabled() {
		t.Skip("a trace is recording")
	}
	var s regionStack
	if n := testing.AllocsPerRun(1000, func() {
		s.push("frame.update")
		s.push("PreUpdate")
		s.pop()
		s.pop()
	}); n != 0 {
		t.Errorf("regions allocate %v times with tracing off", n)
	}
	if err := trace.Start(io.Discard); err != nil {
		t.Fatal(err)
	}
	defer trace.Stop()
	if n := testing.AllocsPerRun(100, func() {
		s.push("frame.update")
		s.push("PreUpdate")
		s.pop()
		s.pop()
	}); n > 2 {
		t.Errorf("regions allocate %v times while tracing, want at most one each", n)
	}
}

// TestRegionsReachTheTrace records a trace of a few frames and looks for
// the stage names in it.
func TestRegionsReachTheTrace(t *testing.T) {
	if trace.IsEnabled() {
		t.Skip("a trace is recording")
	}
	d := NewPlugin(quietConfig(t))
	app := start(t, d)
	var buf bytes.Buffer
	if err := trace.Start(&buf); err != nil {
		t.Fatal(err)
	}
	err := (core.ManualDriver{Frames: 3}).Drive(t.Context(), app)
	trace.Stop()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"frame.update", "frame.draw", "PreUpdate", "FixedUpdate", "PostRender"} {
		if !bytes.Contains(buf.Bytes(), []byte(name)) {
			t.Errorf("trace does not mention region %q", name)
		}
	}
}

func BenchmarkFrame(b *testing.B) {
	run := func(b *testing.B, plugins ...core.Plugin) {
		app := core.NewApp(plugins...)
		if err := app.Start(); err != nil {
			b.Fatal(err)
		}
		defer app.Shutdown()
		drv := core.ManualDriver{}
		b.ReportAllocs()
		for b.Loop() {
			if err := drv.Step(app); err != nil {
				b.Fatal(err)
			}
		}
	}
	b.Run("bare", func(b *testing.B) { run(b) })
	b.Run("diag", func(b *testing.B) {
		run(b, NewPlugin(Config{Dir: b.TempDir(), HangLimit: time.Hour, Stderr: io.Discard}))
	})
	b.Run("diag+trace", func(b *testing.B) {
		if err := trace.Start(io.Discard); err != nil {
			b.Skip(err)
		}
		defer trace.Stop()
		run(b, NewPlugin(Config{Dir: b.TempDir(), HangLimit: time.Hour, Stderr: io.Discard}))
	})
}

// waitFor polls cond for up to 10 s.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestHitchReportForASlowFrame(t *testing.T) {
	cfg := quietConfig(t)
	cfg.HitchThreshold = 60 * time.Millisecond
	cfg.FlightTrace = true
	d := NewPlugin(cfg)
	others := &systemsPlugin{systems: map[core.Stage][]core.System{
		core.Update: {{Name: "t.slow", Run: func(c *core.SystemCtx) {
			if c.Time().Frame == 5 {
				time.Sleep(150 * time.Millisecond)
			}
		}}},
	}}
	app := start(t, d, others)
	if err := (core.ManualDriver{Frames: 8}).Drive(t.Context(), app); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the hitch report", func() bool { return d.Stats().HitchReports > 0 })
	s := d.Stats()
	if s.Hitches == 0 {
		t.Fatal("no hitch counted")
	}

	data, err := os.ReadFile(s.LastHitchReport)
	if err != nil {
		t.Fatal(err)
	}
	var r HitchReport
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	// Other frames may hitch on a loaded machine; the slow one must be in
	// the first report, last.
	if r.Frame > 5 {
		t.Fatalf("first report is for frame %d, after the slow frame 5", r.Frame)
	}
	if r.Frame == 5 {
		if r.Diagnosis.WorstFrame != 5 || r.Diagnosis.WorstStage != "Update" || r.Diagnosis.OverBudget == 0 {
			t.Fatalf("missing hitch diagnosis: %+v", r.Diagnosis)
		}
		last := r.Frames[len(r.Frames)-1]
		if last.Frame != 5 || !last.Hitch || last.Update < 150*time.Millisecond {
			t.Errorf("last frame of the report: %+v", last)
		}
		if len(r.Frames) != 5 || r.Frames[0].Frame != 1 {
			t.Errorf("report holds %d frames from %d, want 5 from 1", len(r.Frames), r.Frames[0].Frame)
		}
	}
	if s.LastHitchTrace == "" {
		t.Fatal("no flight-recorder trace with the report")
	}
	if fi, err := os.Stat(s.LastHitchTrace); err != nil || fi.Size() == 0 {
		t.Errorf("trace file: %v, %v", fi, err)
	}
	if filepath.Base(s.LastHitchTrace) != r.Trace {
		t.Errorf("report names trace %q, stats %q", r.Trace, s.LastHitchTrace)
	}
}

func TestHitchRecorderIsOffWhileOccluded(t *testing.T) {
	cfg := quietConfig(t)
	cfg.HitchThreshold = 20 * time.Millisecond
	d := NewPlugin(cfg)
	others := &systemsPlugin{systems: map[core.Stage][]core.System{
		core.Update: {{Name: "t.slow", Run: func(c *core.SystemCtx) {
			if c.Time().Frame == 3 {
				time.Sleep(50 * time.Millisecond)
			}
		}}},
	}}
	app := start(t, d, others)
	if err := app.SetAppState(core.AppOccluded); err != nil {
		t.Fatal(err)
	}
	if err := (core.ManualDriver{Frames: 5}).Drive(t.Context(), app); err != nil {
		t.Fatal(err)
	}
	if s := d.Stats(); s.Hitches != 0 {
		t.Errorf("%d hitches while occluded", s.Hitches)
	}
}

// TestSystemRegionsAndLabels records a trace of a few frames with a
// plugin's system in them: the system gets its own region, and while it
// runs the goroutine carries the plugin and system labels.
func TestSystemRegionsAndLabels(t *testing.T) {
	if trace.IsEnabled() {
		t.Skip("a trace is recording")
	}
	d := NewPlugin(quietConfig(t))
	app := start(t, d, &systemsPlugin{systems: map[core.Stage][]core.System{
		core.Update: {{Name: "game.think", Run: func(*core.SystemCtx) {}}},
	}})
	var buf bytes.Buffer
	if err := trace.Start(&buf); err != nil {
		t.Fatal(err)
	}
	err := (core.ManualDriver{Frames: 3}).Drive(t.Context(), app)
	trace.Stop()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(buf.Bytes(), []byte("game.think")) {
		t.Error("trace does not mention the system's region")
	}

	w := findWatch(t, d)
	var found bool
	for _, l := range w.labels {
		if l == nil {
			continue
		}
		sys, _ := pprof.Label(l, LabelSystem)
		plugin, _ := pprof.Label(l, LabelPlugin)
		if sys == "game.think" {
			found = true
			if plugin != "test.systems" {
				t.Errorf("game.think labelled with plugin %q, want test.systems", plugin)
			}
		}
	}
	if !found {
		t.Error("no labels for game.think")
	}
	for id, r := range w.regions {
		if r.open {
			t.Errorf("the region of system %d was left open", id)
		}
	}
}

// TestSystemWatchParallel runs systems of one batch at the same time, with
// a trace recording: each gets its labels and its region, and none is left
// open. Run it with -race.
func TestSystemWatchParallel(t *testing.T) {
	if trace.IsEnabled() {
		t.Skip("a trace is recording")
	}
	type (
		r0 struct{}
		r1 struct{}
		r2 struct{}
		r3 struct{}
	)
	busy := func(*core.SystemCtx) { time.Sleep(200 * time.Microsecond) }
	var systems []core.System
	for i, id := range []core.TypeID{core.T[*r0](), core.T[*r1](), core.T[*r2](), core.T[*r3]()} {
		systems = append(systems, core.System{Name: fmt.Sprintf("game.part%d", i), WritesRes: core.Types(id), Run: busy})
	}
	cfg := quietConfig(t)
	cfg.MeasureSystems = true
	d := NewPlugin(cfg)
	app := core.NewApp(d, &systemsPlugin{systems: map[core.Stage][]core.System{core.Update: systems}})
	if err := app.SetSystemWorkers(4); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	if b := app.SystemBatches(core.Update); !slices.ContainsFunc(b, func(b []string) bool { return len(b) == 4 }) {
		t.Fatalf("the four systems do not share a batch: %v", b)
	}
	var buf bytes.Buffer
	if err := trace.Start(&buf); err != nil {
		t.Fatal(err)
	}
	err := (core.ManualDriver{Frames: 5}).Drive(t.Context(), app)
	trace.Stop()
	if err != nil {
		t.Fatal(err)
	}
	profile := d.SystemProfile()
	if len(profile.Systems) != 4 {
		t.Fatal(profile.Systems)
	}
	for _, s := range profile.Systems {
		if s.Calls != 4 || s.PeakCall <= 0 || s.Total < s.PeakCall {
			t.Fatal(s)
		}
	}
	w := findWatch(t, d)
	labelled := 0
	for _, l := range w.labels {
		if sys, _ := pprof.Label(l, LabelSystem); l != nil && strings.HasPrefix(sys, "game.part") {
			labelled++
		}
	}
	if labelled != 4 {
		t.Errorf("%d of the four systems have labels", labelled)
	}
	for id, r := range w.regions {
		if r.open {
			t.Errorf("the region of system %d was left open", id)
		}
	}
}

// findWatch returns the observer d installed.
func findWatch(t *testing.T, d *Plugin) *systemWatch {
	t.Helper()
	if d.watch == nil {
		t.Fatal("diag installed no system observer")
	}
	return d.watch
}

func TestInputPresentPercentile(t *testing.T) {
	d := NewPlugin(quietConfig(t))
	app := start(t, d)
	sink, ok := app.Resource[perf.InputPresenter]()
	if !ok {
		t.Fatal("missing input timing sink")
	}
	for i := 100; i > 0; i-- {
		sink.RecordInputPresent(time.Duration(i) * time.Millisecond)
	}
	sink.RecordInputPresent(-time.Second)
	if s := d.Stats(); s.InputPresentSamples != 100 || s.InputPresentP99 != 99*time.Millisecond {
		t.Fatal(s.InputPresentSamples, s.InputPresentP99)
	}
	for range 1024 {
		sink.RecordInputPresent(time.Millisecond)
	}
	if s := d.Stats(); s.InputPresentSamples != 1024 || s.InputPresentP99 != time.Millisecond {
		t.Fatal(s.InputPresentSamples, s.InputPresentP99)
	}
}

func TestUIAllocationSamples(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		cfg := quietConfig(t)
		cfg.MeasureUI = enabled
		p := NewPlugin(cfg)
		var held [][]byte
		section := func(*core.SystemCtx) { p.MeasureUI(func() { held = append(held, make([]byte, 512)) }) }
		app := start(t, p, &systemsPlugin{systems: map[core.Stage][]core.System{
			core.Update: {{Name: "test.prepare", Run: section}},
			core.Render: {{Name: "test.draw", Run: section}},
		}})
		drv := core.ManualDriver{}
		if err := drv.Step(app); err != nil {
			t.Fatal(err)
		}
		if err := app.FrameDraw(); err != nil {
			t.Fatal(err)
		}
		if err := drv.Step(app); err != nil {
			t.Fatal(err)
		}
		if len(held) != 5 {
			t.Fatal(len(held))
		}
		s := p.Stats()
		if enabled {
			if s.Last.UISamples != 3 || s.Last.UIAllocs < 3 || s.Last.UIBytes < 1536 || s.Recent.UIFrames != 1 || s.Recent.UIBytesAvg != float64(s.Last.UIBytes) || s.Recent.UIAllocsAvg != float64(s.Last.UIAllocs) {
				t.Fatal(s)
			}
		} else if s.Last.UISamples != 0 || s.Recent.UIFrames != 0 {
			t.Fatal(s)
		}
	}
}
