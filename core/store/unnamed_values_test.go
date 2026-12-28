package store_test

import (
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/physics"
	cw "github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/contracts/world/worldtest"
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
