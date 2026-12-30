package starter

import (
	"bytes"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/assets"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/perf"
	"github.com/trogonengine/trogon/core/store"
	"github.com/trogonengine/trogon/editor/project"
	"github.com/trogonengine/trogon/physics"
)

type testPerformance struct{ status string }

func (p *testPerformance) Stats() perf.Stats {
	return perf.Stats{Diagnosis: perf.Diagnosis{Status: p.status, Frames: 30}}
}

func (*testPerformance) Frames(dst []perf.FrameStats) []perf.FrameStats { return dst }

func TestGameReportsMemoryOncePerSceneWithoutAgent(t *testing.T) {
	root := filepath.Join(t.TempDir(), "game")
	if err := project.CreateFrom(root, "Game", "first-person"); err != nil {
		t.Fatal(err)
	}
	src, err := openFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	defer src.close()
	g := &game{root: root, scene: project.FirstScene}
	app := core.NewApp(store.NewPlugin(), types{}, cameraType{}, assets.NewPlugin(assets.Config{Source: src}), physics.NewPlugin(), g)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	}()
	var output bytes.Buffer
	defer slog.SetDefault(slog.Default())
	slog.SetDefault(slog.New(slog.NewTextHandler(&output, nil)))
	source := &testPerformance{status: "heap_budget"}
	g.performance = source
	g.refreshDiagnosis()
	if output.Len() != 0 || g.memoryReported {
		t.Fatal("diagnosis without opt-in", output.String())
	}
	g.diagnose = true
	source.status = "spike"
	g.refreshDiagnosis()
	if g.memoryReported {
		t.Fatal("scanned on a slow frame")
	}
	for _, status := range []string{"heap_growth", "heap_growth", "ok", "heap_budget"} {
		source.status = status
		g.refreshDiagnosis()
	}
	log := output.String()
	if strings.Count(log, "Scene memory estimate") != 1 || strings.Count(log, "Scene object estimate") != 3 || !strings.Contains(log, "rank_by=ram") || !strings.Contains(log, "objects=7") {
		t.Fatal(log)
	}
	g.beginDiagnosis()
	source.status = "vram_budget"
	g.refreshDiagnosis()
	if !strings.Contains(output.String(), "rank_by=gpu") {
		t.Fatal("missing GPU ranking after restore", output.String())
	}
}
