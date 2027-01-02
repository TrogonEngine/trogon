package store_test

import (
	"bytes"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestPairedTransformChanges(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	e, err := s.Spawn(worldtest.ID(1))
	if err != nil {
		t.Fatal(err)
	}
	add := func(id core.ComponentID) {
		t.Helper()
		if _, err := s.Add(e, id); err != nil {
			t.Fatal(err)
		}
	}
	remove := func(id core.ComponentID) {
		t.Helper()
		if err := s.Remove(e, id); err != nil {
			t.Fatal(err)
		}
	}
	add(worldtest.BodyComponentID)
	s.Get(e, worldtest.BodyComponentID).(*worldtest.Body).Health = 42
	add(world.GlobalTransformComponentID)
	g := world.IdentityGlobal()
	g.Position[0] = 27
	*s.Get(e, world.GlobalTransformComponentID).(*world.GlobalTransform) = g
	add(world.TransformComponentID)
	if got := *s.Get(e, world.GlobalTransformComponentID).(*world.GlobalTransform); got != g {
		t.Fatal("overwrote explicit global pose")
	}
	remove(world.TransformComponentID)
	if s.Has(e, world.GlobalTransformComponentID) {
		t.Fatal("orphaned global pose")
	}
	add(world.TransformComponentID)
	if got := *s.Get(e, world.GlobalTransformComponentID).(*world.GlobalTransform); got != world.IdentityGlobal() {
		t.Fatal("new global pose must start at identity")
	}
	remove(world.GlobalTransformComponentID)
	remove(world.TransformComponentID)
	if s.Get(e, worldtest.BodyComponentID).(*worldtest.Body).Health != 42 {
		t.Fatal("unrelated component changed")
	}
}

// Pending references keep their sequence numbers even across a cancelled
// spawn, an explicit ID, and unsigned wraparound.
func TestFlushSpawnSequence(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	s.SetSpawnCounter(^uint64(0) - 1)
	const seed = 47
	var b world.CommandBuffer
	b.Spawn()
	b.Reset()
	first := b.Spawn()
	b.Add(first, world.TransformComponentID)
	explicit := worldtest.ID(7)
	b.SpawnID(explicit)
	cancelled := b.Spawn()
	b.Destroy(cancelled)
	last := b.Spawn()
	b.Add(last, worldtest.BodyComponentID)
	stats := b.Flush(s, seed)
	e1, ok1 := s.Lookup(world.DeriveID(seed, ^uint64(0)-1))
	e2, ok2 := s.Lookup(world.DeriveID(seed, 0))
	_, ok3 := s.Lookup(explicit)
	_, gone := s.Lookup(world.DeriveID(seed, ^uint64(0)))
	if !ok1 || !ok2 || !ok3 || gone || s.Len() != 3 || s.SpawnCounter() != 1 || stats.Spawned != 3 || !s.Has(e1, world.TransformComponentID) || !s.Has(e2, worldtest.BodyComponentID) {
		t.Fatalf("incorrect spawn sequence: %+v", stats)
	}
	b.Spawn()
	b.Flush(s, seed)
	if _, ok := s.Lookup(world.DeriveID(seed, 1)); !ok || s.Len() != 4 || s.SpawnCounter() != 2 {
		t.Fatal("reusing a buffer changed ID order")
	}
}

type observedLoad struct {
	*store.Store
	hint int
}

func (s *observedLoad) ReserveEntities(n int) {
	s.hint = n
	s.Store.ReserveEntities(n)
}

func TestLoadCapacityPreservesWorld(t *testing.T) {
	types := worldtest.NewTypes()
	src := store.NewStore(types)
	const n = 1025
	for i := range n {
		e, err := src.Spawn(worldtest.ID(i))
		if err != nil {
			t.Fatal(err)
		}
		p, err := src.Add(e, world.TransformComponentID)
		if err != nil {
			t.Fatal(err)
		}
		p.(*world.Transform).Position[0] = float32(i)
	}
	src.Propagate()
	raw := world.AppendWorld(nil, src, core.SnapshotPersist)
	var snapshot world.StateCopy
	snapshot.Take(src, core.SnapshotPersist)
	scene := world.Capture(src, core.ScenePersist)
	for _, tc := range []struct {
		name string
		load func(world.Store) error
	}{
		{"snapshot", func(s world.Store) error { return world.LoadWorld(s, raw, core.SnapshotPersist) }},
		{"restore", snapshot.Restore},
		{"scene", func(s world.Store) error { _, err := world.Instantiate(s, scene, core.ScenePersist); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dst := &observedLoad{Store: store.NewStore(types)}
			if err := tc.load(dst); err != nil {
				t.Fatal(err)
			}
			if dst.hint != n || !bytes.Equal(raw, world.AppendWorld(nil, dst, core.SnapshotPersist)) {
				t.Fatal("count or snapshot changed")
			}
			if _, err := dst.Spawn(worldtest.ID(n)); err != nil {
				t.Fatal(err)
			}
			dst.ReserveEntities(2 * n)
			if _, ok := dst.Lookup(worldtest.ID(0)); !ok || dst.Len() != n+1 {
				t.Fatal("reserving on a populated store lost data")
			}
		})
	}
	invalid := &observedLoad{Store: store.NewStore(types)}
	if err := world.LoadWorld(invalid, raw[:len(raw)-1], core.SnapshotPersist); err == nil || invalid.hint != 0 || invalid.Len() != 0 {
		t.Fatal("reserved or spawned before world validation")
	}
}
