package agent

import (
	"encoding/json"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
)

// Performance (blueprint §10 "perf.stats" and "perf.hitch", M5.1): what
// the host's diagnostics plugin measured ([perf.Source]). A host without
// one answers both with not_found.
const (
	// MethodPerfStats returns the frame statistics and engine counters.
	MethodPerfStats = "perf.stats"
	// MethodPerfHitch returns the report and the execution trace saved
	// around the last frame hitch.
	MethodPerfHitch = "perf.hitch"
)

// perfMethods are the methods this file adds; [Methods] lists them.
func perfMethods() []MethodInfo {
	return []MethodInfo{
		{MethodPerfStats, AccessRead, false, "Frame times, ticks, allocations, GC, draw and memory counters of the running engine; frames: n adds the newest n frames."},
		{MethodPerfHitch, AccessRead, false, "The report saved around the last frame hitch; with trace: true its execution trace (go tool trace), in chunks."},
	}
}

// PerfStatsParams are perf.stats' parameters.
type PerfStatsParams struct {
	// Frames is how many of the newest recorded frames to return in full,
	// at most 300; 0 returns none (Stats.Last is always there).
	Frames int `json:"frames,omitempty"`
}

// EngineStats are counters kept outside the frame statistics.
type EngineStats struct {
	// Worlds is the number of live worlds and Entities of the entities in
	// them.
	Worlds   int `json:"worlds"`
	Entities int `json:"entities"`
	// Texts is the size of the process's table of interned strings, which
	// only grows.
	Texts int `json:"texts"`
	// PendingLoads is the number of assets still loading, and VRAM the GPU
	// memory account; absent without an asset registry.
	PendingLoads *int              `json:"pending_loads,omitempty"`
	VRAM         *assets.VRAMStats `json:"vram,omitempty"`
}

// PerfStatsResult is perf.stats' result. The report and trace of the last
// hitch are named by file name, without a directory; perf.hitch reads
// them.
type PerfStatsResult struct {
	Stats perf.Stats `json:"stats"`
	// Frames are the frames asked for, oldest first.
	Frames []perf.FrameStats `json:"frames,omitempty"`
	Engine EngineStats       `json:"engine"`
	Meta
}

// PerfHitchParams are perf.hitch's parameters.
type PerfHitchParams struct {
	// Report is the name a previous answer gave: if a newer hitch has
	// replaced it, the call gets conflict. Send it with every chunk of a
	// trace after the first. Empty means the last hitch.
	Report string `json:"report,omitempty"`
	// Trace asks for the execution trace instead of the report.
	Trace bool `json:"trace,omitempty"`
	// Offset is where in the trace the chunk starts, and Limit its most
	// bytes; 0 means as many as fit in an answer, 1 MiB at most.
	Offset int64 `json:"offset,omitempty"`
	Limit  int   `json:"limit,omitempty"`
}

// PerfHitchResult is perf.hitch's result.
type PerfHitchResult struct {
	Name string `json:"name"` // the report's file name
	// Report is the diagnostics plugin's report: the frames before the
	// hitch and the hitch frame, last. Absent when the trace was asked
	// for.
	Report json.RawMessage `json:"report,omitempty"`
	// TraceBytes is the size of the trace saved with the report; 0 when
	// there is none (the flight recorder was off).
	TraceBytes int64 `json:"trace_bytes"`
	// Trace is the chunk of the trace at Offset, base64 in JSON. Continue
	// at NextOffset, which is absent after the last chunk.
	Trace      []byte `json:"trace,omitempty"`
	Offset     int64  `json:"offset,omitempty"`
	NextOffset int64  `json:"next_offset,omitempty"`
	Meta
}
