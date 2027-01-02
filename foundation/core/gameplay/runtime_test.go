package gameplay_test

import (
	"bytes"
	"math"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/store"
)

type lights struct{ core.BasePlugin }

func (lights) ID() string                  { return "test.light" }
func (lights) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (lights) Build(a *core.App) error {
	return world.Register(a, world.Define[gfx.SceneLight](gfx.DefaultSceneLight()))
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func app(t testing.TB) (*core.App, world.Store) {
	t.Helper()
	a := core.NewApp(store.NewPlugin(), lights{}, gameplay.Plugin{})
	must(t, a.Start())
	t.Cleanup(func() { must(t, a.Shutdown()) })
	w, err := a.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay})
	must(t, err)
	st, _ := world.StoreOf(w)
	return a, st
}
func add(t testing.TB, st world.Store, nodes []gameplay.Node) world.Entity {
	t.Helper()
	data, err := gameplay.Encode(nodes)
	must(t, err)
	e, err := st.Spawn(uuid.NewV4())
	must(t, err)
	_, err = st.Add(e, world.TransformComponentID)
	must(t, err)
	c, err := st.Add(e, gameplay.GraphComponentID)
	must(t, err)
	c.(*gameplay.Graph).Nodes = data
	return e
}
func TestPluginFixedTickAndScene(t *testing.T) {
	a, st := app(t)
	nodes := []gameplay.Node{
		{Op: gameplay.Start, Next: 2, Else: 3},
		{Op: gameplay.Set, Value: 2},
		{Op: gameplay.Every, Value: 2, Next: 4},
		{Op: gameplay.Move, Value: .5, Next: 5},
		{Op: gameplay.Turn, Axis: 1, Value: 90},
	}
	e := add(t, st, nodes)
	w, err := a.CreateWorld(core.WorldConfig{Name: "edit", Mode: core.WorldEdit})
	must(t, err)
	edit, _ := world.StoreOf(w)
	src := add(t, edit, nodes)
	scene, err := world.MarshalScene(world.Capture(edit, core.ScenePersist), edit.Types())
	must(t, err)
	if !bytes.Contains(scene, []byte("gameplay.graph")) || bytes.Contains(scene, []byte("started")) {
		t.Fatalf("invalid scene: %s", scene)
	}
	rebuilt, err := world.ParseScene(scene, st.Types(), world.SceneMigrations())
	must(t, err)
	round, err := world.MarshalScene(rebuilt, st.Types())
	must(t, err)
	if !bytes.Equal(scene, round) {
		t.Fatalf("unstable roundtrip: %s", round)
	}
	for i, want := range []float32{2, 2.5, 2.5, 3} {
		must(t, (core.ManualDriver{}).Step(a))
		actual := st.Get(e, world.TransformComponentID).(*world.Transform)
		if actual.Position[0] != want {
			t.Fatalf("tick %d: %v", i+1, actual)
		}
		if got := edit.Get(src, world.TransformComponentID).(*world.Transform); *got != world.IdentityTransform() {
			t.Fatal("graph ran on edit world")
		}
	}
	if math.Abs(float64(st.Get(e, world.TransformComponentID).(*world.Transform).Rotation.W)) > 1e-6 {
		t.Fatal("rotation")
	}
}

func TestPulseBranchStateAndHotSwap(t *testing.T) {
	_, st := app(t)
	nodes := []gameplay.Node{
		{Op: gameplay.Interact, Next: 2},
		{Op: gameplay.Toggle, Next: 3},
		{Op: gameplay.Flag, Next: 4, Else: 5},
		{Op: gameplay.Light, Value: 7},
		{Op: gameplay.Light, Value: 0},
	}
	e := add(t, st, nodes)
	_, err := st.Add(e, gfx.SceneLightComponentID)
	must(t, err)
	runner := gameplay.Runner{Watch: st.ID(e)}
	for i, want := range []float32{7, 7, 0} {
		if i != 1 {
			must(t, gameplay.Trigger(st, st.ID(e)))
		}
		must(t, runner.Step(st, uint64(i+1)))
		if got := st.Get(e, gfx.SceneLightComponentID).(*gfx.SceneLight).Intensity; got != want {
			t.Errorf("got %g want %g", got, want)
		}
		if runner.Visited != []uint32{15, 1, 23}[i] {
			t.Fatal(runner.Visited)
		}
	}
	g := st.Get(e, gameplay.GraphComponentID).(*gameplay.Graph)
	copy, err := gameplay.Decode(g.Nodes)
	must(t, err)
	if !slices.Equal(copy, nodes) {
		t.Fatal(copy)
	}
	copy[3].Value = 12
	g.Nodes, err = gameplay.Encode(copy)
	must(t, err)
	must(t, gameplay.Trigger(st, st.ID(e)))
	must(t, runner.Step(st, 4))
	if st.Get(e, gfx.SceneLightComponentID).(*gfx.SceneLight).Intensity != 12 {
		t.Fatal("stale program")
	}
	saved := g.AppendState(nil, core.SnapshotPersist)
	var restored gameplay.Graph
	must(t, restored.DecodeState(saved, core.SnapshotPersist))
	if restored != *g || !restored.Flag || restored.Pulse {
		t.Fatal("state was lost on restore")
	}
}

