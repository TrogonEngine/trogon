package runtimeplay

import "runtime/metrics"

// ProcessUsage covers the whole host, including memory outside the current scene.
type ProcessUsage struct {
	HeapBytes   uint64 `json:"heap_bytes"`
	HeapObjects uint64 `json:"heap_objects"`
	GCCycles    uint64 `json:"gc_cycles"`
	RSSBytes    uint64 `json:"rss_bytes,omitempty"`
}

func ReadProcessUsage() ProcessUsage {
	mem := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/gc/heap/objects:objects"}, {Name: "/gc/cycles/total:gc-cycles"}}
	metrics.Read(mem)
	rss := processRSS()
	return ProcessUsage{HeapBytes: mem[0].Value.Uint64(), HeapObjects: mem[1].Value.Uint64(), GCCycles: mem[2].Value.Uint64(), RSSBytes: rss}
}
