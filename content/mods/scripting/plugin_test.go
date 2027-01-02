package scripting_test

import (
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func boundWorld(t *testing.T, extra ...core.Plugin) (*core.App, *core.World, world.Store, *scripting.Bindings) {
	t.Helper()
	app := core.NewApp(append([]core.Plugin{store.NewPlugin(), scripting.NewPlugin()}, extra...)...)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	edit, err := app.CreateWorld(core.WorldConfig{Name: "edit:stage", Mode: core.WorldEdit})
	if err != nil || edit.HasResource[*scripting.Bindings]() {
		t.Fatal("scripts in edit mode", err)
	}
	w, err := app.CreateWorld(core.WorldConfig{Name: "play:stage", Mode: core.WorldPlay})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := world.StoreOf(w)
	return app, w, st, w.MustResource[*scripting.Bindings]()
}

func spawnBound(t *testing.T, st world.Store, id uuid.UUID) world.Entity {
	t.Helper()
	obj, err := st.Spawn(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.Add(obj, world.TransformComponentID); err != nil {
		t.Fatal(err)
	}
	return obj
}

func TestScriptCheckpoint(t *testing.T) {
	_, w, st, b := boundWorld(t)
	id := uuid.MustParse("0193a000-0000-7000-8000-000000000003")
	spawnBound(t, st, id)
	script, err := scripting.CompileEntity([]byte("var n=0\nfunc update(){n+=1\nx=n\nif n==3 {y=1/0}}"))
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Attach(id, script); err != nil {
		t.Fatal(err)
	}
	if err := b.Step(1); err != nil {
		t.Fatal(err)
	}
	cp, err := w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := b.Step(1); err != nil {
			t.Fatal(err)
		}
		h, _ := st.Lookup(id)
		if got := st.Get(h, world.TransformComponentID).(*world.Transform).Position[0]; got != 2 {
			t.Fatal(got)
		}
		if err := b.Step(1); err == nil || b.Fault(id) == nil {
			t.Fatal("missing third tick fault")
		}
		if err := w.RestoreResources(cp); err != nil {
			t.Fatal(err)
		}
		if b.Fault(id) != nil || st.Alive(h) {
			t.Fatal("fault or obsolete handle survived restore")
		}
	}
	touched := false
	restore := b.Checkpoint(func() error { touched = true; return nil })
	next, err := scripting.CompileEntity([]byte("func update(){x=5}"))
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Reload(id, next); err != nil {
		t.Fatal(err)
	}
	if restore() == nil || touched {
		t.Fatal("rewound across hot reload")
	}
}

func TestGraphBeforeScript(t *testing.T) {
	graphs := gameplay.Plugin{Before: []string{scripting.UpdateSystem}}
	app, _, st, b := boundWorld(t, graphs)
	id := uuid.MustParse("0193a000-0000-7000-8000-000000000003")
	obj := spawnBound(t, st, id)
	nodes, err := gameplay.Encode([]gameplay.Node{{Op: gameplay.Move, Value: 1}})
	if err != nil {
		t.Fatal(err)
	}
	component, err := st.Add(obj, gameplay.GraphComponentID)
	if err != nil {
		t.Fatal(err)
	}
	component.(*gameplay.Graph).Nodes = nodes
	script, err := scripting.CompileEntity([]byte("func update(){ x *= 2 }"))
	if err != nil {
		t.Fatal(err)
	}
	if err = b.Attach(id, script); err != nil {
		t.Fatal(err)
	}
	for _, want := range []float32{2, 6, 14} {
		if err := (core.ManualDriver{}).Step(app); err != nil {
			t.Fatal(err)
		}
		pose, ok := world.WorldTransform(st, obj)
		if !ok || pose.Position[0] != want {
			t.Fatalf("graph then script then propagation: want x=%v, got %v", want, pose)
		}
	}
}

func TestLifecycleTracksTransformChanges(t *testing.T) {
	_, _, st, b := boundWorld(t)
	id := uuid.MustParse("0193a000-0000-7000-8000-000000000004")
	spawnBound(t, st, id)
	program, err := scripting.CompileEntity([]byte(`
		func init() { x = 1 }
		func update() {}
		func reload() { x = 2 }
		func destroy() { x = 0 }
	`))
	if err != nil {
		t.Fatal(err)
	}
	before := st.Changes()
	if err := b.Attach(id, program); err != nil || st.Changes() == before {
		t.Fatal("missing init change", err)
	}
	before = st.Changes()
	if err := b.Reload(id, program); err != nil || st.Changes() == before {
		t.Fatal("missing reload change", err)
	}
	before = st.Changes()
	if err := b.Reload(id, program); err != nil || st.Changes() != before {
		t.Fatal("unchanged reload marked the transform dirty", err)
	}
	if err := b.Detach(id); err != nil || st.Changes() == before {
		t.Fatal("missing destroy change", err)
	}
}

func TestFixedScriptBindings(t *testing.T) {
	app, w, st, b := boundWorld(t)
	a := uuid.MustParse("0193a000-0000-7000-8000-000000000001")
	other := uuid.MustParse("0193a000-0000-7000-8000-000000000002")
	e1, e2 := spawnBound(t, st, a), spawnBound(t, st, other)
	script := func(src string) *scripting.EntityScript {
		t.Helper()
		p, err := scripting.CompileEntity([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	good := script("var speed=60; func init(){x=1};func update(){x+=dt*speed};func destroy(){y=5}")
	bad := script("var speed=3;func update(){x=80;speed+=1;y=1/0}")
	if b.Attach(other, bad) != nil || b.Attach(a, good) != nil || b.Attach(a, good) == nil {
		t.Fatal("attachment")
	}
	step := func() {
		t.Helper()
		if err := (core.ManualDriver{}).Step(app); err != nil {
			t.Fatal(err)
		}
	}
	x := func(e world.Entity) float32 {
		return st.Get(e, world.TransformComponentID).(*world.Transform).Position[0]
	}
	step()
	pose, ok := world.WorldTransform(st, e1)
	if !ok || pose.Position[0] != 2 || b.Fault(a) != nil || b.Fault(other) == nil || x(e2) != 0 {
		t.Fatal("propagation or fault containment", pose, b.Fault(other))
	}
	fix := script("var speed=7;func update(){x+=speed}")
	if err := b.Reload(other, fix); err != nil {
		t.Fatal(err)
	}
	step()
	if x(e1) != 3 || x(e2) != 3 || b.Fault(other) != nil {
		t.Fatal("reload lost state or kept partial write", x(e1), x(e2))
	}
	if err := st.Destroy(e1); err != nil {
		t.Fatal(err)
	}
	fresh := spawnBound(t, st, a)
	step()
	if x(fresh) != 0 || b.Reload(a, good) == nil {
		t.Fatal("new object inherited a script")
	}
	if err := b.Attach(a, good); err != nil {
		t.Fatal(err)
	}
	if err := b.Detach(a); err != nil {
		t.Fatal(err)
	}
	if st.Get(fresh, world.TransformComponentID).(*world.Transform).Position[1] != 5 {
		t.Fatal("destroy not called")
	}
	if err := app.DestroyWorld(w); err != nil {
		t.Fatal(err)
	}
	if b.Attach(a, good) == nil {
		t.Fatal("closed world accepted a new script")
	}
}

func TestBindingsHashOrder(t *testing.T) {
	run := func(reverse bool, source string) uint64 {
		app, w, st, b := boundWorld(t)
		ids := [2]uuid.UUID{uuid.MustParse("0193a000-0000-7000-8000-000000000001"), uuid.MustParse("0193a000-0000-7000-8000-000000000002")}
		for _, id := range ids {
			spawnBound(t, st, id)
		}
		if reverse {
			ids[0], ids[1] = ids[1], ids[0]
		}
		program, err := scripting.CompileEntity([]byte(source))
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range ids {
			if err = b.Attach(id, program); err != nil {
				t.Fatal(err)
			}
		}
		if err := (core.ManualDriver{}).Step(app); err != nil {
			t.Fatal(err)
		}
		return w.StateHash()
	}
	const src = "var n=0;func update(){n+=1}"
	first := run(false, src)
	if run(true, src) != first {
		t.Fatal("attachment order changed replay hash")
	}
	if run(false, "var n=1;func update(){n+=1}") == first {
		t.Fatal("scripts missing from world state hash")
	}
}

func TestNewFaultsExpireAfterOneStep(t *testing.T) {
	_, _, st, b := boundWorld(t)
	a := uuid.MustParse("0193a000-0000-7000-8000-000000000001")
	other := uuid.MustParse("0193a000-0000-7000-8000-000000000002")
	bad, err := scripting.CompileEntity([]byte("func update(){ x=1/0 }"))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{other, a} {
		spawnBound(t, st, id)
		if err := b.Attach(id, bad); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want ...uuid.UUID) {
		t.Helper()
		for id, err := range b.NewFaults {
			if len(want) == 0 || id != want[0] || err == nil || err != b.Fault(id) {
				t.Fatalf("unexpected fault %v %v", id, err)
			}
			want = want[1:]
		}
		if len(want) > 0 {
			t.Fatal("missing faults", want)
		}
	}
	if err := b.Step(1); err == nil {
		t.Fatal("missing first failure")
	}
	check(a, other)
	if err := b.Reload(a, bad); err != nil {
		t.Fatal(err)
	}
	check(other)
	if err := b.Step(1); err == nil {
		t.Fatal("missing repeated failure after reload")
	}
	check(a)
	if err := b.Step(1); err != nil {
		t.Fatal(err)
	}
	check()
	if b.Fault(a) == nil || b.Fault(other) == nil {
		t.Fatal("paused instances lost their errors")
	}
}
