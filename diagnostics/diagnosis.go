package diagnostics

import (
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/perf"
)

// BeginScene starts a fresh diagnosis, also for a reload or a rewind.
// Call on the frame thread. Pass a display label safe for local reports
// and connected clients. The full recording and run totals are retained.
func (p *Plugin) BeginScene(label string) {
	if p.frame.open {
		p.frame.cur.Settling = true
	}
	p.mu.Lock()
	p.scene, p.sceneFrames = label, 0
	p.mu.Unlock()
}

// Fold newest first, directly over the ring or a hitch writer's snapshot.
// Do no work on the simulation path and keep Stats allocation-free.
type analysis struct {
	d             perf.Diagnosis
	collections   int
	newer, newest uint64
	stopped       bool
}

func (a *analysis) add(f *perf.FrameStats, budget time.Duration) {
	if f.Settling || !rendering(f.State) {
		return
	}
	d := &a.d
	if d.Frames == 0 {
		d.Last, d.HeapLive = f.Frame, f.HeapLive
	}
	d.First = f.Frame
	d.Frames++
	d.Dropped += f.Dropped
	work := f.Update + f.Draw
	if d.Frames == 1 || work > d.WorstWork {
		d.WorstFrame, d.WorstWork, d.WorstAllocBytes = f.Frame, work, f.AllocBytes
		d.WorstStage, d.StageTime = "", 0
		for i, elapsed := range f.Stages {
			if elapsed > d.StageTime {
				d.WorstStage, d.StageTime = core.Stage(i).String(), elapsed
			}
		}
	}
	if budget > 0 && work > budget {
		d.OverBudget++
		if f.PipelineCompiles > 0 {
			d.SlowWithCompiles++
		}
		if f.GCPauses > 0 {
			d.SlowWithGC++
		}
	}
	// Only distinct observed collections count. A rising allocation
	// counter or multiple frames with the same live heap are insufficient.
	if f.GCCycles == 0 || a.stopped || f.HeapLive == 0 {
		return
	}
	if a.collections == 0 {
		a.newest = f.HeapLive
	} else if f.HeapLive >= a.newer {
		a.stopped = true
		return
	}
	a.newer = f.HeapLive
	a.collections++
	if a.collections >= 4 && a.newest-a.newer >= 8<<20 {
		d.HeapGrowth = a.newest - a.newer
	}
}

func (a *analysis) finish(scene string, budget time.Duration, heapBudget uint64, mem gfx.MemoryStats) perf.Diagnosis {
	d := a.d
	d.Scene, d.Budget, d.HeapBudget = scene, budget, heapBudget
	d.VRAM, d.VRAMBudget = mem.Total, mem.Budget
	switch {
	case d.Frames == 0:
		d.Status = "no_data"
	case mem.Budget > 0 && mem.Total > mem.Budget:
		d.Status = "vram_budget"
		d.Next = "Compare texture, mesh and render target sizes with the device budget."
	case heapBudget > 0 && d.HeapLive > heapBudget:
		d.Status = "heap_budget"
		d.Next = "Compare retained objects and loaded resources against the heap budget."
	case d.HeapGrowth > 0:
		d.Status = "heap_growth"
		d.Next = "Repeat the same scene after loading finishes and compare post-GC heap snapshots."
	case d.Dropped > 0:
		d.Status = "dropped_time"
		d.Next = "Check simulation catch-up, tick cost and host stalls."
	case d.OverBudget > 0:
		d.Status = "spike"
		if d.Frames >= 30 && d.OverBudget*10 >= d.Frames {
			d.Status = "recurring"
		}
		switch {
		case d.SlowWithCompiles > 0:
			d.Next = "Check pipeline compilation on slow frames and prewarm the affected variants."
		case d.SlowWithGC > 0:
			d.Next = "Compare GC pauses with slow frames and check allocation hot spots."
		case d.WorstStage == "FixedUpdate":
			d.Next = "Check tick count, simulation systems and per-object logic time."
		case d.WorstStage == "Render" || d.WorstStage == "PostRender":
			d.Next = "Compare draw counts and GPU passes on the worst frame."
		default:
			d.Next = "Inspect the longest stage on the worst frame in the trace."
		}
	default:
		d.Status = "ok"
	}
	return d
}
