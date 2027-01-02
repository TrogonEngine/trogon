package starter

import (
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/internal/runtimeplay"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/diagnostics"
	"github.com/trogonengine/trogon/foundation/diagnostics/sceneprofile"
	"github.com/trogonengine/trogon/graphics/render/window"
)

type startupProbe struct {
	opened, drive time.Time
	firstPreview  time.Time
	status        string
	complete      bool
}

// recordPreview measures the child process through readback. A frame
// returned to Studio may still be missing draws during pipeline warmup.
func (g *game) recordPreview(now time.Time, complete bool) {
	p := g.probe
	if p == nil || g.generation == 0 && !complete && !p.firstPreview.IsZero() {
		return
	}
	s := &runtimeplay.Startup{Scene: g.first, Preview: true, ProjectSetup: p.drive.Sub(p.opened)}
	if g.generation != 0 {
		s.Status = "interrupted"
		s.NextCheck = "The launch scene changed or was restored before its first complete image."
		g.probe = nil
	} else {
		if p.firstPreview.IsZero() {
			p.firstPreview = now
		}
		if complete {
			s.Status = "complete"
			s.ScenePresent = now.Sub(p.opened)
			g.probe = nil
		} else {
			s.Status = "first_image"
			s.NextCheck = "Check pending pipelines and asset uploads before measuring the scene."
		}
	}
	if !p.firstPreview.IsZero() {
		s.FirstPresent = p.firstPreview.Sub(p.opened)
	}
	if g.monitor != nil {
		g.monitor.Startup = s
	}
	if g.diagnose {
		slog.Info("Game preview startup", "scene", s.Scene, "status", s.Status,
			"first_image", s.FirstPresent, "complete_scene", s.ScenePresent)
	}
}

// Point to the largest interval without attributing a display wait to the
// GPU. The residual also includes the event loop and any initial simulation.
func startupCheck(s *runtimeplay.Startup) (stage, check string) {
	longest := s.FirstPresent - s.ProjectSetup - s.WindowSetup - s.AppStart - s.ScreenPrepare - s.ScreenSubmit
	stage, check = "other", "Check the first frame, window visibility and presentation waits."
	for _, part := range [...]struct {
		duration     time.Duration
		stage, check string
	}{
		{s.ProjectSetup, "project_setup", "Check project loading and development session setup."},
		{s.WindowSetup, "window_setup", "Compare window and device setup with the same adapter and display."},
		{s.AppStart, "app_start", "Check plugin initialization and loading of the first scene."},
		{s.ScreenPrepare, "screen_prepare", "Check menu layout and rasterization at the startup resolution."},
		{s.ScreenSubmit, "screen_submit", "Check the first overlay upload, pipeline setup and surface acquisition."},
	} {
		if part.duration > longest {
			longest, stage, check = part.duration, part.stage, part.check
		}
	}
	return stage, check
}

// Use the last published packet even when on-demand drawing never called
// the renderer. An offscreen camera cannot supply a window image.
func waitingForImage(packets *gfx.Packets) string {
	if packets == nil {
		return ""
	}
	frame, ok := packets.Front()
	if !ok {
		return ""
	}
	for i := range frame.Views {
		if t := frame.Views[i].Target; t == gfx.TargetSurface || t == gfx.TargetPanel {
			return "waiting_for_present"
		}
	}
	return "waiting_for_view"
}

// Only publish transitions. A scene change or restore cannot finish the
// launch measurement with another world's image.
func (g *game) recordStartup(s window.Stats, packets *gfx.Packets) {
	p := g.probe
	if p == nil {
		return
	}
	status := "first_image"
	switch {
	case g.generation != 0:
		status = "interrupted"
	case s.FirstPresent.IsZero():
		status = waitingForImage(packets)
	case p.complete:
		status = "complete"
	}
	if status == "" || p.status == status {
		return
	}
	start := &runtimeplay.Startup{
		Scene: g.first, Status: status,
		ProjectSetup: p.drive.Sub(p.opened), WindowSetup: s.DeviceReady.Sub(p.drive),
		AppStart: s.AppStart, StartupScreen: s.StartupScreen,
		ScreenPrepare: s.ScreenPrepare, ScreenSubmit: s.ScreenSubmit,
	}
	if !s.FirstPresent.IsZero() && (status != "interrupted" || p.status == "first_image") {
		start.FirstPresent = s.FirstPresent.Sub(p.opened)
		start.LargestStage, start.NextCheck = startupCheck(start)
	}
	switch status {
	case "waiting_for_view":
		start.NextCheck = "No view targets the window. Check the active camera or custom view producer."
	case "waiting_for_present":
		start.NextCheck = "A window view is pending. Check visibility and surface acquisition."
	case "interrupted":
		start.NextCheck = "The launch scene changed or was restored before its first complete image."
		g.probe = nil
	case "complete":
		start.ScenePresent = s.LastPresent.Sub(p.opened)
		g.probe = nil
	}
	if g.monitor != nil {
		g.monitor.Startup = start
	}
	if g.diagnose && start.FirstPresent == 0 {
		slog.Info("Game startup", "scene", start.Scene, "status", status, "check", start.NextCheck)
	} else if g.diagnose && p.status != "first_image" {
		slog.Info("Game startup", "scene", start.Scene, "first_present", start.FirstPresent,
			"project_setup", start.ProjectSetup, "window_setup", start.WindowSetup,
			"app_start", start.AppStart, "startup_screen", start.StartupScreen,
			"screen_prepare", start.ScreenPrepare, "screen_submit", start.ScreenSubmit,
			"largest_stage", start.LargestStage, "check", start.NextCheck)
	}
	p.status = status
	if g.diagnose && start.ScenePresent > 0 {
		slog.Info("Game scene drawn", "scene", start.Scene, "scene_present", start.ScenePresent,
			"after_first_image", start.ScenePresent-start.FirstPresent)
	}
}

