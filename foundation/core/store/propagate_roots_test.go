package store_test

import (
	"fmt"
	"math"
	"testing"

	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// A node can alternate between a child and a cycle root without any
// component moving. Only its cached global pose is current at a root.
func TestPropagateCycleRoot(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	a, _ := s.Spawn(worldtest.ID(1))
	b, _ := s.Spawn(worldtest.ID(2))
	for _, e := range []cw.Entity{a, b} {
		_, _ = s.Add(e, cw.TransformComponentID)
		_, _ = s.Add(e, cw.ParentComponentID)
	}
	local := s.Get(a, cw.TransformComponentID).(*cw.Transform)
	global := s.Get(a, cw.GlobalTransformComponentID).(*cw.GlobalTransform)
	parent := s.Get(b, cw.ParentComponentID).(*cw.Parent)
	s.Get(a, cw.ParentComponentID).(*cw.Parent).Entity = s.ID(b)
	local.Position[0] = 2
	s.Get(b, cw.TransformComponentID).(*cw.Transform).Position[0] = 10
	check := func(x, prev float32, cycles int) {
		t.Helper()
		s.Propagate()
		p, ok := s.Previous(a)
		if !ok || global.Position[0] != x || p.Position[0] != prev || s.Cycles() != cycles {
			t.Fatalf("global %v previous %v (%v) cycles %d, want %v %v %d", global.Position[0], p.Position[0], ok, s.Cycles(), x, prev, cycles)
		}
	}
	check(12, 12, 0)
	parent.Entity = s.ID(a)
	s.HierarchyChanged()
	check(2, 2, 2)
	local.Position[0] = 4
	check(4, 2, 2)
	// A direct write during settling becomes the next previous pose.
	global.Position[0] = 8
	check(4, 8, 2)
	check(4, 4, 2)
	local.Position[1] = math.Float32frombits(1 << 31)
	check(4, 4, 2)
	if math.Float32bits(global.Position[1]) != 1<<31 {
		t.Fatal("root lost the sign of zero")
	}
	*parent = cw.Parent{}
	s.HierarchyChanged()
	check(14, 14, 0)
	// Reverting to the last pre-cycle local pose must still move the child.
	local.Position[0] = 2
	local.Position[1] = 0
	check(12, 14, 0)
}

func BenchmarkPropagateRoots(b *testing.B) {
	const n = 4096
	for _, moving := range []int{0, 64, n} {
		b.Run(fmt.Sprintf("moving-%d", moving), func(b *testing.B) {
			s := store.NewStore(worldtest.NewTypes())
			for i := range n {
				e, _ := s.Spawn(worldtest.ID(i))
				t, _ := s.Add(e, cw.TransformComponentID)
				t.(*cw.Transform).Position[0] = float32(i)
			}
			s.Propagate()
			s.Propagate()
			poses := make([]*cw.Transform, moving)
			for i := range poses {
				poses[i] = s.Get(s.At(i*n/moving), cw.TransformComponentID).(*cw.Transform)
			}
			b.ReportAllocs()
			for b.Loop() {
				for _, pose := range poses {
					pose.Position[0]++
				}
				s.Propagate()
			}
		})
	}
}
