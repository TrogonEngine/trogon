package diagnostics

import (
	"context"
	"runtime/pprof"
	"runtime/trace"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/allocs"
)

// Profiler label keys set on the frame goroutine while a system runs, so a
// CPU profile splits the frame's time by plugin and system
// (go tool pprof -tagfocus, -tagroot).
const (
	LabelPlugin = "trogon.plugin"
	LabelSystem = "trogon.system"
)

// systemWatch is the plugin's core.SystemObserver. Around every system it
// sets the goroutine's profiler labels, and while a runtime/trace is
// recording it opens a trace region named after the system.
//
// Diag's own timing systems open and close the half and stage regions, so a
// region around one of them would not nest; they get labels but no region.
//
// With parallel systems (core.App.SetSystemWorkers) it is called for
// several systems at once, on different goroutines, never twice at once for
// one system. Its state is therefore kept per system, in slices sized in
// Init, when the schedule is final.
type systemWatch struct {
	now     func() time.Duration
	running []systemTimer
	self    string            // diag's plugin ID
	labels  []context.Context // by SystemCtx.ID; built on a system's first run
	regions []systemRegion    // by SystemCtx.ID
}

// systemRegion is the trace region open around one system, if any.
type systemRegion struct {
	region trace.Region
	open   bool // region was started
}

// size makes room for n systems. Init calls it before the first frame.
func (w *systemWatch) size(n int) {
	if n > len(w.labels) {
		w.labels = append(w.labels, make([]context.Context, n-len(w.labels))...)
	}
	if n > len(w.regions) {
		w.regions = append(w.regions, make([]systemRegion, n-len(w.regions))...)
	}
}

func (w *systemWatch) SystemStart(c *core.SystemCtx) {
	id := c.ID()
	if id >= len(w.labels) || id >= len(w.regions) {
		w.size(id + 1) // not sized yet: only before Init, when nothing runs in parallel
	}
	l := w.labels[id]
	if l == nil {
		plugin := c.Plugin()
		if plugin == "" {
			plugin = "-"
		}
		l = pprof.WithLabels(context.Background(), pprof.Labels(LabelPlugin, plugin, LabelSystem, c.System()))
		w.labels[id] = l
	}
	pprof.SetGoroutineLabels(l)
	if c.Plugin() != w.self && trace.IsEnabled() {
		// As in regionStack: copying the value lets the region outlive
		// this call, at one small allocation per region while tracing.
		r := &w.regions[id]
		r.region = *trace.StartRegion(context.Background(), c.System())
		r.open = true
	}
	if w.running != nil && c.Plugin() != w.self {
		s := &w.running[id]
		if s.name == "" {
			s.name, s.plugin, s.stage = c.System(), c.Plugin(), c.Stage().String()
		}
		s.start = w.now()
		s.before = allocs.Read()
	}
}

func (w *systemWatch) SystemEnd(c *core.SystemCtx) {
	if w.running != nil && c.Plugin() != w.self {
		s := &w.running[c.ID()]
		s.alloc.AddSince(s.before)
		end := w.now()
		elapsed := end - s.start
		s.total += elapsed
		s.calls++
		s.peak = max(s.peak, elapsed)
	}
	if r := &w.regions[c.ID()]; r.open {
		r.open = false
		r.region.End()
	}
	pprof.SetGoroutineLabels(context.Background())
}
