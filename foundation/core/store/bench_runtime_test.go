package store_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// Each moving actor has a joint, a visual on that joint and a detachable
// item. The other 60 transforms in its group are stationary scenery.
const actorStride = 64

type runtimeScene struct {
	s        *store.Store
	entities []world.Entity
}

func newRuntimeScene(tb testing.TB, actors int) runtimeScene {
	tb.Helper()
	s := store.NewStore(worldtest.NewTypes())
	entities := make([]world.Entity, actors*actorStride)
	for i := range entities {
		e, err := s.Spawn(worldtest.ID(i))
		if err != nil {
			tb.Fatal(err)
		}
		entities[i] = e
		p, err := s.Add(e, world.TransformComponentID)
		if err != nil {
			tb.Fatal(err)
		}
		p.(*world.Transform).Position[0] = float32(i)
		switch i % actorStride {
		case 1, 2, 3:
			parent := i - 1
			if i%actorStride == 3 {
				parent = i - 3
			}
			link, err := s.Add(e, world.ParentComponentID)
			if err != nil {
				tb.Fatal(err)
			}
			link.(*world.Parent).Entity = s.ID(entities[parent])
		}
	}
	s.Propagate()
	return runtimeScene{s, entities}
}

func (g runtimeScene) tick(tb testing.TB, step int, full bool) {
	s, es := g.s, g.entities
	// Periodically stop moving so previous poses have to settle.
	if step%4 != 3 {
		local := world.Write[world.Transform](nil, s)
		for i := 0; i < len(es); i += actorStride {
			local.Get(es[i]).Position[2] += 0.25
		}
	}
	if step%8 == 4 {
		// Transfer a leaf through a direct pointer, without moving tables.
		link := s.Get(es[3], world.ParentComponentID).(*world.Parent)
		link.Entity = s.ID(es[1+(step/8%2)*actorStride])
		s.HierarchyChanged()
	}
	if step%32 == 15 {
		// Moving a joint also moves its subtree.
		ref := core.FieldRef{Entity: s.ID(es[1]), Component: world.ParentComponentID, Field: 1}
		if err := s.WriteField(ref, core.UUIDValue(s.ID(es[(1-step/32%2)*actorStride]))); err != nil {
			tb.Fatal(err)
		}
	}
	root := es[actorStride]
	if step%16 == 3 {
		s.Get(root, world.TransformComponentID).(*world.Transform).Position[0] += 100
		if err := s.Teleport(root); err != nil {
			tb.Fatal(err)
		}
	}
	if full {
		store.ForceFullPropagate(s)
	}
	s.Propagate()
	// Animation places a visual after propagation. Its interpolation
	// history must also reset when the actor teleports.
	visual := es[actorStride+2]
	pose := *s.Get(visual, world.GlobalTransformComponentID).(*world.GlobalTransform)
	pose.Position[1] = float32(step%5 + 1)
	s.Place(visual, pose)
}

func TestSparseRuntimeTick(t *testing.T) {
	got, ref := newRuntimeScene(t, 16), newRuntimeScene(t, 16)
	got.s.ChangedTransforms(got.s.Changes(), nil)
	visual := got.entities[actorStride+2]
	current := got.s.Get(visual, world.GlobalTransformComponentID).(*world.GlobalTransform)
	for step := range 64 {
		wantPrev := *current
		got.tick(t, step, false)
		ref.tick(t, step, true)
		diffCompare(t, 0, step, got.s, ref.s)
		if got.s.Changes() != ref.s.Changes() {
			t.Fatalf("tick %d: changes %d, want %d", step, got.s.Changes(), ref.s.Changes())
		}
		if step%16 == 3 {
			wantPrev = *current
		}
		if prev, ok := got.s.Previous(visual); !ok || !sameGlobal(prev, wantPrev) {
			t.Fatalf("tick %d: visual previous pose %v (%v), want %v", step, prev, ok, wantPrev)
		}
	}
}

func BenchmarkSparseRuntimeTick(b *testing.B) {
	g := newRuntimeScene(b, 64)
	g.s.ChangedTransforms(g.s.Changes(), nil)
	// Prime the scratch buffers used by both kinds of reparenting.
	for step := range 64 {
		g.tick(b, step, false)
	}
	b.ReportAllocs()
	step := 64
	for b.Loop() {
		g.tick(b, step, false)
		step++
	}
}