// A shared development session can inspect the engine in memory. Writing
// new hitch files and logging state transitions require -diagnose.
func providesDiagnostics(rules []core.Plugin) bool {
	return slices.ContainsFunc(rules, func(plugin core.Plugin) bool { return slices.Contains(plugin.Provides(), perf.CapStats) })
}

func withDiagnostics(rules []core.Plugin, fps int, reports bool, cfg diagnostics.Config) []core.Plugin {
	if providesDiagnostics(rules) {
		return rules
	}
	cfg.MeasureSystems, cfg.HeapBudget, cfg.HangLimit = true, 512<<20, -1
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
	g.clearTiming()
	g.lastStatus = ""
	g.memoryReported = false
	g.baseline = runtimeplay.ProfileBaseline{}
	if g.monitor != nil {
		g.monitor.Diagnosis = nil
		g.monitor.Memory = nil
	}
}

func (g *game) refreshDiagnosis() {
	if p := g.timing; p != nil && p.Remaining > 0 && g.monitor != nil && (g.monitor.Logic == nil || g.monitor.Logic.Timed != p.Timed) {
		g.monitor.Logic = &runtimeplay.LogicReport{Scene: g.scene, Sample: p.Sample, Count: len(p.costs)}
	}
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
	if !g.diagnose || d.Status == "no_data" {
		return
	}
	// The slowest stage can change within a single recurring incident.
	g.diagnoseLogic(d)
	if d.Status == g.lastStatus {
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
	if loss := d.LargestDrop; loss.Lost > 0 {
		slog.Warn("Game simulation time lost", "scene", g.scene, "frames", d.DropFrames,
			"total", d.Dropped, "largest", loss.Lost, "frame", loss.Frame, "largest_signal", loss.Signal,
			"drop_signal", d.DropSignal, "signal_frames", d.SignalFrames,
			"input", loss.Input, "accepted", loss.Accepted, "speed", loss.Scale, "ticks", loss.Ticks, "tick_limit", loss.Limit,
			"previous_frame", loss.Previous, "previous_work", loss.Work, "previous_stage", loss.Stage,
			"outside_work", loss.Outside, "window_interval", loss.Window.Elapsed, "after_draw", loss.Window.AfterDraw, "fps_limit", loss.Window.Limiter, "idle", loss.Window.Idle)
	}
	slog.Warn("Game performance", "scene", g.scene, "status", d.Status,
		"slow_frames", d.OverBudget, "frames", d.Frames, "worst_frame", d.WorstFrame,
		"work", d.WorstWork, "stage", d.WorstStage, "p95_work", d.Work.P95, "p99_work", d.Work.P99,
		"top_system", d.WorstSystem.Name, "system_time", d.WorstSystem.Total, "system_calls", d.WorstSystem.Calls, "slow_with_compiles", d.SlowWithCompiles,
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
// The scan describes current data independently of past allocations.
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
	if g.monitor != nil {
		m := &runtimeplay.MemoryReport{Storage: s.Storage, Scene: g.scene, Tick: g.world.Tick(), Status: d.Status, RankBy: key,
			SceneRAM: s.SceneRAM, Upload: s.UploadBytes, Missing: s.MissingAssets, Count: len(s.Objects)}
		for _, o := range s.Objects[:min(3, len(s.Objects))] {
			if key == "gpu" && o.GPU == 0 {
				break
			}
			o.Components, o.Resources = nil, nil
			m.Top = append(m.Top, o)
		}
		if len(s.Assets) > 0 {
			if a := s.Assets[0]; !a.Missing && (key != "gpu" || a.GPU > 0) {
				m.Asset = &a
			}
		}
		g.monitor.Memory = m
	}
	slog.Warn("Scene storage", "scene", g.scene, "status", d.Status, "rank_by", key,
		"objects", len(s.Objects), "ram_bytes", s.SceneRAM, "gpu_upload_bytes", s.UploadBytes,
		"shared_bytes", s.SharedBytes, "partial_assets", s.PartialAssets, "unloaded_assets", s.MissingAssets, "scan_time", time.Since(start))
	for i, o := range s.Objects[:min(3, len(s.Objects))] {
		if key == "gpu" && o.GPU == 0 {
			break
		}
		slog.Info("Scene object storage", "rank", i+1, "object", o.Name, "id", o.ID,
			"ram_bytes", o.RAM, "exclusive_ram_bytes", o.ExclusiveRAM, "shared_ram_bytes", o.SharedRAM, "gpu_upload_bytes", o.GPU)
	}
	if len(s.Assets) > 0 {
		a := s.Assets[0]
		if !a.Missing && (key != "gpu" || a.GPU > 0) {
			slog.Info("Largest resident asset", "name", a.Name, "id", a.Asset,
				"owners", a.Owners, "ram_bytes", a.RAM, "gpu_upload_bytes", a.GPU)
		}
	}
}
