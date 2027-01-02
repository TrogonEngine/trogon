package store_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

// TestCheckpointReusesStoreCapture: a checkpoint taken into an old one
// copies the entities into the old buffer, without allocating, and restores
// the new state.
func TestCheckpointReusesStoreCapture(t *testing.T) {
	app := startApp(t, nil)
	w, s := createWorld(t, app, "play", core.WorldPlay)
	for i := range 100 {
		e, err := s.Spawn(worldtest.ID(i + 1))
		if err != nil {
			t.Fatal(err)
		}
		tr, err := s.Add(e, cw.TransformComponentID)
		if err != nil {
			t.Fatal(err)
		}
		tr.(*cw.Transform).Position = mgl32.Vec3{float32(i), 0, 0}
	}
	c, err := w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	move := func(x float32) {
		e, _ := s.Lookup(worldtest.ID(1))
		s.Get(e, cw.TransformComponentID).(*cw.Transform).Position[0] = x
	}
	move(7)
	want, hash := cw.AppendWorld(nil, s, core.SnapshotPersist), w.StateHash()
	if allocs := testing.AllocsPerRun(10, func() {
		if c, err = w.CheckpointResourcesInto(c); err != nil {
			t.Fatal(err)
		}
	}); allocs != 0 {
		t.Errorf("a checkpoint into an old one allocated %v times", allocs)
	}
	move(9)
	e, _ := s.Lookup(worldtest.ID(2))
	if err := s.Destroy(e); err != nil {
		t.Fatal(err)
	}
	if err := w.RestoreResources(c); err != nil {
		t.Fatal(err)
	}
	if got := cw.AppendWorld(nil, s, core.SnapshotPersist); string(got) != string(want) || w.StateHash() != hash {
		t.Fatal("the restored world differs from the one taken")
	}
}
