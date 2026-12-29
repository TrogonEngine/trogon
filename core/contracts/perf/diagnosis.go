package perf

import "time"

// Diagnosis summarizes the active frames retained for one scene. Work
// measures update plus draw. Host waits, including idle time, are excluded.
// Correlation with compilation or GC is evidence to check, not causation.
type Diagnosis struct {
	Scene            string        `json:"scene,omitempty"`
	Status           string        `json:"status"`
	Next             string        `json:"next_check,omitempty"`
	Frames           int           `json:"frames"`
	First            uint64        `json:"first_frame,omitempty"`
	Last             uint64        `json:"last_frame,omitempty"`
	Budget           time.Duration `json:"budget_ns"`
	OverBudget       int           `json:"over_budget_frames"`
	WorstFrame       uint64        `json:"worst_frame,omitempty"`
	WorstWork        time.Duration `json:"worst_work_ns"`
	WorstStage       string        `json:"worst_frame_stage,omitempty"`
	StageTime        time.Duration `json:"worst_frame_stage_ns,omitempty"`
	WorstAllocBytes  uint64        `json:"worst_frame_alloc_bytes,omitempty"`
	SlowWithCompiles int           `json:"slow_frames_with_compiles,omitempty"`
	SlowWithGC       int           `json:"slow_frames_with_gc_pauses,omitempty"`
	Dropped          time.Duration `json:"dropped_ns,omitempty"`
	HeapLive         uint64        `json:"heap_live_bytes,omitempty"`
	HeapBudget       uint64        `json:"heap_budget_bytes,omitempty"`
	HeapGrowth       uint64        `json:"heap_growth_bytes,omitempty"`
	VRAM             uint64        `json:"vram_bytes,omitempty"`
	VRAMBudget       uint64        `json:"vram_budget_bytes,omitempty"`
}
