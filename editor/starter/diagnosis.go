package starter

import (
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/perf"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/diagnostics"
	"github.com/trogonengine/trogon/diagnostics/sceneprofile"
)

// A shared development session can inspect the engine in memory. Writing
// new hitch files and logging state transitions require -diagnose.
func withDiagnostics(rules []core.Plugin, fps int, reports bool) []core.Plugin {
	for _, plugin := range rules {
		if slices.Contains(plugin.Provides(), perf.CapStats) {
			return rules
		}
	}
	cfg := diagnostics.Config{HeapBudget: 512 << 20, HangLimit: -1}
	if fps > 0 {
		cfg.FrameBudget = time.Second / time.Duration(fps)
	}
	if !reports {
		cfg.HitchThreshold = -1
	}
	return append(rules, diagnostics.NewPlugin(cfg))
}

func (g *game) beginDiagnosis() {
	if src, ok := g.performance.(interface{ BeginScene(string) }); ok {
		src.BeginScene(g.scene)
	}
	g.lastStatus = ""
	g.memoryReported = false
	if g.monitor != nil {
		g.monitor.Diagnosis = nil
	}
}

func (g *game) refreshDiagnosis() {
	if g.performance == nil {
		return
	}
	d := g.performance.Stats().Diagnosis
	if d.Status == "" {
		return
	}
	if g.monitor != nil {
		g.monitor.Diagnosis = &d
	}
	if !g.diagnose || d.Status == "no_data" || d.Status == g.lastStatus {
		return
	}
	prior := g.lastStatus
	g.lastStatus = d.Status
	if d.Status == "ok" {
		if prior != "" {
			slog.Info("Game performance recovered", "scene", g.scene, "frame", d.Last)
		}
		return
	}
	slog.Warn("Game performance", "scene", g.scene, "status", d.Status,
		"slow_frames", d.OverBudget, "frames", d.Frames, "worst_frame", d.WorstFrame,
		"work", d.WorstWork, "stage", d.WorstStage, "slow_with_compiles", d.SlowWithCompiles,
		"slow_with_gc", d.SlowWithGC, "live_heap", d.HeapLive, "heap_budget", d.HeapBudget,
		"heap_growth", d.HeapGrowth, "vram", d.VRAM, "vram_budget", d.VRAMBudget, "check", d.Next)
	switch d.Status {
	case "heap_budget", "heap_growth", "vram_budget":
		if !g.memoryReported {
			g.reportMemory(d)
		}
	}
}

func (g *game) captureScene() (sceneprofile.Snapshot, error) {
	if g.world == nil || !g.world.Alive() {
		return sceneprofile.Snapshot{}, errors.New("no active game scene")
	}
	st, ok := world.StoreOf(g.world)
	if !ok {
		return sceneprofile.Snapshot{}, errors.New("the active scene has no store")
	}
	reg, _ := g.world.App().Resource[assets.Registry]()
	return sceneprofile.Capture(st, reg), nil
}

// One scan per scene visit, only with -diagnose and a memory warning.
// These are current estimates, not allocations attributed to a past frame.
func (g *game) reportMemory(d perf.Diagnosis) {
	start := time.Now()
	s, err := g.captureScene()
	if err != nil {
		slog.Warn("Scene memory unavailable", "scene", g.scene, "error", err)
		return
	}
	g.memoryReported = true
	key := "ram"
	if d.Status == "vram_budget" {
		key = "gpu"
	}
	slices.SortFunc(s.Objects, func(a, b sceneprofile.Object) int {
		return sceneprofile.Compare(&a, &b, key, false)
	})
	sceneprofile.SortAssets(s.Assets, key)
	slog.Warn("Scene memory estimate", "scene", g.scene, "status", d.Status, "rank_by", key,
		"objects", len(s.Objects), "ram_bytes", s.SceneRAM, "gpu_upload_bytes", s.UploadBytes,
		"unloaded_assets", s.MissingAssets, "scan_time", time.Since(start))
	for i, o := range s.Objects[:min(3, len(s.Objects))] {
		if key == "gpu" && o.GPU == 0 {
			break
		}
		slog.Info("Scene object estimate", "rank", i+1, "object", o.Name, "id", o.ID,
			"ram_bytes", o.RAM, "shared_ram_bytes", o.SharedRAM, "gpu_upload_bytes", o.GPU)
	}
	if len(s.Assets) > 0 {
		a := s.Assets[0]
		if !a.Missing && (key != "gpu" || a.GPU > 0) {
			slog.Info("Largest resident asset estimate", "name", a.Name, "id", a.Asset,
				"owners", a.Owners, "ram_bytes", a.RAM, "gpu_upload_bytes", a.GPU)
		}
	}
}
