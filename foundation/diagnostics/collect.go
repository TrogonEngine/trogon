package diagnostics

import (
	"math"
	"runtime"
	"runtime/metrics"
	"slices"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
)

// frameRecorder is the state of the frame being measured. Only the frame
// goroutine touches it; the halves may run on different goroutines, but
// never at once (see core.FrameDriver).
type frameRecorder struct {
	ui         *runtime.MemStats
	cur        perf.FrameStats
	open       bool          // cur has begun and is not committed
	drawing    bool          // a draw half of cur is running
	mark       time.Duration // time of the last stage edge
	drawStart  time.Duration
	beginState core.AppState
	dropped    time.Duration     // the clock's Dropped at the last update half's end
	pacing     perf.WindowTiming // supplied before this update by a window host

	lastHitch   time.Duration // when the last hitch report was started
	hitchReport bool          // a report has been started at least once

	render gfx.RenderStats // baseline for the first draw, then the last draw's counters

	alloc    allocReader
	regions  regionStack
	rendered bool // the renderer has been read once; render holds its counters
}

func (f *frameRecorder) init(exactAllocs bool) { f.alloc.init(exactAllocs) }

// RecordPacing implements [perf.PacingRecorder] on the frame thread.
func (p *Plugin) RecordPacing(t perf.WindowTiming) { p.frame.pacing = t }

// MeasureUI runs a section on the serial frame driver. Accumulate all
// update and draw sections, including repeated draws of the same packet.
func (p *Plugin) MeasureUI(run func()) {
	f := &p.frame
	if !p.cfg.MeasureUI || !f.open {
		run()
		return
	}
	if f.ui == nil {
		f.ui = new(runtime.MemStats)
	}
	runtime.ReadMemStats(f.ui)
	n, b := f.ui.Mallocs, f.ui.TotalAlloc
	run()
	runtime.ReadMemStats(f.ui)
	f.cur.UISamples++
	f.cur.UIAllocs += f.ui.Mallocs - n
	f.cur.UIBytes += f.ui.TotalAlloc - b
}

func (p *Plugin) frameBegin(c *core.SystemCtx) {
	f := &p.frame
	t := p.now()
	d := f.alloc.read()
	if f.open {
		f.cur.Allocs, f.cur.AllocBytes = d.objects, d.bytes
		f.cur.HeapLive = d.live
		f.cur.GCCycles, f.cur.GCPauses, f.cur.GCPauseMax = d.cycles, d.pauses, d.pauseMax
		p.commit(t)
	} else if p.watch != nil {
		// Redraws before the first update do not belong to any frame.
		clear(p.watch.running)
	}
	f.cur = perf.FrameStats{ExactAllocs: f.alloc.exact, Frame: c.Time().Frame, Start: t}
	f.open, f.drawing = true, false
	f.beginState = p.app.AppState()
	f.mark = t
	p.hb.frame.Store(f.cur.Frame)
	p.hb.stage.Store(int32(core.PreUpdate))
	p.hb.state.Store(uint32(f.beginState))
	p.hb.halfStart.Store(int64(t) + 1)
	f.regions.push("frame.update")
	f.regions.push("PreUpdate")
}

// edge closes the stage the frame was in, opens the next one, and returns
// the time.
func (p *Plugin) edge(closed, next core.Stage) time.Duration {
	f := &p.frame
	t := p.now()
	f.cur.Stages[closed] += t - f.mark
	f.mark = t
	f.regions.pop()
	f.regions.push(next.String())
	p.hb.stage.Store(int32(next))
	return t
}

func (p *Plugin) preUpdateEnd(*core.SystemCtx) {
	if !p.frame.open {
		return
	}
	p.edge(core.PreUpdate, core.FixedUpdate)
	// The window plugin reports state changes in PreUpdate, so this is the
	// first edge that sees them.
	p.hb.state.Store(uint32(p.app.AppState()))
}

func (p *Plugin) updateBegin(*core.SystemCtx) {
	if p.frame.open {
		p.edge(core.FixedUpdate, core.Update)
	}
}

func (p *Plugin) postUpdateBegin(*core.SystemCtx) {
	if p.frame.open {
		p.edge(core.Update, core.PostUpdate)
	}
}

