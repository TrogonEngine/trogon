package runtimeplay

import (
	"uuid"

	"github.com/trogonengine/trogon/foundation/diagnostics/sceneprofile"
)

// Sample describes a bounded interval of normal play. CPU is process
// time as a percentage of one core, independent of handler timings.
type Sample struct {
	TickNS    int64    `json:"sample_tick_ns,omitempty"`
	HandlerNS int64    `json:"sample_handler_ns,omitempty"`
	AfterTick *uint64  `json:"sample_after_tick,omitempty"`
	Seconds   float64  `json:"sample_seconds,omitempty"`
	CPU       *float64 `json:"sample_cpu_percent,omitempty"`
	Timed     uint64   `json:"timed_ticks"`
	Remaining int      `json:"remaining_ticks,omitempty"`
	Trigger   string   `json:"sample_trigger,omitempty"`
}

// LogicReport is an immutable summary for game history. Only the most
// expensive handlers are retained when a sample finishes.
type LogicReport struct {
	Next string `json:"next_check,omitempty"`
	Sample
	Scene string    `json:"scene"`
	Count int       `json:"timed_objects"`
	Top   []Handler `json:"top_objects"`
}

type Handler struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name,omitempty"`
	sceneprofile.LogicCost
}

// MemoryReport is the first memory warning in a scene visit, captured
// separately from the moving diagnosis. Rows include shared storage.
type MemoryReport struct {
	sceneprofile.Storage
	Scene    string                 `json:"scene"`
	Tick     uint64                 `json:"tick"`
	Status   string                 `json:"status"`
	RankBy   string                 `json:"rank_by"`
	SceneRAM uint64                 `json:"scene_ram_bytes"`
	Upload   uint64                 `json:"gpu_upload_bytes"`
	Missing  int                    `json:"unloaded_assets"`
	Count    int                    `json:"object_count"`
	Top      []sceneprofile.Object  `json:"top_objects"`
	Asset    *sceneprofile.Resource `json:"largest_asset,omitempty"`
}
