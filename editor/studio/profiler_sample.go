package studio

import (
	"encoding/json"
	"runtime/metrics"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/editor/project"
)

// Scene estimates, OS process measurements and GPU memory accounting are
// different scopes. Never add them together or treat upload bytes as VRAM.
type usageReport struct {
	Scene             string        `json:"scene"`
	Captured          time.Time     `json:"captured"`
	InPlay            bool          `json:"in_play"`
	Objects           []objectUsage `json:"objects"`
	Assets            []profileItem `json:"assets"`
	SceneRAM          uint64        `json:"scene_ram_bytes"`
	RAMChange         *int64        `json:"ram_change_bytes,omitempty"`
	UploadBytes       uint64        `json:"gpu_upload_bytes"`
	Triangles         int           `json:"triangles"`
	MissingAssets     int           `json:"unloaded_assets"`
	processUsage      `json:"studio_process"`
	ProcessCPUPercent *float64     `json:"sample_cpu_percent,omitempty"`
	SampleSeconds     float64      `json:"sample_seconds"`
	Ticks             uint64       `json:"timed_ticks"`
	Renderer          *renderUsage `json:"renderer,omitempty"`
}

type processUsage struct {
	HeapBytes   uint64 `json:"heap_bytes"`
	HeapObjects uint64 `json:"heap_objects"`
	GCCycles    uint64 `json:"gc_cycles"`
	RSSBytes    uint64 `json:"rss_bytes,omitempty"`
}

func readProcessUsage() processUsage {
	mem := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/gc/heap/objects:objects"}, {Name: "/gc/cycles/total:gc-cycles"}}
	metrics.Read(mem)
	rss, _ := studioProcessUsage()
	return processUsage{HeapBytes: mem[0].Value.Uint64(), HeapObjects: mem[1].Value.Uint64(), GCCycles: mem[2].Value.Uint64(), RSSBytes: rss}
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
	r.processUsage = readProcessUsage()
	r.Objects = measureObjects(e.store(), e.nodes, e.view.meshes.reg)
	r.summarize()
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
	_, s.cpu = studioProcessUsage()
	s.start = time.Now()
}

// Preview handlers run serially. Reuse the end callback across all objects
// so timing never allocates per tick or reads clocks in simulation code.
func usageTimer(objects map[uuid.UUID]*objectUsage, script bool) func(uuid.UUID) func() {
	var current *objectUsage
	var start time.Time
	end := func() {
		elapsed := time.Since(start).Nanoseconds()
		if current == nil {
			return
		}
		if script {
			current.ScriptNS += elapsed
			current.ScriptCalls++
		} else {
			current.LogicNS += elapsed
			current.LogicCalls++
		}
	}
	return func(id uuid.UUID) func() {
		current = objects[id]
		start = time.Now()
		return end
	}
}

// Only observe normal ticks. Opening the report never steps or unpauses Play.
func (s *usageSample) observePlay(play *project.Preview) {
	objects := make(map[uuid.UUID]*objectUsage, len(s.report.Objects))
	for i := range s.report.Objects {
		o := &s.report.Objects[i]
		objects[o.ID] = o
	}
	first := play.Tick
	graphs, scripts := play.Graphs, play.Scripts
	if graphs != nil && graphs.BeginProfile == nil {
		graphs.BeginProfile = usageTimer(objects, false)
	} else {
		graphs = nil
	}
	if scripts != nil && scripts.BeginProfile == nil {
		scripts.BeginProfile = usageTimer(objects, true)
	} else {
		scripts = nil
	}
	s.finishPlay = func() {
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
	_, cpu := studioProcessUsage()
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
