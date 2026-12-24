package world_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/core"
	cw "github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/core/world"
)

func TestTransformChanges(t *testing.T) {
	s := world.NewStore(worldtest.NewTypes())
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
	s := world.NewStore(worldtest.NewTypes())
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
