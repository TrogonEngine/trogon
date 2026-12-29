package starter

import (
	"log/slog"
	"slices"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/perf"
	"github.com/trogonengine/trogon/diagnostics"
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
		"work", d.WorstWork, "stage", d.WorstStage, "live_heap", d.HeapLive, "vram", d.VRAM, "check", d.Next)
}
