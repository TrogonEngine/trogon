package store_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// A dead handle must be rejected before a late component registration.
// Registering it while an Ark query is open would panic.
func TestLateSceneAccess(t *testing.T) {
	types := world.NewTypes()
	s := store.NewStore(types)
	old, err := s.Spawn(worldtest.ID(1))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Destroy(old); err != nil {
		t.Fatal(err)
	}
	e, err := s.Spawn(worldtest.ID(2))
	if err != nil {
		t.Fatal(err)
	}
	if old.Index() != e.Index() || old.Generation() == e.Generation() {
		t.Fatal("expected a reused slot")
	}
	if err := types.Add(world.Define[world.Name](world.Name{})); err != nil {
		t.Fatal(err)
	}
	s.Each(nil, func(world.Entity) bool {
		if s.Get(old, world.NameComponentID) != nil {
			t.Error("stale handle resolved")
		}
		return true
	})
	name := s.Resolve(world.NameComponentID)
	if name == nil || name.Has(e) || name.Get(e) != nil || s.Get(e, world.NameComponentID) != nil {
		t.Fatal("absent component")
	}
	n, err := s.Add(e, world.NameComponentID)
	if err != nil {
		t.Fatal(err)
	}
	n.(*world.Name).Text = core.MustText("Luz")
	// Inserting earlier component IDs shifts the name slot. A resolved
	// accessor must still see the row as it migrates between archetypes.
	for _, typ := range []world.ComponentType{world.Define(world.IdentityTransform()), world.Define(world.IdentityGlobal()), world.Define(world.Parent{})} {
		if err := types.Add(typ); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Add(e, world.TransformComponentID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []core.ComponentID{world.NameComponentID, world.TransformComponentID, world.GlobalTransformComponentID} {
		view := s.Resolve(id)
		if !view.Has(e) || view.Get(e) == nil || view.Get(e) != s.Get(e, id) || view.Has(old) || view.Get(old) != nil || s.Get(old, id) != nil {
			t.Fatalf("component %d returned the wrong row", id)
		}
	}
	if name.Get(e).(*world.Name).Text.String() != "Luz" {
		t.Fatal("lost name after migration")
	}
	if err := s.Remove(e, world.NameComponentID); err != nil || name.Has(e) || name.Get(e) != nil || s.Get(e, world.NameComponentID) != nil {
		t.Fatal("removed component", err)
	}
}

// The live walk must not use stale global poses. Follow a chain deeper
// than its stack buffer and stop on missing and cyclic links.
func TestLiveTransformChain(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	var chain [48]world.Entity
	for i := range chain {
		e, err := s.Spawn(worldtest.ID(i))
		if err != nil {
			t.Fatal(err)
		}
		chain[i] = e
		v, err := s.Add(e, world.TransformComponentID)
		if err != nil {
			t.Fatal(err)
		}
		v.(*world.Transform).Position[0] = 1
		if i != 0 {
			v, err := s.Add(e, world.ParentComponentID)
			if err != nil {
				t.Fatal(err)
			}
			v.(*world.Parent).Entity = worldtest.ID(i - 1)
		}
	}
	check := func(i int, want float32) {
		t.Helper()
		g, ok := world.WorldTransform(s, chain[i])
		if !ok || g.Position[0] != want {
			t.Fatalf("node %d: x %v ok %v, want %v", i, g.Position[0], ok, want)
		}
	}
	s.Propagate()
	s.Get(chain[0], world.TransformComponentID).(*world.Transform).Position[0] = 3
	check(47, 50)
	// 20 -> 23 -> 22 -> 21 -> 20. The cycle members are roots.
	link := s.Get(chain[20], world.ParentComponentID).(*world.Parent)
	link.Entity = worldtest.ID(23)
	check(20, 1)
	check(23, 1)
	check(47, 25)
	link.Entity = worldtest.ID(100)
	check(47, 28)
	if err := s.Remove(chain[30], world.TransformComponentID); err != nil {
		t.Fatal(err)
	}
	check(47, 17)
	if _, ok := world.WorldTransform(s, chain[30]); ok {
		t.Fatal("missing transform resolved")
	}
}
