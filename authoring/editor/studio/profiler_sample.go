package studio

import (
	"encoding/json"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/internal/runtimeplay"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
	"github.com/trogonengine/trogon/foundation/diagnostics/sceneprofile"
)

// Scene data, OS process measurements and GPU memory accounting are
// different scopes. Never add them together or treat upload bytes as VRAM.
type usageReport struct {
	Systems   []perf.SystemCost `json:"systems,omitempty"`
	Frames    []perf.FrameWork  `json:"frame_timeline,omitempty"`
	Diagnosis *perf.Diagnosis   `json:"diagnosis,omitempty"`
	Scene     string            `json:"scene"`
	Captured  time.Time         `json:"captured"`
	InPlay    bool              `json:"in_play"`
	sceneprofile.Snapshot
	Changes                  *sceneprofile.Changes `json:"changes,omitempty"`
	RAMChange                *int64                `json:"ram_change_bytes,omitempty"`
	runtimeplay.ProcessUsage `json:"studio_process"`
	ProcessCPUPercent        *float64     `json:"sample_cpu_percent,omitempty"`
	SampleSeconds            float64      `json:"sample_seconds"`
	Ticks                    uint64       `json:"timed_ticks"`
	Renderer                 *renderUsage `json:"renderer,omitempty"`
}

type frameCounts struct {
	Frames    uint64 `json:"frames"`
	Draws     uint64 `json:"draws"`
	Instances uint64 `json:"instances"`
}

type renderUsage struct {
	VRAMBytes       uint64 `json:"device_vram_bytes"`
	BudgetBytes     uint64 `json:"device_vram_budget_bytes"`
	MeshBytes       uint64 `json:"mesh_bytes"`
	TextureBytes    uint64 `json:"texture_bytes"`
	TargetBytes     uint64 `json:"target_bytes"`
	ShadowBytes     uint64 `json:"shadow_bytes"`
	HeapBytes       uint64 `json:"device_heap_bytes"`
	HeapBudgetBytes uint64 `json:"device_heap_budget_bytes"`
	DroppedMips     uint64 `json:"dropped_mips"`
	OverBudget      uint64 `json:"over_budget"`
	frameCounts     `json:"sample_render"`
}

type usageSample struct {
	report                   usageReport
	timings                  sceneprofile.Timings
	start                    time.Time
	cpu                      time.Duration
	frames, draws, instances uint64
	finishPlay               func()
}

func readRenderUsage(e *studio) *renderUsage {
	renderer, ok := e.graphics.(interface{ Stats() gfx.RenderStats })
	if !ok {
		return nil
	}
	s := renderer.Stats()
	mem := s.Memory
	return &renderUsage{
		VRAMBytes: mem.Total, BudgetBytes: mem.Budget, MeshBytes: mem.Live[gfx.MemMesh],
		TextureBytes: mem.Live[gfx.MemTexture], TargetBytes: mem.Live[gfx.MemRenderTarget], ShadowBytes: mem.Live[gfx.MemShadow],
		HeapBytes: s.Device.HeapUsage, HeapBudgetBytes: s.Device.HeapBudget,
		DroppedMips: mem.DroppedMips, OverBudget: mem.OverBudget,
		frameCounts: frameCounts{Frames: s.Frames, Draws: s.Draws, Instances: s.Instances},
	}
}

func newUsageSample(e *studio) *usageSample {
	s := &usageSample{}
	r := &s.report
	r.Captured = time.Now()
	r.Scene = e.scene.Path
	r.InPlay = e.play != nil
	if src, ok := e.performance.(perf.SystemSource); ok {
		if profile := src.SystemProfile(); profile != nil && profile.Diagnosis.Scene == r.Scene {
			r.Diagnosis = &profile.Diagnosis
			r.Systems, r.Frames = profile.Systems, profile.Frames
		}
	}
	if r.Diagnosis == nil {
		r.Diagnosis = e.diagnosis()
	}
	r.ProcessUsage = runtimeplay.ReadProcessUsage()
	r.Snapshot = measureObjects(e.store(), e.nodes, e.view.meshes.reg)
	if r.InPlay {
		s.observePlay(e.play)
	}
	s.startCounters(e)
	return s
}

func (s *usageSample) startCounters(e *studio) {
	if g := readRenderUsage(e); g != nil {
		s.frames, s.draws, s.instances = g.Frames, g.Draws, g.Instances
		g.Frames, g.Draws, g.Instances = 0, 0, 0
		s.report.Renderer = g
	}
	s.cpu = runtimeplay.ProcessCPU()
	s.start = time.Now()
}

// Only observe normal ticks. Opening the report never steps or unpauses Play.
func (s *usageSample) observePlay(play *project.Preview) {
	s.timings = make(sceneprofile.Timings)
	first := play.Tick
	graphs, scripts := play.Graphs, play.Scripts
	if graphs != nil && graphs.BeginProfile == nil {
		graphs.BeginProfile = s.timings.Observer(false)
	} else {
		graphs = nil
	}
	if scripts != nil && scripts.BeginProfile == nil {
		scripts.BeginProfile = s.timings.Observer(true)
	} else {
		scripts = nil
	}
	s.finishPlay = func() {
		s.timings.Apply(s.report.Objects)
		if graphs != nil {
			graphs.BeginProfile = nil
		}
		if scripts != nil {
			scripts.BeginProfile = nil
		}
		if play.Tick >= first {
			s.report.Ticks = play.Tick - first
		}
	}
}

func (s *usageSample) finish(e *studio, now time.Time) {
	if s.start.IsZero() {
		return
	}
	if s.finishPlay != nil {
		s.finishPlay()
		s.finishPlay = nil
	}
	r := &s.report
	r.SampleSeconds = max(0, now.Sub(s.start).Seconds())
	cpu := runtimeplay.ProcessCPU()
	if s.cpu >= 0 && cpu >= s.cpu && r.SampleSeconds >= 0.1 {
		percent := 100 * (cpu - s.cpu).Seconds() / r.SampleSeconds
		r.ProcessCPUPercent = &percent
	}
	if g := readRenderUsage(e); g != nil && r.Renderer != nil && g.Frames >= s.frames && g.Draws >= s.draws && g.Instances >= s.instances {
		g.Frames -= s.frames
		g.Draws -= s.draws
		g.Instances -= s.instances
		r.Renderer = g
	}
	s.start = time.Time{}
}

func (r *usageReport) copy(e *studio) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return e.win.ClipboardWrite(string(data))
}
