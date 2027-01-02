package life

import (
	"slices"
	"testing"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
)

func walkTown(t *testing.T) *Town {
	t.Helper()
	terrain, err := worlds.New(worlds.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	roads, err := terrain.Roads(worlds.DefaultRoadConfig())
	if err != nil {
		t.Fatal(err)
	}
	n, err := roads.Generate(t.Context(), 42, 1)
	if err != nil {
		t.Fatal(err)
	}
	town, err := New(n, Options{Roaming: true}, []Resident{{ID: "A", Home: "hub"}})
	if err != nil {
		t.Fatal(err)
	}
	return town
}

func TestWalkCacheOwnership(t *testing.T) {
	town := walkTown(t)
	a, b := town.net.Landmarks[0].Cell, town.net.Landmarks[1].Cell
	if town.walks != nil {
		t.Fatal("allocated before first walk")
	}
	path := town.residentPath(a, b)
	if len(path) < 3 {
		t.Fatal("short test route")
	}
	if n := testing.AllocsPerRun(100, func() { town.residentPath(a, b) }); n != 0 {
		t.Fatal("repeated walk allocated", n)
	}
	public := town.Route(a, b)
	public[0] = b
	if path[0] != a {
		t.Fatal("public route mutated the cache")
	}
	if restricted := town.pathFor(walkKey{from: a, to: b, home: a, radius: 1}); len(restricted) > 0 {
		t.Fatal("unrestricted path escaped radius")
	}
	for i := range maxWalks * 2 {
		town.residentPath(a, procedural.Cell{X: int32(i), Z: town.net.Region.MaxZ + 1})
	}
	if len(town.walks.paths.held) != maxWalks || !slices.Equal(path, town.residentPath(a, b)) {
		t.Fatal("eviction changed a live walk or failed to bound entries")
	}
}

func TestWalkCacheRewind(t *testing.T) {
	town := walkTown(t)
	a, b := town.net.Landmarks[0].Cell, town.net.Landmarks[1].Cell
	open, err := town.Save()
	if err != nil {
		t.Fatal(err)
	}
	if len(town.residentPath(a, b)) == 0 {
		t.Fatal("no road")
	}
	if err = town.SetRoadBlocked(b, true); err != nil {
		t.Fatal(err)
	}
	if town.residentPath(a, b) != nil {
		t.Fatal("ignored closure")
	}
	town.projection = &projection{}
	rewind, err := town.checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	if err = town.Restore(open); err != nil {
		t.Fatal(err)
	}
	if len(town.residentPath(a, b)) == 0 {
		t.Fatal("blocked path survived load")
	}
	if err = rewind(); err != nil {
		t.Fatal(err)
	}
	if town.residentPath(a, b) != nil {
		t.Fatal("open path survived checkpoint rewind")
	}
	if err = town.SetRoadBlocked(b, false); err != nil {
		t.Fatal(err)
	}
	if len(town.residentPath(a, b)) == 0 {
		t.Fatal("could not reopen")
	}
}
