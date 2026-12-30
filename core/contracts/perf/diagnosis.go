package perf

import "time"

// DropInput records the clock's real delta before and after clamping.
// Window elapsed time can differ from Input because of display pacing.
type DropInput struct {
	Input      time.Duration `json:"input_ns"`
	Accepted   time.Duration `json:"accepted_ns"`
	Scale      float64       `json:"time_scale"`
	Limit      int           `json:"tick_limit"`
	Transition bool          `json:"transition,omitempty"`
	Window     WindowTiming  `json:"window,omitzero"`
}

// Drop describes the largest simulation loss in the current scene window.
// Previous is set only when the preceding active frame is also in the
// window. Its period and work are observations, not a cause of the loss.
type Drop struct {
	DropInput
	Frame     uint64        `json:"frame"`
	Lost      time.Duration `json:"lost_ns"`
	Ticks     int           `json:"ticks"`
	Signal    string        `json:"signal"`
	Previous  uint64        `json:"previous_frame,omitempty"`
	Period    time.Duration `json:"previous_period_ns,omitempty"`
	Work      time.Duration `json:"previous_work_ns,omitempty"`
	Outside   time.Duration `json:"outside_work_ns,omitempty"`
	Stage     string        `json:"previous_stage,omitempty"`
	StageTime time.Duration `json:"previous_stage_ns,omitempty"`
}

// Diagnosis summarizes the active frames retained for one scene. Work
// measures update plus draw. Host waits, including idle time, are excluded.
// Correlation with compilation or GC is evidence to check, not causation.
type Diagnosis struct {
	ExactAllocs      bool          `json:"exact_allocs,omitempty"`
	Work             Distribution  `json:"work,omitzero"`
	WorstSystem      SystemTime    `json:"worst_frame_system,omitzero"`
	Scene            string        `json:"scene,omitempty"`
	Status           string        `json:"status"`
	Next             string        `json:"next_check,omitempty"`
	Frames           int           `json:"frames"`
	First            uint64        `json:"first_frame,omitempty"`
	Last             uint64        `json:"last_frame,omitempty"`
	Budget           time.Duration `json:"budget_ns"`
	FixedOverBudget  int           `json:"fixed_over_budget_frames,omitempty"`
	OverBudget       int           `json:"over_budget_frames"`
	WorstFrame       uint64        `json:"worst_frame,omitempty"`
	WorstWork        time.Duration `json:"worst_work_ns"`
	WorstStage       string        `json:"worst_frame_stage,omitempty"`
	StageTime        time.Duration `json:"worst_frame_stage_ns,omitempty"`
	WorstAllocBytes  uint64        `json:"worst_frame_alloc_bytes,omitempty"`
	SlowWithCompiles int           `json:"slow_frames_with_compiles,omitempty"`
	SlowWithGC       int           `json:"slow_frames_with_gc_pauses,omitempty"`
	Dropped          time.Duration `json:"dropped_ns,omitempty"`
	DropFrames       int           `json:"drop_frames,omitempty"`
	DropSignal       string        `json:"drop_signal,omitempty"`
	SignalFrames     int           `json:"signal_frames,omitempty"`
	LargestDrop      Drop          `json:"largest_drop,omitzero"`
	HeapLive         uint64        `json:"heap_live_bytes,omitempty"`
	HeapBudget       uint64        `json:"heap_budget_bytes,omitempty"`
	HeapGrowth       uint64        `json:"heap_growth_bytes,omitempty"`
	VRAM             uint64        `json:"vram_bytes,omitempty"`
	VRAMBudget       uint64        `json:"vram_budget_bytes,omitempty"`
}
