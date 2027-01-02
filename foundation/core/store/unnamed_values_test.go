package store_test

import (
	"errors"
	"math"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// unnamedValues starts a world with a body whose flags and enum hold values
// without a name, as a system can write them.
func unnamedValues(t *testing.T) (*core.World, cw.Store) {
	app := startApp(t, func(app *core.App) error {
		return cw.Register(app, cw.Define[physics.RigidBody](physics.DefaultRigidBody()), cw.Define[physics.Collider](physics.DefaultCollider()))
	})
	w, s := createWorld(t, app, "play", core.WorldPlay)
	e := spawnWith(t, s, 1, cw.TransformComponentID, physics.RigidBodyComponentID, physics.ColliderComponentID)
	s.Get(e, physics.RigidBodyComponentID).(*physics.RigidBody).LockRotation = 0xff
	s.Get(e, physics.ColliderComponentID).(*physics.Collider).Motion = 7
	return w, s
}

// TestRollbackUnnamedValues: a failed batch puts back values that no command
// could write.
func TestRollbackUnnamedValues(t *testing.T) {
	w, s := unnamedValues(t)
	hash := hashOf(s)
	id := worldtest.ID(1)
	for _, first := range []core.Command{
		core.SetField(id, physics.RigidBodyComponentID, 7, core.UintValue(1)),
		core.SetField(id, physics.ColliderComponentID, 6, core.UintValue(1)),
	} {
		_, err := w.Commands().Apply(&core.Batch{Author: agent, Commands: []core.Command{
			first,
			core.SetField(worldtest.ID(9), cw.TransformComponentID, 1, core.Vec3Value([3]float32{1})),
		}})
		if core.CodeOf(err) != core.CodeNotFound {
			t.Fatalf("%v: %v, want not_found", first.Field, err)
		}
		if hashOf(s) != hash {
			t.Fatalf("%v: the batch left a change", first.Field)
		}
	}
	// Only the way back is unchecked.
	if _, err := w.Commands().Apply(&core.Batch{Author: agent, Commands: []core.Command{
		core.SetField(id, physics.RigidBodyComponentID, 7, core.UintValue(0xff)),
	}}); err == nil {
		t.Fatal("a command wrote an unnamed flag bit")
	}
}

// TestCheckpointUnnamedValues: a checkpoint puts such values back too.
func TestCheckpointUnnamedValues(t *testing.T) {
	w, s := unnamedValues(t)
	hash := hashOf(s)
	cp, err := w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.RestoreResources(cp); err != nil {
		t.Fatal(err)
	}
	if hashOf(s) != hash {
		t.Error("the restored world differs")
	}
}

// TestCheckWorld: the check finds what LoadWorld refuses.
func TestCheckWorld(t *testing.T) {
	_, s := unnamedValues(t)
	e, _ := s.Lookup(worldtest.ID(1))
	body := s.Get(e, physics.RigidBodyComponentID).(*physics.RigidBody)
	shape := s.Get(e, physics.ColliderComponentID).(*physics.Collider)
	for _, tc := range []struct {
		name   string
		lock   uint8
		motion uint8
		mass   float32
		ok     bool
	}{
		{"named", 7, 1, 1, true},
		{"out of bounds", 7, 1, -5, true},
		{"flags", 0xff, 1, 1, false},
		{"enum", 7, 7, 1, false},
		{"NaN", 7, 1, float32(math.NaN()), false},
	} {
		body.LockRotation, shape.Motion, body.Mass = tc.lock, tc.motion, tc.mass
		data := cw.AppendWorld(nil, s, core.SavePersist)
		check := cw.CheckWorld(s.Types(), data, core.SavePersist)
		load := cw.LoadWorld(store.NewStore(s.Types()), data, core.SavePersist)
		if (check == nil) != tc.ok || (load == nil) != tc.ok {
			t.Errorf("%s: check %v, load %v", tc.name, check, load)
		}
	}
	if err := cw.CheckWorld(s.Types(), []byte("other"), core.SavePersist); !errors.Is(err, cw.ErrSnapshot) {
		t.Errorf("other data: %v", err)
	}
}
