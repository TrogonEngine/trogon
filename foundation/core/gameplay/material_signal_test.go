package gameplay_test

import (
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/store"
)

type meshes struct{ lights }

func (meshes) Build(a *core.App) error {
	return world.Register(a, world.Define[gfx.MeshInstance](gfx.DefaultMeshInstance()))
}

func TestResponseDelivery(t *testing.T) {
	a := core.NewApp(store.NewPlugin(), meshes{}, gameplay.Plugin{})
	must(t, a.Start())
	t.Cleanup(func() { must(t, a.Shutdown()) })
	w, err := a.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay})
	must(t, err)
	st, _ := world.StoreOf(w)
	obj, err := st.Spawn(uuid.NewV4())
	must(t, err)
	_, err = st.Add(obj, gfx.MeshInstanceComponentID)
	must(t, err)
	_, err = st.Add(obj, gameplay.MaterialResponseComponentID)
	must(t, err)
	add(t, st, []gameplay.Node{{Op: gameplay.Start, Next: 2}, {Op: gameplay.Send, Channel: 32}})
	v := st.Get(obj, gameplay.MaterialResponseComponentID).(*gameplay.MaterialResponse)
	v.Input, v.Channel, v.Ticks = gameplay.ResponseSignal, 32, 2
	base := gfx.DefaultMeshInstance()
	check := func(value float32) {
		t.Helper()
		must(t, (core.ManualDriver{}).Step(a))
		got := *st.Get(obj, gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
		if got != v.Preview(base, value) {
			t.Fatalf("want strength %v, got %v", value, got)
		}
	}
	check(0)
	state := v.AppendState(nil, core.SnapshotPersist)
	*v = gameplay.MaterialResponse{}
	must(t, v.DecodeState(state, core.SnapshotPersist))
	check(1)
	check(.5)
	check(0)
	must(t, gameplay.TriggerSignal(st, st.ID(obj), 32))
	check(1)
	v.Input = gameplay.ResponseInteraction
	must(t, gameplay.Trigger(st, st.ID(obj)))
	check(1)
	check(.5)
	check(0)
}
