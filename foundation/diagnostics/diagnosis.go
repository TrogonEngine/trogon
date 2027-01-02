package diagnostics

import (
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
)

// BeginScene starts a fresh diagnosis, also for a reload or a rewind.
// Call on the frame thread. Pass a display label safe for local reports
// and connected clients. The full recording and run totals are retained.
func (p *Plugin) BeginScene(label string) {
	if p.frame.open {
		p.frame.cur.Settling = true
	}
	p.mu.Lock()
	p.visit++
	p.scene, p.sceneFrames = label, 0
	p.mu.Unlock()
}

// Fold newest first, directly over the ring or a hitch writer's snapshot.
// Do no work on the simulation path and keep Stats allocation-free.
type analysis struct {
	work          []time.Duration
	d             perf.Diagnosis
	pending       perf.Drop
	counts        [dropKinds]int
	largest       int
	collections   int
	newer, newest uint64
	stopped       bool
}

func (a *analysis) add(f *perf.FrameStats, budget time.Duration) {
	if a.pending.Lost > 0 {
		a.addLoss(f, budget)
	}
	if f.Settling || !rendering(f.State) {
		return
	}
	d := &a.d
	if d.Frames == 0 {
		d.Last, d.HeapLive = f.Frame, f.HeapLive
		d.ExactAllocs = f.ExactAllocs
	}
	d.First = f.Frame
	d.Frames++
	work := f.Update + f.Draw
	if a.work != nil {
		a.work = append(a.work, work)
	}
	// An application state transition limits catch-up to one tick by design.
	if f.Dropped > 0 && !f.DropInput.Transition {
		d.Dropped += f.Dropped
		d.DropFrames++
		a.pending = perf.Drop{Frame: f.Frame, Lost: f.Dropped, Ticks: f.Ticks, DropInput: f.DropInput}
	}
	if d.Frames == 1 || work > d.WorstWork {
		d.WorstSystem = f.TopSystem
		d.WorstFrame, d.WorstWork, d.WorstAllocBytes = f.Frame, work, f.AllocBytes
		d.WorstStage, d.StageTime = longestStage(f)
	}
	if budget > 0 && work > budget {
		d.OverBudget++
		// Preserve repeated simulation overruns even when a presentation
		// delay or a memory warning takes priority in the diagnosis.
		if f.Stages[core.FixedUpdate] > budget {
			d.FixedOverBudget++
		}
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

func longestStage(f *perf.FrameStats) (string, time.Duration) {
	var stage string
	var duration time.Duration
	for i, elapsed := range f.Stages {
		if elapsed > duration {
			stage, duration = core.Stage(i).String(), elapsed
		}
	}
	return stage, duration
}

const (
	clockInput = iota
	timeScale
	fpsLimit
	idleSleep
	afterDraw
	frameWork
	outsideWork
	dropKinds
)

func dropCheck(key int) (signal, next string) {
	switch key {
	case clockInput:
		return "clock_input", "Compare the supplied frame delta with the clock catch-up limit."
	case timeScale:
		return "time_scale", "Compare simulation speed with the maximum ticks per frame."
	case fpsLimit:
		return "fps_limit", "Compare the FPS cap with the simulation tick rate and catch-up limit."
	case idleSleep:
		return "idle", "Check on-demand drawing and the duration of idle sleeps."
	case afterDraw:
		return "after_draw", "Check presentation waits and event processing after the previous draw."
	case frameWork:
		return "frame_work", "Inspect the longest stage of the frame before the simulation loss."
	case outsideWork:
		return "outside_work", "Check waits and scheduling outside the update and draw stages."
	}
	return "", ""
}

// The clock consumes an interval at the start of the next update. Walking
// backwards pairs each loss with at most one earlier frame. Never bridge
// an eviction, a scene boundary, a hidden frame or a state change.
func (a *analysis) addLoss(f *perf.FrameStats, budget time.Duration) {
	loss := a.pending
	a.pending = perf.Drop{}
	if f != nil && !f.Settling && rendering(f.State) && f.Frame+1 == loss.Frame && f.Period > 0 {
		loss.Previous, loss.Period, loss.Work = f.Frame, f.Period, f.Update+f.Draw
		loss.Outside = max(f.Period-loss.Work, 0)
	} else {
		loss.Window = perf.WindowTiming{}
	}
	key := dropSignal(loss, budget)
	a.counts[key]++
	if loss.Lost > a.d.LargestDrop.Lost {
		if loss.Previous != 0 {
			loss.Stage, loss.StageTime = longestStage(f)
		}
		loss.Signal, _ = dropCheck(key)
		a.d.LargestDrop, a.largest = loss, key
	}
}

func dropSignal(d perf.Drop, budget time.Duration) int {
	w := d.Window
	switch {
	case d.Scale > 1 && d.Input == d.Accepted:
		return timeScale
	case d.Previous == 0:
		return clockInput
	case w.Limiter > w.Elapsed/2:
		return fpsLimit
	case w.Idle > w.Elapsed/2:
		return idleSleep
	case w.AfterDraw > w.Elapsed/2:
		return afterDraw
	case d.Period <= budget:
		return clockInput
	case d.Work > d.Outside && d.Work > budget:
		return frameWork
	default:
		return outsideWork
	}
}

// Finish a copy so a partial read cannot consume the oldest pending loss.
func (a analysis) finish(scene string, budget time.Duration, heapBudget uint64, mem gfx.MemoryStats) perf.Diagnosis {
	if a.pending.Lost > 0 {
		a.addLoss(nil, budget)
	}
	d := a.d
	d.Work = distribution(a.work)
	d.Scene, d.Budget, d.HeapBudget = scene, budget, heapBudget
	d.VRAM, d.VRAMBudget = mem.Total, mem.Budget
	// Prefer the most frequent observation. Break ties with the largest
	// loss when possible, then use the fixed order of the checks.
	var dropNext string
	key := a.largest
	if d.DropFrames > 0 {
		for i, n := range a.counts {
			if n > a.counts[key] {
				key = i
			}
		}
		d.DropSignal, dropNext = dropCheck(key)
		d.SignalFrames = a.counts[key]
	}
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
		d.Next = dropNext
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