func (p *Plugin) updateEnd(c *core.SystemCtx) {
	f := &p.frame
	if !f.open {
		return
	}
	t := p.now()
	f.cur.Stages[core.PostUpdate] += t - f.mark
	f.mark = t
	f.regions.pop()
	f.regions.pop()
	f.cur.Update = t - f.cur.Start
	f.cur.Ticks = c.Time().Ticks
	f.cur.State = p.app.AppState()
	if f.cur.State != f.beginState {
		f.cur.Settling = true
	}
	d := p.app.Clock().Dropped()
	f.cur.Dropped = d - f.dropped
	f.dropped = d
	if f.cur.Dropped > 0 {
		elapsed, scale, transition := p.app.ClockInput()
		f.cur.DropInput = perf.DropInput{
			Input: elapsed, Accepted: c.Time().Delta, Scale: scale,
			Limit: p.app.Clock().MaxTicksPerFrame(), Transition: transition, Window: f.pacing,
		}
	}
	f.pacing = perf.WindowTiming{}
	p.hb.state.Store(uint32(f.cur.State))
	p.hb.halfStart.Store(0)
	p.hb.halfEnd.Store(int64(t) + 1)
	p.hb.stage.Store(-1)
}

func (p *Plugin) drawBegin(*core.SystemCtx) {
	f := &p.frame
	if !f.open {
		return // a redraw before the first update half
	}
	if p.renderer != nil && !f.rendered {
		// Exclude startup work without losing the first draw's counters.
		f.render, f.rendered = p.renderer.Stats(), true
	}
	t := p.now()
	f.drawing = true
	f.drawStart, f.mark = t, t
	p.hb.stage.Store(int32(core.Render))
	p.hb.halfStart.Store(int64(t) + 1)
	f.regions.push("frame.draw")
	f.regions.push("Render")
}

func (p *Plugin) postRenderBegin(*core.SystemCtx) {
	if p.frame.drawing {
		p.edge(core.Render, core.PostRender)
	}
}

func (p *Plugin) drawEnd(*core.SystemCtx) {
	f := &p.frame
	if !f.drawing {
		return
	}
	t := p.now()
	f.drawing = false
	f.cur.Stages[core.PostRender] += t - f.mark
	f.mark = t
	f.regions.pop()
	f.regions.pop()
	f.cur.Draw += t - f.drawStart
	f.cur.DrawHalves++
	if p.renderer != nil {
		s := p.renderer.Stats()
		f.cur.Draws += s.Draws - f.render.Draws
		f.cur.Instances += s.Instances - f.render.Instances
		f.cur.Submits += s.Device.Submits - f.render.Device.Submits
		f.cur.DriverCalls += s.Device.DriverCalls - f.render.Device.DriverCalls
		f.cur.PipelineCompiles += s.Pipelines.InFrame - f.render.Pipelines.InFrame
		f.render = s
	}
	p.hb.halfStart.Store(0)
	p.hb.halfEnd.Store(int64(t) + 1)
	p.hb.stage.Store(-1)
}

// rendering reports whether s is a state in which frames are drawn, the
// states the hitch recorder watches (blueprint §3: off while occluded).
func rendering(s core.AppState) bool {
	return s == core.AppActive || s == core.AppUnfocused
}

// commit finishes the current frame at time t, the start of the next
// update half: it fills in the period, decides whether the frame was a
// hitch, stores it in the ring and, for a hitch, starts a report.
func (p *Plugin) commit(t time.Duration) {
	f := &p.frame
	cur := &f.cur
	cur.Period = t - cur.Start
	if now := p.app.AppState(); now != cur.State {
		cur.Settling = true
	}
	th := p.cfg.HitchThreshold
	cur.Hitch = th > 0 && cur.Update+cur.Draw > th && !cur.Settling &&
		rendering(cur.State) && rendering(f.beginState)
	f.open = false

	clock := p.app.Clock()
	p.mu.Lock()
	p.commitSystems(cur)
	if p.capture != nil {
		p.capture.add(cur, p.scene, p.visit, p.costs, p.head, f.render.Memory)
	}
	p.ring[p.head] = *cur
	p.head = (p.head + 1) % len(p.ring)
	p.count = min(p.count+1, len(p.ring))
	p.sceneFrames = min(p.sceneFrames+1, p.count)
	tt := &p.totals
	tt.frames++
	tt.tick = clock.Tick()
	tt.tickRate = clock.TickRate()
	tt.dropped = clock.Dropped()
	tt.drops = clock.Drops()
	if cur.Hitch {
		tt.hitches++
	}
	if f.rendered {
		tt.render = f.render
	}
	p.mu.Unlock()

	if p.cfg.OnFrame != nil {
		p.cfg.OnFrame(*cur)
	}
	if cur.Hitch {
		p.hitch(t, cur.Frame)
	}
}

