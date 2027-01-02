package starter

import (
	"bytes"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/simulation/physics"
)

func TestGameTimingWithoutClient(t *testing.T) {
	root := filepath.Join(t.TempDir(), "game")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(project.CreateFrom(root, "Game", "lift"))
	src, err := openFiles(root)
	check(err)
	defer src.close()
	g := &game{root: root, scene: project.FirstScene, diagnose: true}
	a := core.NewApp(store.NewPlugin(), types{}, cameraType{}, assets.NewPlugin(assets.Config{Source: src}), physics.NewPlugin(), gameplay.Plugin{Before: []string{scripting.UpdateSystem}}, scripting.NewPlugin(), g)
	check(a.SetSystemWorkers(3))
	check(a.SetTickObserver(g.timingTick))
	check(a.Start())
	defer func() { check(a.Shutdown()) }()
	other, err := a.CreateWorld(core.WorldConfig{Name: "other", Mode: core.WorldPlay})
	check(err)
	add := func(w *core.World) uuid.UUID {
		id := uuid.NewV4()
		st, _ := world.StoreOf(w)
		entity, err := st.Spawn(id)
		check(err)
		_, err = st.Add(entity, world.TransformComponentID)
		check(err)
		entry, err := st.Add(entity, gameplay.GraphComponentID)
		check(err)
		entry.(*gameplay.Graph).Nodes, err = gameplay.Encode([]gameplay.Node{{Op: gameplay.Move, Value: 1}})
		check(err)
		return id
	}
	otherID := add(other)
	check(a.Frame(time.Second / 60))
	// Detach from a paused sample only after actual ticks, even when
	// several of them run in the same update.
	graph := g.world.MustResource[*gameplay.Runner]()
	scripts := g.world.MustResource[*scripting.Bindings]()
	scripts.BeginProfile = func(uuid.UUID) func() { return func() {} }
	if g.startTiming(2, "request") == nil || graph.BeginProfile != nil || scripts.BeginProfile == nil {
		t.Fatal("replaced another observer")
	}
	scripts.BeginProfile = nil
	a.Clock().SetPaused(true)
	hash := g.world.StateHash()
	check(g.startTiming(2, "request"))
	if g.world.StateHash() != hash {
		t.Fatal("attaching changed simulation state")
	}
	check(a.Frame(time.Second / 60))
	if g.timing.Timed != 0 || g.timing.Remaining != 2 || len(g.timing.costs) != 0 || !a.Clock().Paused() {
		t.Fatal(g.timing)
	}
	id := add(g.world)
	a.Clock().SetPaused(false)
	check(a.Frame(65 * time.Millisecond))
	p := g.timing
	if p.Remaining != 0 || p.Timed != 2 || g.world.Tick() <= *p.AfterTick+2 || p.costs[otherID] != nil || p.costs[id] == nil || p.costs[id].LogicCalls != 2 || scripts.BeginProfile != nil || graph.BeginProfile != nil {
		t.Fatal("missed sample boundary", p, g.world.Tick())
	}
	summary := p.summary(g)
	if len(summary.Top) != 2 || summary.Count != 2 || summary.TickNS <= 0 || summary.HandlerNS != p.HandlerNS || summary.HandlerNS > summary.TickNS || summary.Next == "" {
		t.Fatal(summary)
	}
	calls := 0
	for _, h := range summary.Top {
		calls += h.ScriptCalls
	}
	if calls != 2 {
		t.Fatal(summary)
	}
	check(a.Frame(time.Second / 60))
	if p.costs[id].LogicCalls != 2 {
		t.Fatal("continued beyond the requested tick")
	}
	g.diagnoseLogic(perf.Diagnosis{Status: "recurring", WorstStage: "FixedUpdate"})
	if g.timing != p {
		t.Fatal("replaced explicit timing")
	}
	g.beginDiagnosis()
	g.diagnoseLogic(perf.Diagnosis{Status: "recurring", WorstStage: "Render"})
	if g.timing != nil {
		t.Fatal("sampled handlers for renderer work")
	}
	var output bytes.Buffer
	defer slog.SetDefault(slog.Default())
	slog.SetDefault(slog.New(slog.NewTextHandler(&output, nil)))
	// A larger presentation delay should not mask recurring fixed work.
	mixed := perf.Diagnosis{Status: "dropped_time", Frames: 30, FixedOverBudget: 2, LargestDrop: perf.Drop{Signal: "after_draw", Stage: "FixedUpdate"}}
	g.diagnoseLogic(mixed)
	if g.timing != nil {
		t.Fatal("started from an unrelated presentation delay")
	}
	mixed.FixedOverBudget++
	g.diagnoseLogic(mixed)
	for range 65 {
		check(a.Frame(time.Second / 60))
	}
	if g.timing == nil || g.timing.Timed != 60 || g.timing.Trigger != "diagnosis" || strings.Count(output.String(), "Game logic sample") != 1 || strings.Count(output.String(), "Scene handler time") != 2 {
		t.Fatal(output.String())
	}
	check(g.startTiming(10, "request"))
	check(g.change(a, project.FirstScene))
	if g.timing != nil || scripts.BeginProfile != nil || graph.BeginProfile != nil {
		t.Fatal("reloaded scene retained observers")
	}
}
