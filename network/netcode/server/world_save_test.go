package server

import (
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// TestSaveWorldKeepsLastGood: a world with a value that no load takes leaves
// the save of before in place and names the value.
func TestSaveWorldKeepsLastGood(t *testing.T) {
	types := world.NewTypes()
	if err := types.Add(world.Define[physics.RigidBody](physics.DefaultRigidBody())); err != nil {
		t.Fatal(err)
	}
	s := store.NewStore(types)
	id := world.DeriveID(1, 1)
	e, err := s.Spawn(id)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Add(e, physics.RigidBodyComponentID)
	if err != nil {
		t.Fatal(err)
	}
	body := p.(*physics.RigidBody)
	path := filepath.Join(t.TempDir(), "world.save")
	save := func() error {
		return writeWorld(path, "test", types, appendSave(nil, "test", s), core.WriteFileAtomic)
	}
	body.Mass = 5
	if err := save(); err != nil {
		t.Fatal(err)
	}
	for _, spoil := range []func(){
		func() { body.LockRotation = 0xff },
		func() { body.LockRotation, body.Mass = 0, float32(math.NaN()) },
	} {
		spoil()
		err := save()
		if err == nil || !strings.Contains(err.Error(), id.String()) || !strings.Contains(err.Error(), "physics.body") {
			t.Errorf("save of a world that cannot be loaded: %v", err)
		}
		loaded := store.NewStore(types)
		if _, err := loadWorld(path, "test", loaded); err != nil {
			t.Fatal(err)
		}
		e, _ := loaded.Lookup(id)
		if got := loaded.Get(e, physics.RigidBodyComponentID).(*physics.RigidBody).Mass; got != 5 {
			t.Errorf("mass %v, want 5", got)
		}
	}
}
