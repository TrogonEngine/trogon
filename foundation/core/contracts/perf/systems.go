package perf

import "time"

// Distribution uses nearest ranks over actual frame samples. Durations
// include waits. They are not CPU times and parallel systems can overlap.
type Distribution struct {
	P50 time.Duration `json:"p50_ns"`
	P95 time.Duration `json:"p95_ns"`
	P99 time.Duration `json:"p99_ns"`
}

// SystemTime counts all invocations in one frame or in one window.
type SystemTime struct {
	Name     string        `json:"name"`
	Plugin   string        `json:"plugin"`
	Stage    string        `json:"stage"`
	Calls    int           `json:"calls"`
	Total    time.Duration `json:"total_ns"`
	PeakCall time.Duration `json:"peak_call_ns"`
}

// SystemCost measures a system over the frames where it ran. PerFrame
// uses the sum of its calls in each such frame, including catch-up ticks.
type SystemCost struct {
	SystemTime
	Allocs     uint64        `json:"allocs,omitempty"`
	AllocBytes uint64        `json:"alloc_bytes,omitempty"`
	Frames     int           `json:"frames_run"`
	PerFrame   Distribution  `json:"per_frame"`
	Peak       time.Duration `json:"peak_frame_ns"`
	PeakFrame  uint64        `json:"peak_frame"`
	OnWorst    time.Duration `json:"on_worst_frame_ns"`
}

// FrameWork is a point in a scene's timeline, oldest first. The system
// with the highest accumulated wall time is a lead, not a causal trace.
type FrameWork struct {
	Frame  uint64        `json:"frame"`
	Work   time.Duration `json:"work_ns"`
	Period time.Duration `json:"period_ns"`
	Ticks  int           `json:"ticks"`
	Allocs uint64        `json:"allocs"`
	Bytes  uint64        `json:"alloc_bytes"`
	Pauses uint32        `json:"gc_pauses"`
	Top    SystemTime    `json:"top_system,omitzero"`
}

// SystemProfile is a snapshot of a scene's active frames. The caller
// owns both slices. Each element uses the same frame range as Diagnosis.
type SystemProfile struct {
	Diagnosis Diagnosis    `json:"diagnosis"`
	Systems   []SystemCost `json:"systems"`
	Frames    []FrameWork  `json:"frames"`
}

// SystemSource is an optional extension to Source. Nil means timings
// were not enabled. Creating the snapshot allocates only on demand.
type SystemSource interface{ SystemProfile() *SystemProfile }
