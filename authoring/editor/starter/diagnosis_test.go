package starter

import (
	"bytes"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/internal/runtimeplay"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render/window"
	"github.com/trogonengine/trogon/simulation/physics"
)

func TestPreviewStartup(t *testing.T) {
	at := time.Now()
	// Studio drives startup through picture. Input has no window to poll.
	preview := &game{diagnose: true, lastDiagnosis: at, probe: &startupProbe{opened: at, drive: at}}
	preview.input(nil)
	for _, change := range []bool{false, true} {
		g := &game{first: "launch", monitor: runtimeplay.NewMonitor(""),
			probe: &startupProbe{opened: at, drive: at.Add(time.Millisecond)}}
		g.recordPreview(at.Add(time.Second), false)
		first := g.monitor.Startup
		g.recordPreview(at.Add(2*time.Second), false)
		if first == nil || !first.Preview || first.Status != "first_image" || first != g.monitor.Startup || first.FirstPresent != time.Second {
			t.Fatal(first)
		}
		if change {
			g.generation++
		}
		g.recordPreview(at.Add(3*time.Second), true)
		last := g.monitor.Startup
		if g.probe != nil || first.ScenePresent != 0 || last.FirstPresent != time.Second || last.ProjectSetup != time.Millisecond {
			t.Fatal(first, last)
		}
		if change {
			if last.Status != "interrupted" || last.ScenePresent != 0 {
				t.Fatal(last)
			}
		} else if last.Status != "complete" || last.ScenePresent != 3*time.Second {
			t.Fatal(last)
		}
	}
}

func TestStartupAcrossScenes(t *testing.T) {
	at := time.Now()
	for _, changed := range []bool{false, true} {
		g := &game{first: "menu", monitor: runtimeplay.NewMonitor(""),
			probe: &startupProbe{opened: at, drive: at.Add(time.Second)}}
		s := window.Stats{DeviceReady: at.Add(3 * time.Second), AppStart: time.Second,
			StartupScreen: true, ScreenPrepare: time.Millisecond, ScreenSubmit: 2 * time.Millisecond}
		g.recordStartup(s, nil)
		if g.monitor.Startup != nil {
			t.Fatal("counted a frame without a presentation")
		}
		s.FirstPresent = at.Add(5 * time.Second)
		g.recordStartup(s, nil)
		first := g.monitor.Review(nil).Startup
		if first == nil || first.Scene != "menu" || first.FirstPresent != 5*time.Second ||
			first.ProjectSetup != time.Second || first.WindowSetup != 2*time.Second || first.LargestStage != "window_setup" || first.NextCheck == "" ||
			!first.StartupScreen || first.ScreenSubmit != s.ScreenSubmit || first.ScreenPrepare != s.ScreenPrepare {
			t.Fatal(first)
		}
		s.LastPresent = at.Add(7 * time.Second)
		g.probe.complete = true
		want := 7 * time.Second
		if changed {
			g.generation++
			g.scene = "level"
			g.beginDiagnosis()
			want = 0
		}
		g.recordStartup(s, nil)
		if g.probe != nil || first.ScenePresent != 0 || g.monitor.Startup.ScenePresent != want || g.monitor.Startup.Scene != "menu" {
			t.Fatal("launch timing crossed a scene or mutated an earlier snapshot", g.monitor.Startup)
		}
	}
}

func TestStartupWithoutWindowViewRecovers(t *testing.T) {
	at := time.Now()
	g := &game{first: "empty", monitor: runtimeplay.NewMonitor(""), probe: &startupProbe{opened: at, drive: at}}
	s := window.Stats{DeviceReady: at.Add(time.Second)}
	pk := &gfx.Packets{}
	pk.Back().Views = []gfx.View{{Target: gfx.TargetOffscreen}}
	pk.Publish()
	g.recordStartup(s, pk)
	waiting := g.monitor.Startup
	if waiting == nil || waiting.Status != "waiting_for_view" || waiting.FirstPresent != 0 || waiting.NextCheck == "" {
		t.Fatal(waiting)
	}
	g.recordStartup(s, pk)
	if g.monitor.Startup != waiting {
		t.Fatal("published the same finding twice")
	}
	pk.Back().Views = []gfx.View{{Target: gfx.TargetSurface}}
	pk.Publish()
	g.recordStartup(s, pk)
	if g.monitor.Startup.Status != "waiting_for_present" {
		t.Fatal(g.monitor.Startup)
	}
	s.FirstPresent = at.Add(2 * time.Second)
	s.LastPresent = s.FirstPresent
	g.probe.complete = true
	g.recordStartup(s, pk)
	if got := g.monitor.Startup; got.Status != "complete" || got.ScenePresent != 2*time.Second || got.ScenePresent != got.FirstPresent || waiting.FirstPresent != 0 {
		t.Fatal(got)
	}
}

func TestStartupCheckKeepsUnmeasuredTimeSeparate(t *testing.T) {
	s := &runtimeplay.Startup{FirstPresent: 100 * time.Millisecond, ScreenSubmit: 65 * time.Millisecond, ScenePresent: 5 * time.Second}
	if stage, _ := startupCheck(s); stage != "screen_submit" {
		t.Fatal(stage)
	}
	s.FirstPresent = time.Second
	if stage, _ := startupCheck(s); stage != "other" {
		t.Fatal("attributed the wait to a measured stage", stage)
	}
}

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
	g.monitor = runtimeplay.NewMonitor("")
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
	sample := g.monitor.Memory
	if sample == nil || sample.RankBy != "ram" || sample.Count != 7 || len(sample.Top) != 3 || sample.Top[0].RAM == 0 || sample.Top[0].Components != nil {
		t.Fatal(sample)
	}
	log := output.String()
	if strings.Count(log, "Scene storage") != 1 || strings.Count(log, "Scene object storage") != 3 || !strings.Contains(log, "rank_by=ram") || !strings.Contains(log, "objects=7") {
		t.Fatal(log)
	}
	g.beginDiagnosis()
	if g.monitor.Memory != nil {
		t.Fatal("retained snapshot")
	}
	source.status = "vram_budget"
	g.refreshDiagnosis()
	if !strings.Contains(output.String(), "rank_by=gpu") || g.monitor.Memory == nil || g.monitor.Memory.RankBy != "gpu" || sample.RankBy != "ram" {
		t.Fatal("missing GPU ranking after restore", output.String())
	}
}