// copyRingLocked copies the ring into dst, oldest first, and returns the
// number of frames copied. p.mu must be held.
func (p *Plugin) copyRingLocked(dst []perf.FrameStats) int {
	n := min(p.count, len(dst))
	start := (p.head - n + len(p.ring)) % len(p.ring)
	k := copy(dst, p.ring[start:min(start+n, len(p.ring))])
	copy(dst[k:n], p.ring[:n-k])
	return n
}

// Frames implements [perf.Source].
func (p *Plugin) Frames(dst []perf.FrameStats) []perf.FrameStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := len(dst)
	dst = append(dst, make([]perf.FrameStats, p.count)...)
	p.copyRingLocked(dst[n:])
	return dst
}

// Stats implements [perf.Source]. It reads runtime/metrics for the runtime
// figures; it does not allocate.
func (p *Plugin) Stats() perf.Stats {
	p.mu.Lock()
	defer p.mu.Unlock()
	tt := &p.totals
	s := perf.Stats{
		Frames:          tt.frames,
		Tick:            tt.tick,
		TickRate:        tt.tickRate,
		Dropped:         tt.dropped,
		Drops:           tt.drops,
		FrameBudget:     p.cfg.FrameBudget,
		HitchThreshold:  p.cfg.HitchThreshold,
		Hitches:         tt.hitches,
		HitchReports:    tt.hitchReports,
		LastHitchReport: tt.lastHitchReport,
		LastHitchTrace:  tt.lastHitchTrace,
		Hangs:           p.hb.hangs.Load(),
		Stalls:          p.hb.stalls.Load(),
		Render:          tt.render,
	}
	if tt.tickRate > 0 {
		s.DroppedTicks = uint64(tt.dropped) * uint64(tt.tickRate) / uint64(time.Second)
	}
	p.runtime.read(&s)
	if n := p.latencyCount; n > 0 {
		samples := p.latency
		slices.Sort(samples[:n])
		s.InputPresentSamples = n
		s.InputPresentP99 = samples[(99*n-1)/100]
	}

	w := &s.Recent
	check := analysis{work: p.work[:0]}
	w.Frames = p.count
	for i := range p.count {
		fr := &p.ring[(p.head-1-i+2*len(p.ring))%len(p.ring)]
		if i < p.sceneFrames {
			check.add(fr, p.cfg.FrameBudget)
		}
		if i == 0 {
			s.Last = *fr
		}
		w.PeriodAvg += fr.Period
		w.PeriodMax = max(w.PeriodMax, fr.Period)
		w.UpdateAvg += fr.Update
		w.UpdateMax = max(w.UpdateMax, fr.Update)
		w.DrawAvg += fr.Draw
		w.DrawMax = max(w.DrawMax, fr.Draw)
		w.AllocsAvg += float64(fr.Allocs)
		w.BytesAvg += float64(fr.AllocBytes)
		if fr.UISamples > 0 {
			w.UIFrames++
			w.UIAllocsAvg += float64(fr.UIAllocs)
			w.UIBytesAvg += float64(fr.UIBytes)
		}
		w.DrawsAvg += float64(fr.Draws)
		w.TicksTotal += fr.Ticks
		if fr.Hitch {
			w.Hitches++
		}
	}
	s.Diagnosis = check.finish(p.scene, p.cfg.FrameBudget, p.cfg.HeapBudget, tt.render.Memory)
	if n := p.count; n > 0 {
		if w.UIFrames > 0 {
			w.UIAllocsAvg /= float64(w.UIFrames)
			w.UIBytesAvg /= float64(w.UIFrames)
		}
		w.PeriodAvg /= time.Duration(n)
		w.UpdateAvg /= time.Duration(n)
		w.DrawAvg /= time.Duration(n)
		w.AllocsAvg /= float64(n)
		w.BytesAvg /= float64(n)
		w.DrawsAvg /= float64(n)
	}
	return s
}

// allocDelta is what the process allocated and collected between two
// reads.
type allocDelta struct {
	live           uint64
	objects, bytes uint64
	cycles, pauses uint32
	pauseMax       time.Duration
}

// allocReader reads the allocation and GC counters once per frame without
// allocating: the samples and the previous pause histogram are kept.
type allocReader struct {
	samples [5]metrics.Sample
	prev    [3]uint64
	pauses  []uint64 // previous counts of the pause histogram
	exact   bool
	ms      runtime.MemStats
}

