package studio

import (
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

// checkPlaces compares find, at and marked with a walk through the nodes and
// the group.
func checkPlaces(t *testing.T, s *studio) {
	t.Helper()
	for i := range s.nodes {
		n := &s.nodes[i]
		if got, ok := s.find(n.id); s.at(n.id) != i || !ok || got.id != n.id || got.name != n.name {
			t.Fatal("place of", n.name, s.at(n.id), "want", i)
		}
		if s.marked(n.id) != slices.Contains(s.group, n.id) {
			t.Fatal("mark of", n.name, s.marked(n.id))
		}
	}
	if len(s.places) != len(s.nodes) {
		t.Fatal("the index has", len(s.places), "of", len(s.nodes), "nodes")
	}
	for _, id := range []uuid.UUID{{}, uuid.NewV4()} {
		if _, ok := s.find(id); ok || s.at(id) != -1 || s.marked(id) {
			t.Fatal("found an object that is not there")
		}
	}
}

func TestPlacesFollowTheScene(t *testing.T) {
	cubes := make([]cubeAt, 12)
	for i := range cubes {
		cubes[i] = cubeAt{at: vec{float32(i) * 2, 0, 0}, half: half}
	}
	cubes[1].parent = 1
	cubes[2].parent = 2
	s := cubeStudio(t, cubes...)
	checkPlaces(t, s)
	s.selectAll()
	checkPlaces(t, s)
	all := s.selection()
	if top := s.topmost(all); len(top) != 10 || slices.Contains(top, worldtest.ID(2)) || slices.Contains(top, worldtest.ID(3)) {
		t.Fatal(top)
	}
	if top := s.topmost([]uuid.UUID{worldtest.ID(3), worldtest.ID(1)}); !slices.Equal(top, []uuid.UUID{worldtest.ID(1)}) {
		t.Fatal("under an object in between that is not picked", top)
	}
	// One out of the group and another one in: the length stays.
	s.pick(s.at(all[4]), true)
	checkPlaces(t, s)
	s.pick(s.at(all[4]), true)
	checkPlaces(t, s)
	s.pick(0, false)
	checkPlaces(t, s)
	s.selectAll()
	s.execute(platform.KeyD, true)
	if len(s.nodes) != 24 || len(s.group) != 12 {
		t.Fatal(len(s.nodes), len(s.group), s.status)
	}
	checkPlaces(t, s)
	s.execute(platform.KeyDelete, false)
	checkPlaces(t, s)
	s.execute(platform.KeyZ, true)
	checkPlaces(t, s)
	s.execute(platform.KeyZ, true)
	if len(s.nodes) != 12 {
		t.Fatal(len(s.nodes), s.status)
	}
	checkPlaces(t, s)
	s.selectNone()
	checkPlaces(t, s)
}
