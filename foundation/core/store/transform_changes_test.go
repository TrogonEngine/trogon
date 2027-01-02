package store_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestTransformChanges(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	parent, child := worldtest.ID(1), worldtest.ID(2)
	p, _ := s.Spawn(parent)
	c, _ := s.Spawn(child)
	_, _ = s.Add(p, cw.TransformComponentID)
	_, _ = s.Add(c, cw.TransformComponentID)
	link, _ := s.Add(c, cw.ParentComponentID)
	link.(*cw.Parent).Entity = parent
	s.Propagate()
	start := s.Changes()
	if _, ok := s.ChangedTransforms(start, nil); !ok {
		t.Fatal("could not start tracking")
	}
	cw.Write[cw.Transform](nil, s).Get(p).Position[0]++
	s.Propagate()
	expect := func(since uint64, ids ...uuid.UUID) {
		t.Helper()
		got, ok := s.ChangedTransforms(since, nil)
		if !ok || !slices.Equal(got, ids) {
			t.Fatalf("since %d got %v, %t, want %v", since, got, ok, ids)
		}
	}
	expect(start, parent, child)
	next := s.Changes()
	ref := core.FieldRef{Entity: child, Component: cw.TransformComponentID, Field: 1}
	if err := s.WriteField(ref, core.Vec3Value([3]float32{2})); err != nil {
		t.Fatal(err)
	}
	s.Propagate()
	expect(next, child)
	// A second reader can still see the original range.
	expect(start, parent, child, child)
	next = s.Changes()
	var b cw.CommandBuffer
	b.Set(cw.RefID(parent), cw.TransformComponentID, 1, core.Vec3Value([3]float32{3}))
	b.Flush(s, 0)
	s.Propagate()
	expect(next, parent, child)
	next = s.Changes()
	s.Get(c, cw.TransformComponentID).(*cw.Transform).Position[0]++
	s.Propagate()
	expect(next, child)
	s.Touch()
	if _, ok := s.ChangedTransforms(next, nil); ok {
		t.Fatal("unknown edit left history usable")
	}
	after := s.Changes()
	s.TouchTransform()
	expect(after)
	if _, ok := s.ChangedTransforms(next, nil); ok {
		t.Fatal("local edit hid a gap")
	}
	_, _ = s.Spawn(worldtest.ID(3))
	s.TouchTransform()
	if _, ok := s.ChangedTransforms(after, nil); ok {
		t.Fatal("structural edit left history usable")
	}
}

func TestTransformHistoryBounded(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	start := s.Changes()
	s.ChangedTransforms(start, nil)
	for range 65536 {
		s.TouchTransform()
	}
	prefix := []uuid.UUID{worldtest.ID(1)}
	if got, ok := s.ChangedTransforms(start, prefix); ok || !slices.Equal(got, prefix) {
		t.Fatal("lost history should request a full refresh")
	}
	if _, ok := s.ChangedTransforms(s.Changes()-1, nil); !ok {
		t.Fatal("lost recent history")
	}
}

func TestStructureChangedSince(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	prev := s.Changes()
	check := func(want bool) {
		t.Helper()
		if got := s.StructureChangedSince(prev); got != want {
			t.Fatalf("structure from %d to %d changed=%v, want %v", prev, s.Changes(), got, want)
		}
		prev = s.Changes()
	}
	e, _ := s.Spawn(worldtest.ID(1))
	check(true)
	local, _ := s.Add(e, cw.TransformComponentID)
	check(true)
	s.Propagate()
	s.Touch()
	check(false)
	// Many transform changes may overflow the journal without invalidating
	// the handle. A structural edit in the middle must still be visible.
	s.ChangedTransforms(prev, nil)
	for range 5000 {
		local.(*cw.Transform).Position[0]++
		s.TouchTransform()
		s.Propagate()
	}
	check(false)
	if err := s.Remove(e, cw.TransformComponentID); err != nil {
		t.Fatal(err)
	}
	s.TouchTransform()
	check(true)
	if err := s.Destroy(e); err != nil {
		t.Fatal(err)
	}
	check(true)
	if !s.StructureChangedSince(s.Changes() + 1) {
		t.Fatal("future revision was trusted")
	}
}

func TestPropagateChangeCount(t *testing.T) {
	for _, track := range []bool{false, true} {
		s := store.NewStore(worldtest.NewTypes())
		var roots []*cw.Transform
		for i := range 20 {
			e, _ := s.Spawn(worldtest.ID(i + 1))
			tr, _ := s.Add(e, cw.TransformComponentID)
			roots = append(roots, tr.(*cw.Transform))
		}
		s.Propagate()
		start := s.Changes()
		if track {
			s.ChangedTransforms(start, nil)
		}
		for i := 0; i < len(roots); i += 2 {
			roots[i].Position[1]++
		}
		s.Propagate()
		s.Propagate() // settling interpolation cannot publish extra changes
		if got := s.Changes() - start; got != 10 {
			t.Fatalf("tracking=%v saw %d changes", track, got)
		}
		if track {
			if ids, ok := s.ChangedTransforms(start, nil); !ok || len(ids) != 10 {
				t.Fatalf("journal has %d entries, valid=%v", len(ids), ok)
			}
		}
	}
}
