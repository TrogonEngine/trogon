package runtimeplay

import (
	"math"
	"runtime"
	"runtime/metrics"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/allocs"
)

// RuntimeUsage covers the process lifetime, independently of scene resets.
type RuntimeUsage struct {
	Version            string         `json:"version"`
	Goroutines         int            `json:"goroutines"`
	Procs              int            `json:"gomaxprocs"`
	HeapGoal           uint64         `json:"heap_goal_bytes"`
	AssistSeconds      float64        `json:"gc_assist_cpu_seconds"`
	SchedulerP99       uint64         `json:"scheduler_p99_upper_ns,omitempty"`
	GCPauseP99         uint64         `json:"gc_pause_p99_upper_ns,omitempty"`
	AllocationTracking bool           `json:"allocation_tracking"`
	Spans              uint64         `json:"idle_swept_spans,omitempty"`
	Pages              uint64         `json:"idle_freed_pages,omitempty"`
	Locked             *LockedWakeups `json:"locked_wakeups,omitempty"`
}

type LockedWakeups struct {
	Mode     uint64 `json:"mode"`
	Direct   uint64 `json:"direct"`
	Fallback uint64 `json:"fallback"`
}

func readRuntimeUsage() RuntimeUsage {
	out := RuntimeUsage{Version: runtime.Version(), Goroutines: runtime.NumGoroutine(), Procs: runtime.GOMAXPROCS(0), AllocationTracking: allocs.Enabled}
	out.Spans, out.Pages = core.FrameSweepStats()
	var samples = []metrics.Sample{
		{Name: "/gc/heap/goal:bytes"},
		{Name: "/cpu/classes/gc/mark/assist:cpu-seconds"},
		{Name: "/sched/latencies:seconds"},
		{Name: "/sched/pauses/total/gc:seconds"},
		{Name: "/sched/trogon/locked/mode:mode"},
		{Name: "/sched/trogon/locked/direct:events"},
		{Name: "/sched/trogon/locked/fallback:events"},
	}
	metrics.Read(samples)
	out.HeapGoal = samples[0].Value.Uint64()
	out.AssistSeconds = samples[1].Value.Float64()
	out.SchedulerP99 = p99UpperNS(samples[2].Value.Float64Histogram())
	out.GCPauseP99 = p99UpperNS(samples[3].Value.Float64Histogram())
	if samples[4].Value.Kind() == metrics.KindUint64 && samples[5].Value.Kind() == metrics.KindUint64 && samples[6].Value.Kind() == metrics.KindUint64 {
		out.Locked = &LockedWakeups{Mode: samples[4].Value.Uint64(), Direct: samples[5].Value.Uint64(), Fallback: samples[6].Value.Uint64()}
	}
	return out
}

// The last bucket can be unbounded. Omit it rather than inventing a limit.
func p99UpperNS(h *metrics.Float64Histogram) uint64 {
	var total uint64
	for _, n := range h.Counts {
		total += n
	}
	if total == 0 {
		return 0
	}
	rank := total - total/100
	for i, n := range h.Counts {
		if n >= rank {
			ns := math.Ceil(h.Buckets[i+1] * 1e9)
			if ns > 0 && ns < math.MaxUint64 {
				return uint64(ns)
			}
			return 0
		}
		rank -= n
	}
	return 0
}
