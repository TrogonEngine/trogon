//go:build agentapi

package agentapi

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// TestRestoreUnnamedValues: undoing a despawn, as every dry run of one does,
// puts back a value that a system wrote and no command could.
func TestRestoreUnnamedValues(t *testing.T) {
	types := world.NewTypes()
	var reg core.SchemaRegistry
	for _, ct := range append(world.EngineTypes(), world.Define[physics.RigidBody](physics.DefaultRigidBody())) {
		if err := types.Add(ct); err != nil {
			t.Fatal(err)
		}
		if err := reg.Register(*ct.Schema()); err != nil {
			t.Fatal(err)
		}
	}
	s := store.NewStore(types)
	id := worldtest.ID(1)
	e, err := s.Spawn(id)
	if err != nil {
		t.Fatal(err)
	}
	body, err := s.Add(e, physics.RigidBodyComponentID)
	if err != nil {
		t.Fatal(err)
	}
	body.(*physics.RigidBody).LockRotation = 0xff
	ws := &worldState{reg: &reg, ents: &storeEntities{s: s, target: s}}
	snap, err := ws.snapshot(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.ents.Despawn(id); err != nil {
		t.Fatal(err)
	}
	if err := ws.restore(snap); err != nil {
		t.Fatal(err)
	}
	e, _ = s.Lookup(id)
	if got := s.Get(e, physics.RigidBodyComponentID).(*physics.RigidBody).LockRotation; got != 0xff {
		t.Fatalf("lock rotation %#x, want 0xff", got)
	}
}
