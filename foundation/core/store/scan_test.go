package store_test

import (
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestParentEditsWithBoundPoses(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	for i := range 4 {
		e, err := s.Spawn(worldtest.ID(i))
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []core.ComponentID{cw.TransformComponentID, cw.ParentComponentID} {
			if _, err := s.Add(e, c); err != nil {
				t.Fatal(err)
			}
		}
	}
	a, b, c, d := s.At(0), s.At(1), s.At(2), s.At(3)
	local := func(e cw.Entity) *cw.Transform { return s.Get(e, cw.TransformComponentID).(*cw.Transform) }
	local(a).Position[0], local(b).Position[0] = 1, 2
	local(c).Position[0], local(d).Position[0] = 4, 8
	check := func(want [4]float32) {
		t.Helper()
		for range 2 {
			s.HierarchyChanged()
			s.Propagate()
			for i, e := range [...]cw.Entity{a, b, c, d} {
				if x := s.Get(e, cw.GlobalTransformComponentID).(*cw.GlobalTransform).Position[0]; x != want[i] {
					t.Fatalf("entity %d has x=%g, want %g", i, x, want[i])
				}
			}
		}
	}
	check([4]float32{1, 2, 4, 8})
	// Both leaves move past their new parent, one during the write and
	// one during the scan. Their original sweep positions become holes.
	s.Get(a, cw.ParentComponentID).(*cw.Parent).Entity = s.ID(c)
	ref := core.FieldRef{Entity: s.ID(b), Component: cw.ParentComponentID, Field: 1}
	if err := s.WriteField(ref, core.UUIDValue(s.ID(c))); err != nil {
		t.Fatal(err)
	}
	check([4]float32{5, 6, 4, 8})
	local(a).Position[0] = 3
	local(c).Position[0] = 10
	check([4]float32{13, 12, 10, 8})
	// The new parent comes after the branch, requiring a new sweep.
	s.Get(c, cw.ParentComponentID).(*cw.Parent).Entity = s.ID(d)
	check([4]float32{21, 20, 18, 8})
}

func TestReparentAndTeleportWithCachedOffsets(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	var nodes [5]cw.Entity
	for i := range nodes {
		e, err := s.Spawn(worldtest.ID(i))
		if err != nil {
			t.Fatal(err)
		}
		nodes[i] = e
		for _, id := range []core.ComponentID{cw.TransformComponentID, cw.ParentComponentID} {
			if _, err := s.Add(e, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	a, b, branch, child, leaf := nodes[0], nodes[1], nodes[2], nodes[3], nodes[4]
	local := func(e cw.Entity) *cw.Transform { return s.Get(e, cw.TransformComponentID).(*cw.Transform) }
	link := func(e cw.Entity) *cw.Parent { return s.Get(e, cw.ParentComponentID).(*cw.Parent) }
	for i, e := range nodes {
		local(e).Position[0] = float32(uint(1) << i)
	}
	link(branch).Entity = s.ID(a)
	link(child).Entity = s.ID(branch)
	link(leaf).Entity = s.ID(child)
	check := func(current, previous float32) {
		t.Helper()
		s.Propagate()
		g := s.Get(leaf, cw.GlobalTransformComponentID).(*cw.GlobalTransform)
		p, ok := s.Previous(leaf)
		if !ok || g.Position[0] != current || p.Position[0] != previous {
			t.Fatalf("leaf current %g previous %g (%v), want %g and %g", g.Position[0], p.Position[0], ok, current, previous)
		}
	}
	check(29, 29)
	check(29, 29)
	// Only a translation changes. Every descendant still skips its blend.
	link(branch).Entity = s.ID(b)
	s.HierarchyChanged()
	check(30, 30)
	local(b).Position[0] = 3
	check(31, 30)
	// A teleport without motion must reset interpolation all the way
	// down, even if the last live global was written by a system.
	s.Get(leaf, cw.GlobalTransformComponentID).(*cw.GlobalTransform).Position[0] = 55
	if err := s.Teleport(branch); err != nil {
		t.Fatal(err)
	}
	check(31, 31)
	// Moving a row invalidates the bound parent address. Reparent it
	// after the move and force full composition with a new scale.
	if _, err := s.Add(branch, worldtest.BodyComponentID); err != nil {
		t.Fatal(err)
	}
	local(a).Scale[0] = 2
	link(branch).Entity = s.ID(a)
	s.HierarchyChanged()
	check(57, 57)
	local(a).Position[0]++
	check(58, 57)
}
func TestPreviousWithoutGlobalComponent(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	for i := range 2 {
		e, err := s.Spawn(worldtest.ID(i))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Add(e, cw.TransformComponentID); err != nil {
			t.Fatal(err)
		}
	}
	child, parent := s.At(0), s.At(1)
	if _, err := s.Add(child, cw.ParentComponentID); err != nil {
		t.Fatal(err)
	}
	s.Get(child, cw.TransformComponentID).(*cw.Transform).Position[0] = 3
	s.Propagate()
	if err := s.Remove(child, cw.GlobalTransformComponentID); err != nil {
		t.Fatal(err)
	}
	check := func(want float32) {
		t.Helper()
		s.Propagate()
		if got, ok := s.Previous(child); !ok || got.Position[0] != want {
			t.Fatalf("previous = %v (%v), want x=%g", got, ok, want)
		}
	}
	local := s.Get(child, cw.TransformComponentID).(*cw.Transform)
	local.Position[0] = 7
	check(3)
	check(7)
	// The leaf changes sweep position and skips one blend. The following
	// translation must interpolate from the newly composed position.
	root := s.Get(parent, cw.TransformComponentID).(*cw.Transform)
	root.Position[0] = 20
	s.Get(child, cw.ParentComponentID).(*cw.Parent).Entity = s.ID(parent)
	s.HierarchyChanged()
	check(27)
	root.Position[0] = 23
	check(27)
	check(30)
}

func TestBranchDepthAndTargetReuse(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	spawn := func(id uuid.UUID) cw.Entity {
		t.Helper()
		e, err := s.Spawn(id)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Add(e, cw.TransformComponentID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Add(e, cw.ParentComponentID); err != nil {
			t.Fatal(err)
		}
		return e
	}
	for i := range 5 {
		spawn(worldtest.ID(i))
	}
	a, b, c, d, e := s.At(0), s.At(1), s.At(2), s.At(3), s.At(4)
	local := func(obj cw.Entity) *cw.Transform { return s.Get(obj, cw.TransformComponentID).(*cw.Transform) }
	for i, obj := range []cw.Entity{a, b, c, d, e} {
		local(obj).Position[0] = float32(int(1) << uint(i))
	}
	link := func(child, parent cw.Entity) {
		s.Get(child, cw.ParentComponentID).(*cw.Parent).Entity = s.ID(parent)
		s.HierarchyChanged()
	}
	check := func(depth, cycles int, x float32) {
		t.Helper()
		// Depth must resolve pending links even before propagation.
		if got, ok := s.Depth(e); !ok || got != depth || s.Cycles() != cycles {
			t.Fatalf("depth %d (%v), cycles %d, want %d and %d", got, ok, s.Cycles(), depth, cycles)
		}
		s.Propagate()
		g := s.Get(e, cw.GlobalTransformComponentID).(*cw.GlobalTransform)
		prev, ok := s.Previous(e)
		if g.Position[0] != x || !ok || prev.Position[0] != x {
			t.Fatalf("current %g and previous %g (%v), want %g after reparenting", g.Position[0], prev.Position[0], ok, x)
		}
	}
	link(c, a)
	link(d, c)
	link(e, d)
	check(3, 0, 29)
	s.Propagate()
	link(c, b)
	check(3, 0, 30)
	link(b, a)
	check(4, 0, 31)
	// A cycle needs a rebuild, including when a link breaks it.
	link(c, e)
	check(0, 3, 16)
	link(c, a)
	check(3, 0, 29)

	// The old parent handle is now a different entity. Restore the
	// parent's stable ID in a different slot before the next rebuild.
	id := s.ID(c)
	if err := s.Destroy(c); err != nil {
		t.Fatal(err)
	}
	other := spawn(worldtest.ID(99))
	replacement := spawn(id)
	local(other).Position[0] = 100
	local(replacement).Position[0] = 32
	check(2, 0, 56)
}

func TestSparseSpawnsInStableOrder(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	id := func(i int) uuid.UUID { return uuid.UUID{15: byte(i)} }
	spawn := func(i int) cw.Entity {
		t.Helper()
		e, err := s.Spawn(id(i))
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	for i := 2; i <= 200; i += 2 {
		spawn(i)
	}
	// Remove both a settled and a pending entity, then reuse their IDs.
	old := s.At(49)
	for _, e := range []cw.Entity{old, spawn(51)} {
		if err := s.Destroy(e); err != nil {
			t.Fatal(err)
		}
	}
	for _, i := range []int{199, 1, 201, 100, 51} {
		spawn(i)
	}
	if s.Len() != 104 || s.Alive(old) {
		t.Fatal("wrong live entities after merge")
	}
	for i := range s.Len() {
		e := s.At(i)
		if !s.Alive(e) || i > 0 && s.ID(s.At(i-1)).Compare(s.ID(e)) >= 0 {
			t.Fatalf("invalid entry at index %d", i)
		}
	}
}

// BenchmarkReparentSubtree10k switches a branch between two roots. Both
// parents already precede the branch in the sweep.
func BenchmarkReparentSubtree10k(b *testing.B) {
	s := benchStore(b, 10000)
	e, _ := s.Lookup(worldtest.ID(4))
	p := s.Get(e, cw.ParentComponentID).(*cw.Parent)
	a, z := worldtest.ID(1), worldtest.ID(2)
	for b.Loop() {
		a, z = z, a
		p.Entity = a
		s.HierarchyChanged()
		s.Propagate()
	}
}

// BenchmarkReorderSubtrees10k reverses which branch contains the other.
// Neither is a leaf, and the new parent is later in the current sweep.
func BenchmarkReorderSubtrees10k(b *testing.B) {
	s := benchStore(b, 10000)
	root, a, z := worldtest.ID(1), worldtest.ID(4), worldtest.ID(5)
	e, _ := s.Lookup(a)
	f, _ := s.Lookup(z)
	p := s.Get(e, cw.ParentComponentID).(*cw.Parent)
	q := s.Get(f, cw.ParentComponentID).(*cw.Parent)
	q.Entity = a
	s.HierarchyChanged()
	s.Propagate()
	for b.Loop() {
		p.Entity, q.Entity = z, root
		s.HierarchyChanged()
		s.Propagate()
		p, q = q, p
		a, z = z, a
	}
}
