// Package perf is the contract for frame statistics: the data behind the
// agent API's perf.stats and perf.hitch queries (blueprint §10) and the
// figures §1, §4.3 and §6 ask to be reported.
//
// A diagnostics plugin (plugins/diag) provides [CapStats] and stores a
// [Source] resource. Other plugins, such as the agent API, read the stats
// through that interface without importing the provider.
//
// Every type here is plain data with JSON tags, so a value can be returned
// from Go or serialised as is. Durations are in nanoseconds.
package perf

import (
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// CapStats is provided by the plugin that collects frame statistics. The
// provider stores a [Source] resource.
const CapStats core.Capability = "perf.stats"

// StageCount is the number of frame stages, the length of
// [FrameStats.Stages]. Index the array with a [core.Stage].
const StageCount = 6

// FrameStats describes one frame: an update half and the draw halves that
// followed it before the next update half.
type FrameStats struct {
	ExactAllocs bool       `json:"exact_allocs,omitempty"`
	TopSystem   SystemTime `json:"top_system,omitzero"`
	// Frame is the frame's number, as in [core.FrameTime.Frame].
	Frame uint64 `json:"frame"`
	// State is the application state at the end of the update half.
	State core.AppState `json:"state"`
	// Settling is set when the application state changed during the frame.
	// Such a frame is never counted as a hitch.
	Settling bool `json:"settling,omitempty"`
	// Hitch is set when the frame took longer than the hitch threshold.
	Hitch bool `json:"hitch,omitempty"`

	// Start is when the update half began, measured from the start of the
	// run.
	Start time.Duration `json:"start_ns"`
	// Period is the time from the start of this update half to the start
	// of the next one: the frame time a player sees.
	Period time.Duration `json:"period_ns"`
	// Update is the time spent in the update half, from its first PreUpdate
	// system to its last PostUpdate system.
	Update time.Duration `json:"update_ns"`
	// Draw is the time spent in draw halves, from the first Render system
	// to the last PostRender system, summed over the frame's draw halves.
	Draw time.Duration `json:"draw_ns"`
	// DrawHalves is the number of draw halves that ran.
	DrawHalves uint32 `json:"draw_halves"`
	// Stages is the time spent in each stage. FixedUpdate is the sum over
	// the frame's ticks.
	Stages [StageCount]time.Duration `json:"stages_ns"`

	// Ticks is the number of FixedUpdate ticks the frame ran.
	Ticks int `json:"ticks"`
	// Dropped is the simulation time the clock dropped in this frame
	// instead of catching up (see [core.Clock.Dropped]).
	Dropped time.Duration `json:"dropped_ns"`
	// DropInput describes the clock advance only when time was dropped.
	DropInput DropInput `json:"drop_input,omitzero"`

	// Allocs and AllocBytes are the heap objects and bytes allocated by the
	// whole process during the frame period. Unless exact counting is on,
	// they come from runtime/metrics, which counts small objects in whole
	// spans, so one frame's figure is lumpy; the average over many frames
	// is right.
	Allocs     uint64 `json:"allocs"`
	AllocBytes uint64 `json:"alloc_bytes"`
	// HeapLive is the live heap at the most recent completed collection.
	HeapLive uint64 `json:"heap_live_bytes,omitempty"`
	// UI counters cover packet preparation and overlay submission. Like
	// Allocs, they include concurrent work. Zero samples means unmeasured.
	UISamples int    `json:"ui_samples"`
	UIAllocs  uint64 `json:"ui_allocs"`
	UIBytes   uint64 `json:"ui_bytes"`
	// GCCycles is the number of garbage collections that finished during
	// the frame period.
	GCCycles uint32 `json:"gc_cycles"`
	// GCPauses is the number of stop-the-world pauses for the collector
	// during the frame period, and GCPauseMax the upper bound of the
	// longest one's histogram bucket.
	GCPauses   uint32        `json:"gc_pauses"`
	GCPauseMax time.Duration `json:"gc_pause_max_ns"`

	// Render counters for this frame's draw halves: deltas of
	// [gfx.RenderStats].
	Draws     uint64 `json:"draws"`
	Instances uint64 `json:"instances"`
	Submits   uint64 `json:"submits"`
	// DriverCalls counts the encoder calls made to the GPU driver.
	DriverCalls uint64 `json:"driver_calls"`
	// PipelineCompiles counts pipelines compiled inside the frame; each is
	// a likely hitch.
	PipelineCompiles uint64 `json:"pipeline_compiles"`
}

// Window summarises the frames held in the recorder's ring.
type Window struct {
	Frames      int           `json:"frames"`
	PeriodAvg   time.Duration `json:"period_avg_ns"`
	PeriodMax   time.Duration `json:"period_max_ns"`
	UpdateAvg   time.Duration `json:"update_avg_ns"`
	UpdateMax   time.Duration `json:"update_max_ns"`
	DrawAvg     time.Duration `json:"draw_avg_ns"`
	DrawMax     time.Duration `json:"draw_max_ns"`
	AllocsAvg   float64       `json:"allocs_avg"`
	BytesAvg    float64       `json:"alloc_bytes_avg"`
	UIFrames    int           `json:"ui_frames"`
	UIAllocsAvg float64       `json:"ui_allocs_avg"`
	UIBytesAvg  float64       `json:"ui_bytes_avg"`
	DrawsAvg    float64       `json:"draws_avg"`
	TicksTotal  int           `json:"ticks"`
	Hitches     int           `json:"hitches"`
}

// Stats is the reply to perf.stats: totals for the run, a summary of the
// recent frames and the last frame in full.
type Stats struct {
	// Diagnosis summarizes active frames in the current scene.
	Diagnosis Diagnosis `json:"diagnosis"`
	// InputPresentP99 bounds the time from the oldest consumed event per
	// image to the first update after presentation, over at most 1024 images.
	InputPresentP99     time.Duration `json:"input_present_upper_p99_ns"`
	InputPresentSamples int           `json:"input_present_samples"`
	// Frames is the number of frames recorded so far.
	Frames uint64 `json:"frames"`
	// Tick is the last simulated tick and TickRate the ticks per second.
	Tick     uint64 `json:"tick"`
	TickRate int    `json:"tick_rate"`
	// Dropped is the total simulation time dropped, DroppedTicks the same
	// in whole ticks, and Drops the number of frames that dropped time.
	Dropped      time.Duration `json:"dropped_ns"`
	DroppedTicks uint64        `json:"dropped_ticks"`
	Drops        uint64        `json:"drops"`

	// FrameBudget is the frame time the run aims for, and HitchThreshold
	// the frame time above which a frame counts as a hitch.
	FrameBudget    time.Duration `json:"frame_budget_ns"`
	HitchThreshold time.Duration `json:"hitch_threshold_ns"`
	// Hitches counts hitch frames; HitchReports counts the reports written
	// for them, and LastHitchReport is the path of the newest one (the
	// perf.hitch query), with LastHitchTrace its runtime trace, if any.
	Hitches         uint64 `json:"hitches"`
	HitchReports    uint64 `json:"hitch_reports"`
	LastHitchReport string `json:"last_hitch_report,omitempty"`
	LastHitchTrace  string `json:"last_hitch_trace,omitempty"`
	// Hangs counts frames the watchdog reported as hung.
	Hangs uint64 `json:"hangs"`
	// Stalls counts the times the host went longer than the stall limit
	// without starting a frame half while the App was active or
	// unfocused (a blocked present, say); zero when the check is off.
	Stalls uint64 `json:"stalls"`

	// Runtime figures from runtime/metrics, read when Stats is called.
	HeapLive        uint64        `json:"heap_live_bytes"`
	Goroutines      uint64        `json:"goroutines"`
	GCCycles        uint64        `json:"gc_cycles"`
	GCPauseP99      time.Duration `json:"gc_pause_p99_ns"`
	SchedLatencyP99 time.Duration `json:"sched_latency_p99_ns"`

	// Recent summarises the frames in the recorder's ring, and Last is the
	// newest of them.
	Recent Window     `json:"recent"`
	Last   FrameStats `json:"last"`

	// Render is the renderer's latest counters, if a renderer is present.
	Render gfx.RenderStats `json:"render"`
}

// Source serves frame statistics. Its methods are safe to call from any
// goroutine.
type Source interface {
	// Stats returns the current statistics.
	Stats() Stats
	// Frames appends the recorded frames to dst, oldest first, and returns
	// the extended slice.
	Frames(dst []FrameStats) []FrameStats
}

// WindowTiming covers the interval the host passes to the frame clock.
// AfterDraw runs from the end of the previous presented draw callback to
// the next update, before any new FPS cap wait. It includes the event loop.
type WindowTiming struct {
	Elapsed   time.Duration `json:"elapsed_ns"`
	AfterDraw time.Duration `json:"after_draw_ns,omitempty"`
	Limiter   time.Duration `json:"limiter_ns,omitempty"`
	Idle      time.Duration `json:"idle_ns,omitempty"`
}

// PacingRecorder is an optional extension of Source. A serial window
// driver records a sample immediately before its matching FrameUpdate.
type PacingRecorder interface {
	RecordPacing(WindowTiming)
}

// InputPresenter receives one sample per input-bearing image from the host.
type InputPresenter interface {
	RecordInputPresent(upperBound time.Duration)
}
