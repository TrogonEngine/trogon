package diagnostics

import (
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
)

// A capture owns its own storage. Do not evict an early spike when the
// rolling Studio window wraps. Avoid growing slices on the frame thread.
type recordWindow struct {
	start          time.Duration
	frames         []perf.FrameStats
	costs          []systemHistory
	visits         []visit
	count, omitted int
}
type visit struct {
	id     uint64
	scene  string
	memory gfx.MemoryStats
}
type recordedSystems struct {
	Capacity int                   `json:"capacity_frames"`
	Omitted  int                   `json:"omitted_frames"`
	Scenes   []*perf.SystemProfile `json:"scenes"`
}

func newRecordWindow(n int, duration time.Duration) *recordWindow {
	// Reserve for 240 Hz plus a second of headroom, with a conservative
	// memory allowance for many-system projects and long-running captures.
	seconds := min(int64(duration/time.Second), 17)
	capacity := max(1, min(240*(int(seconds)+1), 4096, (24<<20)/(1024+32*n)))
	return &recordWindow{frames: make([]perf.FrameStats, capacity), visits: make([]visit, capacity), costs: newHistories(n, capacity)}
}

// add runs under the frame ring lock. Ignore partial frames, hidden
// windows and transitions, just like the normal scene report.
func (w *recordWindow) add(f *perf.FrameStats, scene string, id uint64, systems []systemHistory, slot int, memory gfx.MemoryStats) {
	if f.Start < w.start || f.Settling || !rendering(f.State) {
		return
	}
	i := w.count
	if i == len(w.frames) {
		w.omitted++
		return
	}
	w.count++
	w.frames[i] = *f
	w.visits[i] = visit{id: id, scene: scene, memory: memory}
	for j := range systems {
		src, dst := &systems[j], &w.costs[j]
		if dst.name == "" {
			dst.name, dst.plugin, dst.stage = src.name, src.plugin, src.stage
		}
		dst.ring[i] = src.ring[slot]
	}
}

// report runs on the writer after detaching. A reload of the same path
// starts a new segment. Never combine percentiles across those visits.
func (w *recordWindow) report(cfg Config) recordedSystems {
	out := recordedSystems{Capacity: len(w.frames), Omitted: w.omitted, Scenes: []*perf.SystemProfile{}}
	v := profileView{ring: w.frames, costs: w.costs, work: make([]time.Duration, w.count)}
	for first := 0; first < w.count; {
		last := first + 1
		for last < w.count && w.visits[last].id == w.visits[first].id {
			last++
		}
		v.head, v.sceneFrames, v.scene = last, last-first, w.visits[first].scene
		out.Scenes = append(out.Scenes, v.snapshot(cfg, w.visits[last-1].memory))
		first = last
	}
	return out
}
