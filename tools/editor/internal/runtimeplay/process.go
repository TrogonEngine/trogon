package runtimeplay

import "runtime"

// ProcessUsage covers the whole host, including memory outside the current scene.
type ProcessUsage struct {
	Runtime     RuntimeUsage `json:"go_runtime"`
	HeapBytes   uint64       `json:"heap_bytes"`
	HeapObjects uint64       `json:"heap_objects"`
	GCCycles    uint64       `json:"gc_cycles"`
	RSSBytes    uint64       `json:"rss_bytes,omitempty"`
}

func ReadProcessUsage() ProcessUsage {
	// This is an explicit, on-demand snapshot. Flush the runtime's local
	// counters rather than using the inexpensive periodic heap samples.
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	return ProcessUsage{Runtime: readRuntimeUsage(), HeapBytes: mem.HeapAlloc, HeapObjects: mem.HeapObjects, GCCycles: uint64(mem.NumGC), RSSBytes: processRSS()}
}
