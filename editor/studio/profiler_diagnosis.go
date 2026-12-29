package studio

import (
	"fmt"

	"github.com/trogonengine/trogon/core/contracts/perf"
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
	line(status, d.Scene)
	if d.Frames == 0 {
		return rows
	}
	line("Frames over budget", fmt.Sprintf("%d / %d   ·   %s", d.OverBudget, d.Frames, usageTime(int64(d.Budget))))
	line("Slowest frame", fmt.Sprintf("#%d   ·   %s", d.WorstFrame, usageTime(int64(d.WorstWork))))
	if d.WorstStage != "" {
		line("Longest stage in that frame", d.WorstStage+"   ·   "+usageTime(int64(d.StageTime)))
	}
	if d.Dropped > 0 {
		line("Simulation time lost", usageTime(int64(d.Dropped)))
	}
	if d.HeapGrowth > 0 {
		line("Heap growth after GC", profileDelta(int64(d.HeapGrowth)))
	}
	if d.HeapBudget > 0 {
		line("Live heap / budget", fileSize(int64(d.HeapLive))+" / "+fileSize(int64(d.HeapBudget)))
	}
	if d.VRAMBudget > 0 {
		line("VRAM / budget", fileSize(int64(d.VRAM))+" / "+fileSize(int64(d.VRAMBudget)))
	}
	if d.SlowWithCompiles > 0 || d.SlowWithGC > 0 {
		line("Slow frames with compilation / GC", fmt.Sprintf("%d / %d", d.SlowWithCompiles, d.SlowWithGC))
	}
	if d.Next != "" {
		rows = append(rows, textRows(e.say(d.Next))...)
	}
	return rows
}
