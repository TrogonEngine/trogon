package store_test

import (
	"fmt"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// Grow one dense archetype through several capacity changes while the
// parent and non-spatial entities stay in their own tables. Resolve each
// component again after a structural edit.
func TestHierarchyAcrossTableGrowth(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	spawn := func(i int) world.Entity {
		t.Helper()
		e, err := s.Spawn(worldtest.ID(i))
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	add := func(i int) world.Entity {
		t.Helper()
		e := spawn(i)
		tr, err := s.Add(e, world.TransformComponentID)
		if err != nil {
			t.Fatal(err)
		}
		tr.(*world.Transform).Position[0] = float32(i)
		return e
	}
	root := add(1)
	for i := range 128 {
		spawn(10000 + i)
	}
	next := 2
	for _, n := range []int{63, 64, 65, 129, 1025, 2049} {
		for ; next <= n+1; next++ {
			e := add(next)
			p, err := s.Add(e, world.ParentComponentID)
			if err != nil {
				t.Fatal(err)
			}
			p.(*world.Parent).Entity = s.ID(root)
		}
		s.HierarchyChanged()
		s.Propagate()
		s.Get(root, world.TransformComponentID).(*world.Transform).Position[0]++
		s.HierarchyChanged()
		s.Propagate()
		dx := s.Get(root, world.TransformComponentID).(*world.Transform).Position[0]
		for i := 2; i < next; i++ {
			e, ok := s.Lookup(worldtest.ID(i))
			if !ok {
				t.Fatalf("missing entity %d at %d", i, n)
			}
			now := s.Get(e, world.GlobalTransformComponentID).(*world.GlobalTransform)
			prev, ok := s.Previous(e)
			want := dx + float32(i)
			if !ok || now.Position[0] != want || prev.Position[0] != want-1 {
				t.Fatalf("child %d at %d rows: current %v, previous %v, want %v and %v", i, n, now.Position[0], prev.Position[0], want, want-1)
			}
		}
	}
}

func BenchmarkBuildHierarchy(b *testing.B) {
	for _, n := range []int{7, 55, 1024, 10000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				benchStore(b, n)
			}
		})
	}
}
