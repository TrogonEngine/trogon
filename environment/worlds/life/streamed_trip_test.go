package life_test

import (
	"bytes"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds/life"
	"github.com/trogonengine/trogon/foundation/core"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// A resident evacuates through an unloaded region, claims one of two
// abandoned items at the shelter, then carries it home past its former
// deadline. Replay the trip from mid-route with a different time step.
func TestStreamedShelterRoundTrip(t *testing.T) {
	n := network(t, 42)
	home, shelter := n.Landmarks[0], n.Landmarks[1]
	route := n.Route(home.Cell, shelter.Cell)
	if len(route) < 3 {
		t.Fatal("need a route with a midpoint")
	}
	distance := uint32(len(route) - 1)
	cfg := life.Config{
		Network:           n,
		Options:           life.Options{Routines: true, PersistentDrops: true},
		Residents:         []life.Resident{{ID: "Rui", Home: home.Name, Shelters: []string{shelter.Name}}},
		Items:             []life.Item{carried("left"), carried("taken")},
		AbandonedLifetime: distance + 1,
		ItemSpawnBudget:   1,
	}
	app := engine(t, store.NewSimulation(), life.NewPlugin(cfg))
	w := create(t, app, "evacuation", core.WorldPlay)
	a, _ := life.Of(w)
	store, _ := cw.StoreOf(w)
	project := func(region procedural.Region, want ...uuid.UUID) {
		t.Helper()
		a.SetRegion(region)
		step(t, app, w, 2)
		if store.Len() != len(want) {
			t.Fatalf("at second %d got %d projected roots, want %d", a.Time(), store.Len(), len(want))
		}
		for _, id := range want {
			if _, ok := store.Lookup(id); !ok {
				t.Fatal("missing projection", id)
			}
		}
	}
	cell := func(c procedural.Cell) procedural.Region {
		return procedural.Region{MinX: c.X, MinZ: c.Z, MaxX: c.X + 1, MaxZ: c.Z + 1}
	}
	rui, left, taken := life.ResidentEntity("Rui"), life.ItemEntity("left"), life.ItemEntity("taken")
	for _, it := range cfg.Items {
		check(t, a.Drop(life.Player, it.ID, life.Placement{Cell: shelter.Cell}))
		check(t, a.AbandonItem(life.Player, it.ID))
	}
	project(n.Region, rui, left, taken)
	check(t, a.SetRoadBlocked(home.Cell, true))
	check(t, a.Respond("Rui", "fire", home.Name, 2*distance+1))
	project(procedural.Region{})
	a.Advance(distance / 2)
	cp, err := w.CheckpointResources()
	check(t, err)
	tick := w.Tick()
	mid := save(t, a)
	finish := func(advance func(uint32)) {
		t.Helper()
		advance(distance - distance/2)
		project(cell(shelter.Cell), rui, left, taken)
		check(t, a.PickUp("Rui", "taken", shelter.Cell))
		project(cell(shelter.Cell), rui, left)
		check(t, a.SetRoadBlocked(home.Cell, false))
		project(procedural.Region{})
		advance(distance)
		check(t, a.Drop("Rui", "taken", life.Placement{Cell: home.Cell}))
		project(n.Region, rui, taken)
		if _, ok := a.FindItem("left"); ok {
			t.Fatal("unclaimed item survived unloaded expiry")
		}
		if it, ok := a.FindItem("taken"); !ok || it.Owner != "Rui" || it.CleanupAt != 0 || it.Placement.Cell != home.Cell {
			t.Fatal("lost claim", it)
		}
		if a.PickUp(life.Player, "taken", home.Cell) == nil {
			t.Fatal("former owner reclaimed resident property")
		}
	}
	finish(a.Advance)
	want, hash := save(t, a), w.StateHash()
	check(t, w.RestoreResources(cp))
	check(t, w.SetTick(tick))
	if !bytes.Equal(mid, save(t, a)) || store.Len() != 0 {
		t.Fatal("checkpoint lost offscreen state")
	}
	check(t, a.Restore(mid))
	finish(func(seconds uint32) {
		for range seconds {
			a.Advance(1)
		}
	})
	if !bytes.Equal(want, save(t, a)) || hash != w.StateHash() {
		t.Fatal("restored one-second travel disagrees with fast-forward")
	}
}
