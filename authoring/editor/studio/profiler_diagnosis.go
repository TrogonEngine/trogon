package studio

import (
	"fmt"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/internal/runtimeplay"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
)

func (s *session) beginDiagnosis() {
	if s.performance == nil || s.scene == nil {
		return
	}
	s.diagnosedScene, s.diagnosedPlay = s.scene, s.play
	if src, ok := s.performance.(interface{ BeginScene(string) }); ok {
		src.BeginScene(s.scene.Path)
	}
}

func (s *session) diagnosis() *perf.Diagnosis {
	if s.performance == nil {
		return nil
	}
	d := s.performance.Stats().Diagnosis
	if d.Status == "" || s.scene == nil || d.Scene != "" && d.Scene != s.scene.Path {
		return nil
	}
	return &d
}

func (e *studio) diagnosisRows(d *perf.Diagnosis) []sheetRow {
	if d == nil {
		return nil
	}
	status := map[string]string{
		"no_data":      "Waiting for active frames",
		"ok":           "Within budget",
		"spike":        "Frame time spike",
		"recurring":    "Repeated slow frames",
		"heap_budget":  "Go heap above budget",
		"heap_growth":  "Live heap is growing",
		"vram_budget":  "VRAM above budget",
		"dropped_time": "Simulation time lost",
	}[d.Status]
	rows := []sheetRow{{heading: true, label: "Engine diagnosis"}}
	line := func(label, note string) { rows = append(rows, sheetRow{label: label, note: note, dim: true}) }
	if d.Status == "ok" || d.Status == "no_data" {
		line(status, d.Scene)
	} else {
		rows = append(rows, sheetRow{label: status, note: d.Scene, icon: "warning"})
	}
	if d.Frames == 0 {
		return rows
	}
	if d.Status == "dropped_time" && d.Next != "" {
		rows = append(rows, textRows(e.say(d.Next))...)
	}
	if d.Dropped > 0 {
		line("Affected frames / total loss", fmt.Sprintf("%d   ·   %s", d.DropFrames, usageTime(int64(d.Dropped))))
		if d.SignalFrames > 0 {
			line("Most frequent signal", fmt.Sprintf("%s   ·   %d / %d", e.dropLabel(d.DropSignal), d.SignalFrames, d.DropFrames))
		}
		if loss := d.LargestDrop; loss.Lost > 0 {
			line("Largest loss", fmt.Sprintf("#%d   ·   %s", loss.Frame, usageTime(int64(loss.Lost))))
			if loss.Signal != d.DropSignal {
				line("Signal at largest loss", e.dropLabel(loss.Signal))
			}
			line("Ticks / limit", fmt.Sprintf("%d / %d   ·   %g×", loss.Ticks, loss.Limit, loss.Scale))
			if elapsed := loss.Window.Elapsed; elapsed > 0 && elapsed.Round(10*time.Microsecond) != loss.Input.Round(10*time.Microsecond) {
				line("Window interval before pacing", usageTime(int64(elapsed)))
			}
			line("Clock input / accepted", usageTime(int64(loss.Input))+" / "+usageTime(int64(loss.Accepted)))
			if loss.Previous != 0 {
				line("Previous frame", fmt.Sprintf("#%d   ·   %s", loss.Previous, usageTime(int64(loss.Period))))
				line("Work / time outside stages", usageTime(int64(loss.Work))+" / "+usageTime(int64(loss.Outside)))
				if loss.Stage != "" {
					line("Previous frame’s longest stage", loss.Stage+"   ·   "+usageTime(int64(loss.StageTime)))
				}
				w := loss.Window
				if w.AfterDraw > 0 {
					line("After draw / event loop", usageTime(int64(w.AfterDraw)))
				}
				if w.Idle > 0 || w.Limiter > 0 {
					line("FPS limiter / idle sleep", usageTime(int64(w.Limiter))+" / "+usageTime(int64(w.Idle)))
				}
			}
		}
	}
	line("Frames over budget", fmt.Sprintf("%d / %d   ·   %s", d.OverBudget, d.Frames, usageTime(int64(d.Budget))))
	if d.Work.P99 > 0 {
		line("Frame work · P50 / P95 / P99", percentileText(d.Work))
	}
	line("Slowest frame", fmt.Sprintf("#%d   ·   %s", d.WorstFrame, usageTime(int64(d.WorstWork))))
	if d.FixedOverBudget > 0 {
		line("Frames over budget in FixedUpdate", fmt.Sprintf("%d / %d", d.FixedOverBudget, d.Frames))
	}
	if d.WorstStage != "" {
		line("Longest stage in that frame", d.WorstStage+"   ·   "+usageTime(int64(d.StageTime)))
	}
	if s := d.WorstSystem; s.Calls > 0 {
		line("Top system in that frame", fmt.Sprintf("%s   ·   %s   (%d×)", s.Name, usageTime(int64(s.Total)), s.Calls))
	}
	if d.HeapGrowth > 0 {
		line("Heap growth after GC", e.deltaMB(int64(d.HeapGrowth)))
	}
	if d.HeapBudget > 0 {
		line("Live heap / budget", e.profileMB(d.HeapLive)+" / "+e.profileMB(d.HeapBudget))
	}
	if d.VRAMBudget > 0 {
		line("VRAM / budget", e.profileMB(d.VRAM)+" / "+e.profileMB(d.VRAMBudget))
	}
	if d.SlowWithCompiles > 0 || d.SlowWithGC > 0 {
		line("Slow frames with compilation / GC", fmt.Sprintf("%d / %d", d.SlowWithCompiles, d.SlowWithGC))
	}
	if d.Status != "dropped_time" && d.Next != "" {
		rows = append(rows, textRows(e.say(d.Next))...)
	}
	return rows
}

func (e *studio) dropLabel(signal string) string {
	label := map[string]string{
		"clock_input":  "Clock interval",
		"time_scale":   "Simulation speed",
		"fps_limit":    "FPS limiter",
		"idle":         "Idle sleep",
		"after_draw":   "After draw / event loop",
		"frame_work":   "Update and draw",
		"outside_work": "Outside stages",
	}[signal]
	return e.say(label)
}

// A standalone game's launch may belong to an earlier scene. Keep its
// timings separate from the current scene's rolling window.
func (e *studio) startupRows(s *runtimeplay.Startup) []sheetRow {
	rows := []sheetRow{{heading: true, label: "Game startup"}, {label: "Launch scene", note: s.Scene, dim: true}}
	show := func(label string, elapsed time.Duration) {
		if elapsed > 0 {
			rows = append(rows, sheetRow{label: label, note: usageTime(int64(elapsed)), dim: true})
		}
	}
	show("First image", s.FirstPresent)
	show("First complete scene", s.ScenePresent)
	switch s.Status {
	case "waiting_for_view":
		rows = append(rows, textRows(e.say("No view targets the window. Check the active camera or custom view producer."))...)
	case "waiting_for_present":
		rows = append(rows, textRows(e.say("A window view is pending. Check visibility and surface acquisition."))...)
	case "interrupted":
		rows = append(rows, textRows(e.say("The launch scene changed or was restored before its first complete image."))...)
	}
	show("Project setup", s.ProjectSetup)
	show("Window and device", s.WindowSetup)
	show("Application startup", s.AppStart)
	show("Screen preparation", s.ScreenPrepare)
	show("Screen submission", s.ScreenSubmit)
	return rows
}
