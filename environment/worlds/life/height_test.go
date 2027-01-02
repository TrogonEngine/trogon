package life_test

import (
	"math"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds/life"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// What the campaign puts outdoors stands on the ground that is drawn and
// that characters stand on, not on the height of its cell's corner.
func TestStandsOnTheGround(t *testing.T) {
	ground := engine(t, store.NewPlugin(), terrain.NewPlugin(terrain.DefaultConfig()))
	gw := create(t, ground, "ground", core.WorldPlay)
	gs, _ := cw.StoreOf(gw)
	e, err := gs.Spawn(uuid.UUID{1})
	check(t, err)
	_, err = gs.Add(e, terrain.TerrainComponentID)
	check(t, err)
	m, _ := terrain.Of(gw)
	check(t, m.Err())
	n, _ := m.Network()

	for z := n.Region.MinZ; z < n.Region.MaxZ-1; z++ {
		for x := n.Region.MinX; x < n.Region.MaxX-1; x++ {
			for _, at := range [][2]float32{{0, 0}, {.25, .75}, {.75, .25}, {.5, .5}} {
				px, pz := float32(x)+at[0], float32(z)+at[1]
				want, _ := m.Height(px, pz)
				if h, ok := n.Height(px, pz); !ok || h != want {
					t.Fatalf("network height %v at %v,%v, the ground %v", h, px, pz, want)
				}
			}
		}
	}

	app := engine(t, store.NewSimulation(), life.NewPlugin(life.Config{Network: n, Options: life.Options{Roaming: true, PersistentDrops: true},
		Residents: []life.Resident{{ID: "a", Home: "hub"}}, Items: []life.Item{carried("stone")}}))
	w := create(t, app, "main", core.WorldPlay)
	a, _ := life.Of(w)
	s, _ := cw.StoreOf(w)
	above := func(id uuid.UUID) float64 {
		t.Helper()
		e, ok := s.Lookup(id)
		if !ok {
			t.Fatal("missing entity")
		}
		p := s.Get(e, cw.TransformComponentID).(*cw.Transform).Position
		h, _ := m.Height(p[0], p[2])
		return float64(p[1] - h)
	}
	for range 300 {
		a.Advance(1)
		step(t, app, w, 7) // stops between two cells as well
		if d := above(life.ResidentEntity("a")); math.Abs(d) > 1e-4 {
			t.Fatalf("resident %v m above the ground", d)
		}
	}
	for _, c := range []procedural.Cell{{X: 47}, {X: 20, Z: 36}, {X: -37, Z: 24}, {X: 40, Z: 20}, {X: 10, Z: -30}} {
		for _, v := range [][3]int32{{}, {300, 100, 200}, {-300, 100, -200}, {250, 0, -250}} {
			spot := life.Placement{Cell: c, OffsetCM: [3]int32{30, 150, 60}}
			check(t, a.Throw(life.Player, "stone", spot, v))
			step(t, app, w, 1)
			if d := above(life.ItemEntity("stone")); v == ([3]int32{}) && math.Abs(d-1.5) > .02 {
				t.Errorf("released %v m above the ground, want 1.5", d)
			}
			step(t, app, w, 240)
			if d := above(life.ItemEntity("stone")); a.Airborne("stone") || math.Abs(d) > .0051 {
				t.Errorf("thrown from %v at %v: %v m above the ground", c, v, d)
			}
			it, _ := a.FindItem("stone")
			if it.Placement.OffsetCM[1] != 0 {
				t.Errorf("came to rest at %+v", it.Placement)
			}
			check(t, a.PickUp(life.Player, "stone", it.Placement.Cell))
		}
	}
}