func TestInvalidGraph(t *testing.T) {
	for _, invalid := range []gameplay.Node{
		{Op: gameplay.Move, Next: 1},
		{Op: gameplay.Move, Else: 2},
		{Op: gameplay.Flag, Else: 3},
		{Op: gameplay.Move, Axis: 3},
		{Op: gameplay.Every, Value: 0},
		{Op: gameplay.Every, Value: 1.5},
		{Op: gameplay.Light, Value: -1},
		{Op: gameplay.Below, Value: float32(math.NaN())},
		{Op: "unknown"},
	} {
		if _, err := gameplay.Encode([]gameplay.Node{invalid, {Op: gameplay.Start}}); err == nil {
			t.Errorf("accepted %+v", invalid)
		}
	}
	data, err := core.NewArray(core.KindText, []core.Value{core.TextValue(core.MustText(`{"op":"start","bogus":1}`))})
	must(t, err)
	if _, err := gameplay.Decode(data); err == nil {
		t.Fatal("unknown member")
	}
	_, st := app(t)
	e := add(t, st, []gameplay.Node{{Op: gameplay.Move, Value: 1, Next: 2}, {Op: gameplay.Light, Value: 8}})
	err = new(gameplay.Runner).Step(st, 1)
	if err == nil || !strings.Contains(err.Error(), "node 2") || !strings.Contains(err.Error(), st.ID(e).String()) {
		t.Fatal(err)
	}
	if *st.Get(e, world.TransformComponentID).(*world.Transform) != world.IdentityTransform() {
		t.Fatal("partial write")
	}
}
func BenchmarkGraph1000(b *testing.B) {
	_, st := app(b)
	for range 1000 {
		add(b, st, []gameplay.Node{{Op: gameplay.Every, Value: 1, Next: 2}, {Op: gameplay.Move, Value: .02}})
	}
	r := new(gameplay.Runner)
	must(b, r.Step(st, 1))
	b.ReportAllocs()
	var tick uint64
	for b.Loop() {
		tick++
		if err := r.Step(st, tick); err != nil {
			b.Fatal(err)
		}
	}
}

func TestStandaloneMatchesECS(t *testing.T) {
	_, st := app(t)
	nodes := []gameplay.Node{
		{Op: gameplay.Interact, Next: 2, Else: 3},
		{Op: gameplay.Toggle, Next: 3},
		{Op: gameplay.Flag, Next: 4, Else: 5},
		{Op: gameplay.Scale, Axis: 2, Value: 1.25, Next: 5},
		{Op: gameplay.Below, Axis: 0, Value: .5, Next: 6, Else: 7},
		{Op: gameplay.Move, Axis: 0, Value: .25},
		{Op: gameplay.Light, Value: 10},
	}
	e := add(t, st, nodes)
	_, err := st.Add(e, gfx.SceneLightComponentID)
	must(t, err)
	tr := world.IdentityTransform()
	light := gfx.DefaultSceneLight()
	state := gameplay.State{}
	r := gameplay.Runner{Watch: st.ID(e)}
	for tick := uint64(1); tick < 101; tick++ {
		pulse := tick%2 == 0
		must(t, state.Step(nodes, tick, &tr, &light, pulse))
		if pulse {
			must(t, gameplay.Trigger(st, st.ID(e)))
		}
		must(t, r.Step(st, tick))
		graph := st.Get(e, gameplay.GraphComponentID).(*gameplay.Graph)
		if graph.Flag != state.Flag || graph.Started != state.Started || *st.Get(e, world.TransformComponentID).(*world.Transform) != tr || *st.Get(e, gfx.SceneLightComponentID).(*gfx.SceneLight) != light {
			t.Fatalf("standalone and ECS differ at tick %d", tick)
		}
	}
	before := state
	if err := state.Step([]gameplay.Node{{Op: gameplay.Toggle, Next: 2}, {Op: gameplay.Light}}, 101, nil, nil, false); err == nil || state != before {
		t.Fatal("failure mutated graph state")
	}
	if err := state.Step([]gameplay.Node{{Op: gameplay.Move, Next: 1}}, 102, &tr, &light, false); err == nil {
		t.Fatal("accepted a cycle")
	}
}

func TestLargeActiveSetStaysCompiled(t *testing.T) {
	_, st := app(t)
	const count = 1025
	for i := range count {
		add(t, st, []gameplay.Node{{Op: gameplay.Set, Value: float32(i)}})
	}
	r := new(gameplay.Runner)
	var tick uint64
	run := func() {
		tick++
		if err := r.Step(st, tick); err != nil {
			t.Fatal(err)
		}
	}
	run()
	if r.Count != count {
		t.Fatalf("ran %d of %d graphs", r.Count, count)
	}
	if n := testing.AllocsPerRun(70, run); n != 0 {
		t.Fatalf("warm graph evaluator allocated %.0f times per tick", n)
	}
}
