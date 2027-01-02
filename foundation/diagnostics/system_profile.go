package diagnostics

import (
	"cmp"
	"slices"
	"time"

	"github.com/trogonengine/trogon/foundation/core/allocs"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
)

// Each timer has one writer even with parallel batches. Only frameBegin,
// which runs alone after all prior batches have joined, publishes counters.
type systemTimer struct {
	before              allocs.Snapshot
	name, plugin, stage string
	start               time.Duration
	systemCounts
}

type systemCounts struct {
	alloc       allocs.Snapshot
	total, peak time.Duration
	calls       int
}

type systemHistory struct {
	name, plugin, stage string
	ring                []systemCounts
}

func (p *Plugin) initSystems(n int) {
	p.watch.now = p.now
	p.watch.running = make([]systemTimer, n)
	p.costs = newHistories(n, len(p.ring))
}

func newHistories(n, size int) []systemHistory {
	costs := make([]systemHistory, n)
	all := make([]systemCounts, n*size)
	for i := range costs {
		costs[i].ring = all[i*size : (i+1)*size]
	}
	return costs
}

// Caller holds mu. Always overwrite empty slots, including frames with
// no simulation ticks or no draw. No worker touches the published ring.
func (p *Plugin) commitSystems(f *perf.FrameStats) {
	for i := range p.costs {
		h, t := &p.costs[i], &p.watch.running[i]
		h.ring[p.head] = t.systemCounts
		if t.calls == 0 {
			continue
		}
		if h.name == "" {
			h.name, h.plugin, h.stage = t.name, t.plugin, t.stage
		}
		if t.total > f.TopSystem.Total || t.total == f.TopSystem.Total && (f.TopSystem.Calls == 0 || t.name < f.TopSystem.Name) {
			f.TopSystem = perf.SystemTime{Name: t.name, Plugin: t.plugin, Stage: t.stage, Total: t.total, PeakCall: t.peak, Calls: t.calls}
		}
		t.systemCounts = systemCounts{}
	}
}

func distribution(work []time.Duration) perf.Distribution {
	n := len(work)
	if n == 0 {
		return perf.Distribution{}
	}
	slices.Sort(work)
	return perf.Distribution{P50: work[(50*n-1)/100], P95: work[(95*n-1)/100], P99: work[(99*n-1)/100]}
}

// SystemProfile uses a single ring generation for the ranking, timeline
// and diagnosis. Only explicit requests pay for the detailed breakdown.
func (p *Plugin) SystemProfile() *perf.SystemProfile {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.costs == nil {
		return nil
	}
	v := profileView{ring: p.ring, costs: p.costs, head: p.head, scene: p.scene, sceneFrames: p.sceneFrames, work: p.work}
	return v.snapshot(p.cfg, p.totals.render.Memory)
}

// A view over either a running ring under mu or an immutable segment of
// a finished recording. Scratch storage never escapes into the report.
type profileView struct {
	ring              []perf.FrameStats
	costs             []systemHistory
	head, sceneFrames int
	scene             string
	work              []time.Duration
}

func (p profileView) snapshot(cfg Config, memory gfx.MemoryStats) *perf.SystemProfile {
	out := &perf.SystemProfile{Frames: make([]perf.FrameWork, 0, p.sceneFrames), Systems: make([]perf.SystemCost, 0, len(p.costs))}
	slots := make([]int, 0, p.sceneFrames)
	check := analysis{work: p.work[:0]}
	for i := range p.sceneFrames {
		slot := (p.head - 1 - i + len(p.ring)) % len(p.ring)
		f := &p.ring[slot]
		check.add(f, cfg.FrameBudget)
		if f.Settling || !rendering(f.State) {
			continue
		}
		slots = append(slots, slot)
		out.Frames = append(out.Frames, perf.FrameWork{
			Frame: f.Frame, Work: f.Update + f.Draw, Period: f.Period, Ticks: f.Ticks, Allocs: f.Allocs, Bytes: f.AllocBytes, Pauses: f.GCPauses, Top: f.TopSystem,
		})
	}
	slices.Reverse(out.Frames)
	out.Diagnosis = check.finish(p.scene, cfg.FrameBudget, cfg.HeapBudget, memory)
	for _, h := range p.costs {
		if h.name == "" {
			continue
		}
		row := perf.SystemCost{SystemTime: perf.SystemTime{Name: h.name, Plugin: h.plugin, Stage: h.stage}}
		samples := p.work[:0]
		for _, slot := range slots {
			v := h.ring[slot]
			if v.calls == 0 {
				continue
			}
			frame := p.ring[slot].Frame
			if frame == out.Diagnosis.WorstFrame {
				row.OnWorst = v.total
			}
			if row.Frames == 0 || v.total > row.Peak {
				row.Peak, row.PeakFrame = v.total, frame
			}
			row.Frames++
			row.Calls += v.calls
			row.Total += v.total
			n, b := v.alloc.Since(allocs.Snapshot{})
			row.Allocs += n
			row.AllocBytes += b
			row.PeakCall = max(row.PeakCall, v.peak)
			samples = append(samples, v.total)
		}
		if row.Frames > 0 {
			row.PerFrame = distribution(samples)
			out.Systems = append(out.Systems, row)
		}
	}
	slices.SortFunc(out.Systems, func(a, b perf.SystemCost) int {
		return cmp.Or(cmp.Compare(b.Total, a.Total), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Stage, b.Stage))
	})
	return out
}
