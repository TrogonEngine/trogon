package main

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/core"
	cw "github.com/trogonengine/core/contracts/world"
	"github.com/trogonengine/core/world"
	"github.com/trogonengine/procedural"
	"github.com/trogonengine/worlds/life"
)

// Use two independently streamed windows of the generated Pineford map. A
// restart recreates the authored scene before restoring the player's changes.
func TestWorkshopDelivery(t *testing.T) {
	g := start(t, life.Options{})
	hub, mill := g.net.Landmarks[0].Cell, g.net.Landmarks[2].Cell
	window := func(c cell) procedural.Region {
		return procedural.Region{MinX: c.X, MinZ: c.Z, MaxX: c.X + 1, MaxZ: c.Z + 1}
	}
	table := life.Item{ID: "shop", Kind: "hammer", Count: 1, Condition: 81, Owner: life.Player,
		Placement: life.Placement{Cell: hub, OffsetCM: [3]int32{50, 90, 50}}}
	spare := life.Item{ID: "spare", Kind: "hammer", Count: 1, Condition: 29, Owner: life.Player, Holder: life.Player}
	cfg := life.Config{Network: g.net, Options: life.Options{PersistentDrops: true, Errands: true},
		Residents: []life.Resident{{ID: "TOM", Home: "landmark/1"}}, Items: []life.Item{table, spare}}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	type visit func(at cell, want ...string)
	open := func() (*life.Town, visit) {
		app := core.NewApp(world.NewSimulation(), life.NewPlugin(cfg))
		must(app.Start())
		t.Cleanup(func() { must(app.Shutdown()) })
		w, err := app.CreateWorld(core.WorldConfig{Name: "workshop", Mode: core.WorldPlay, StepOnly: true})
		must(err)
		town, ok := life.Of(w)
		if !ok {
			t.Fatal("missing town")
		}
		store, ok := cw.StoreOf(w)
		if !ok {
			t.Fatal("missing entity store")
		}
		return town, func(at cell, want ...string) {
			t.Helper()
			town.SetRegion(window(at))
			must(w.RequestTicks(1))
			app.Clock().RequestTicks(1)
			must(app.Frame(time.Millisecond))
			count := len(want)
			if at == mill {
				count++ // Tom lives here.
			}
			if len(town.GroundItems(window(at))) != len(want) || store.Len() != count {
				t.Fatal("unexpected item count", at, want)
			}
			for _, id := range []string{table.ID, spare.ID} {
				_, visible := store.Lookup(life.ItemEntity(id))
				if visible != slices.Contains(want, id) {
					t.Fatal("unexpected projection", at, id, visible)
				}
			}
		}
	}
	town, visitRegion := open()
	visitRegion(hub, table.ID)
	must(town.PickUp(life.Player, table.ID, hub))
	visitRegion(hub)
	visitRegion(mill)
	expected := []life.Item{table, spare}
	for i := range expected {
		it := &expected[i]
		it.Holder = ""
		it.Placement = life.Placement{Cell: []cell{mill, hub}[i], OffsetCM: [3]int32{22, 130, 71}, Rotation: [3]int32{0, int32(i+1) * 45000, 0}}
		must(town.Throw(life.Player, it.ID, it.Placement, [3]int32{}))
		it.Placement.OffsetCM[1] = 0
	}
	town.Advance(3 * life.Day)
	if town.Time() != 3*life.Day {
		t.Fatal("campaign clock did not advance")
	}
	landed := town.GroundItems(g.net.Region)
	if len(landed) != 2 {
		t.Fatal(landed)
	}
	for _, it := range expected {
		got, ok := town.FindItem(it.ID)
		if !ok || got != it || town.Airborne(it.ID) {
			t.Fatal("incorrect landing", got, it)
		}
	}
	for range 10 {
		visitRegion(hub, spare.ID)
		visitRegion(mill, table.ID)
	}
	slot := filepath.Join(t.TempDir(), "workshop.save")
	must(town.SaveFile(slot))
	town, visitRegion = open()
	visitRegion(hub, table.ID)
	must(town.LoadFile(slot))
	visitRegion(hub, spare.ID)
	visitRegion(mill, table.ID)
	if !slices.Equal(town.GroundItems(g.net.Region), landed) {
		t.Fatal("restored hammers changed")
	}
	if town.PickUp("TOM", table.ID, mill) == nil {
		t.Fatal("owner permission required")
	}
	must(town.AllowPickup(life.Player, table.ID, "TOM"))
	must(town.PickUp("TOM", table.ID, mill))
	visitRegion(mill)
	must(town.SaveFile(slot))
	town, visitRegion = open()
	must(town.LoadFile(slot))
	visitRegion(mill)
	visitRegion(hub, spare.ID)
	got, ok := town.FindItem(table.ID)
	if !ok || got.Owner != life.Player || got.Holder != "TOM" || got.PickupBy != "" || len(town.GroundItems(g.net.Region)) != 1 {
		t.Fatal("invalid custody after reopening", got)
	}
}