const (
	mAllocObjects = "/gc/heap/allocs:objects"
	mAllocBytes   = "/gc/heap/allocs:bytes"
	mGCCycles     = "/gc/cycles/total:gc-cycles"
	mGCPauses     = "/sched/pauses/total/gc:seconds"
	mHeapLive     = "/gc/heap/live:bytes"
)

func (r *allocReader) init(exact bool) {
	r.exact = exact
	for i, name := range [...]string{mAllocObjects, mAllocBytes, mGCCycles, mGCPauses, mHeapLive} {
		r.samples[i].Name = name
	}
	r.read()
}

// read returns what changed since the previous read.
func (r *allocReader) read() allocDelta {
	metrics.Read(r.samples[:])
	var now [3]uint64
	for i := range now {
		if r.samples[i].Value.Kind() == metrics.KindUint64 {
			now[i] = r.samples[i].Value.Uint64()
		}
	}
	if r.exact {
		runtime.ReadMemStats(&r.ms)
		now[0], now[1] = r.ms.Mallocs, r.ms.TotalAlloc
	}
	d := allocDelta{
		objects: now[0] - r.prev[0],
		bytes:   now[1] - r.prev[1],
		cycles:  uint32(now[2] - r.prev[2]),
	}
	r.prev = now
	if v := r.samples[4].Value; v.Kind() == metrics.KindUint64 {
		d.live = v.Uint64()
	}

	if v := r.samples[3].Value; v.Kind() == metrics.KindFloat64Histogram {
		h := v.Float64Histogram()
		if len(r.pauses) != len(h.Counts) {
			r.pauses = make([]uint64, len(h.Counts)) // first read only
			copy(r.pauses, h.Counts)
			return allocDelta{}
		}
		for i, c := range h.Counts {
			if n := c - r.pauses[i]; n > 0 {
				d.pauses += uint32(n)
				d.pauseMax = bucketTop(h.Buckets, i)
			}
			r.pauses[i] = c
		}
	}
	return d
}

// bucketTop returns the upper bound of histogram bucket i in seconds as a
// duration; for the open last bucket, its lower bound.
func bucketTop(buckets []float64, i int) time.Duration {
	b := buckets[i+1]
	if math.IsInf(b, 1) {
		b = buckets[i]
	}
	return time.Duration(b * float64(time.Second))
}

// runtimeSampler reads the runtime figures of [perf.Stats]. It is guarded
// by Plugin.mu.
type runtimeSampler struct {
	samples [5]metrics.Sample
}

func (r *runtimeSampler) init() {
	for i, name := range [...]string{
		mHeapLive, "/sched/goroutines:goroutines", mGCCycles, mGCPauses, "/sched/latencies:seconds",
	} {
		r.samples[i].Name = name
	}
}

func (r *runtimeSampler) read(s *perf.Stats) {
	if r.samples[0].Name == "" {
		return // before Init
	}
	metrics.Read(r.samples[:])
	u := func(i int) uint64 {
		if r.samples[i].Value.Kind() == metrics.KindUint64 {
			return r.samples[i].Value.Uint64()
		}
		return 0
	}
	s.HeapLive, s.Goroutines, s.GCCycles = u(0), u(1), u(2)
	s.GCPauseP99 = quantile(r.samples[3].Value, 0.99)
	s.SchedLatencyP99 = quantile(r.samples[4].Value, 0.99)
}

// quantile returns the upper bound of the bucket holding quantile q of a
// histogram value, or 0 for an empty or missing histogram.
func quantile(v metrics.Value, q float64) time.Duration {
	if v.Kind() != metrics.KindFloat64Histogram {
		return 0
	}
	h := v.Float64Histogram()
	var total uint64
	for _, c := range h.Counts {
		total += c
	}
	if total == 0 {
		return 0
	}
	want := uint64(math.Ceil(q * float64(total)))
	var seen uint64
	for i, c := range h.Counts {
		seen += c
		if seen >= want {
			return bucketTop(h.Buckets, i)
		}
	}
	return 0
}

// RecordInputPresent adds one host measurement to the bounded window.
func (p *Plugin) RecordInputPresent(d time.Duration) {
	if d < 0 {
		return
	}
	p.mu.Lock()
	p.latency[p.latencyHead] = d
	p.latencyHead = (p.latencyHead + 1) % len(p.latency)
	p.latencyCount = min(p.latencyCount+1, len(p.latency))
	p.mu.Unlock()
	if p.cfg.OnInputPresent != nil {
		p.cfg.OnInputPresent(d)
	}
}
