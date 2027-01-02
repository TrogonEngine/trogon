package sceneprofile

import (
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/allocs"
)

// LogicCost measures elapsed time in an object's graph and script handlers.
// Totals cover the observed ticks. Peaks are individual handler calls.
type LogicCost struct {
	HandlerAllocs     uint64 `json:"handler_allocs,omitempty"`
	HandlerAllocBytes uint64 `json:"handler_alloc_bytes,omitempty"`
	LogicNS           int64  `json:"logic_ns,omitempty"`
	ScriptNS          int64  `json:"script_ns,omitempty"`
	LogicCalls        int    `json:"logic_calls,omitempty"`
	ScriptCalls       int    `json:"script_calls,omitempty"`
	LogicPeakNS       int64  `json:"logic_peak_ns,omitempty"`
	ScriptPeakNS      int64  `json:"script_peak_ns,omitempty"`
}

// Timings associates costs with stable IDs, including objects created
// during a sample. Create a fresh map per sample on the frame thread.
type Timings map[uuid.UUID]*LogicCost

// Observer returns a synchronous BeginProfile callback for a graph runner
// or script bindings. Serial handlers reuse the same end function. Only
// the first observation of an ID needs counter storage.
func (t Timings) Observer(script bool) func(uuid.UUID) func() {
	var cost *LogicCost
	var start time.Time
	var before allocs.Snapshot
	end := func() {
		if allocs.Enabled {
			n, b := allocs.Read().Since(before)
			cost.HandlerAllocs += n
			cost.HandlerAllocBytes += b
		}
		ns := time.Since(start).Nanoseconds()
		if script {
			cost.ScriptNS += ns
			cost.ScriptCalls++
			cost.ScriptPeakNS = max(cost.ScriptPeakNS, ns)
		} else {
			cost.LogicNS += ns
			cost.LogicCalls++
			cost.LogicPeakNS = max(cost.LogicPeakNS, ns)
		}
	}
	return func(id uuid.UUID) func() {
		cost = t[id]
		if cost == nil {
			cost = new(LogicCost)
			t[id] = cost
		}
		start = time.Now()
		before = allocs.Read()
		return end
	}
}

// Apply copies timing values to the current rows. Filtering and sorting a
// report can never mutate a running measurement.
func (t Timings) Apply(objects []Object) {
	for i := range objects {
		o := &objects[i]
		o.LogicCost = LogicCost{}
		if c := t[o.ID]; c != nil {
			o.LogicCost = *c
		}
	}
}
