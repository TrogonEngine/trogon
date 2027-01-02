package store_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// TestStateOutOfBounds: rounding takes a rotation that is turned every tick
// past 1, and systems write fields unchecked. Checkpoints and saves of such
// a world load; a baked scene with those values does not.
func TestStateOutOfBounds(t *testing.T) {
	app := startApp(t, nil)
	w, s := createWorld(t, app, "play", core.WorldPlay)
	e := spawnWith(t, s, 1, cw.TransformComponentID, worldtest.BodyComponentID)
	turn := mgl32.QuatRotate(mgl32.DegToRad(3), mgl32.Vec3{0, 1, 0})
	tr := s.Get(e, cw.TransformComponentID).(*cw.Transform)
	for range 60 {
		tr.Rotation = turn.Mul(tr.Rotation)
	}
	if tr.Rotation.V[1] <= 1 {
		t.Fatalf("rotation %v is in bounds", tr.Rotation)
	}
	body := s.Get(e, worldtest.BodyComponentID).(*worldtest.Body)
	body.Health = -1
	body.Mass = -2
	wantRotation, hash := tr.Rotation, w.StateHash()

	cp, err := w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.RestoreResources(cp); err != nil {
		t.Fatalf("restore: %v; %d entities left", err, s.Len())
	}
	if w.StateHash() != hash {
		t.Error("the restored world differs")
	}

	for _, m := range []core.ClassMask{core.SavePersist, core.SnapshotPersist} {
		loaded := store.NewStore(s.Types())
		if err := cw.LoadWorld(loaded, cw.AppendWorld(nil, s, m), m); err != nil {
			t.Fatalf("mask %#x: %v", m, err)
		}
		e, _ := loaded.Lookup(worldtest.ID(1))
		if got := loaded.Get(e, cw.TransformComponentID).(*cw.Transform).Rotation; got != wantRotation {
			t.Errorf("mask %#x: rotation %v, want %v", m, got, wantRotation)
		}
		if hashOf(loaded) != hashOf(s) {
			t.Errorf("mask %#x: the loaded world differs", m)
		}
	}
	if err := cw.LoadWorld(store.NewStore(s.Types()), cw.AppendWorld(nil, s, core.BakedPersist), core.BakedPersist); err == nil {
		t.Error("a baked scene with values out of bounds loaded")
	}
}
