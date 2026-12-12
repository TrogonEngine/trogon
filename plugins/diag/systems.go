package diag

import (
	"context"
	"runtime/pprof"
	"runtime/trace"

	"github.com/trogonengine/trogon/core"
)

// Profiler label keys set on the frame goroutine while a system runs, so a
// CPU profile splits the frame's time by plugin and system
// (go tool pprof -tagfocus, -tagroot).
const (
	LabelPlugin = "god3.plugin"
	LabelSystem = "god3.system"
)

// systemWatch is the plugin's core.SystemObserver. Around every system it
// sets the goroutine's profiler labels, and while a runtime/trace is
// recording it opens a trace region named after the system.
//
// Diag's own timing systems open and close the half and stage regions, so a
// region around one of them would not nest; they get labels but no region.
type systemWatch struct {
	self   string            // diag's plugin ID
	labels []context.Context // by SystemCtx.ID; built on a system's first run
	region trace.Region
	open   bool // region was started
}

func (w *systemWatch) SystemStart(c *core.SystemCtx) {
	id := c.ID()
	if id >= len(w.labels) {
		w.labels = append(w.labels, make([]context.Context, id+1-len(w.labels))...)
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
		w.region = *trace.StartRegion(context.Background(), c.System())
		w.open = true
	}
}

func (w *systemWatch) SystemEnd(*core.SystemCtx) {
	if w.open {
		w.open = false
		w.region.End()
	}
	pprof.SetGoroutineLabels(context.Background())
}
