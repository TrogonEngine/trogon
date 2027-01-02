package life_test

import (
	"bytes"
	"testing"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds/life"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestShelterAlertOffscreen(t *testing.T) {
	n := network(t, 42)
	home := n.Landmarks[0]
	// Choosing a blocked home must work even when it is the starting
	// cell. A resident already inside it can still walk out.
	names := []string{}
	var nearest string
	steps := 0
	for i := len(n.Landmarks) - 1; i > 0; i-- {
		l := n.Landmarks[i]
		names = append(names, l.Name)
		d := len(n.Route(home.Cell, l.Cell)) - 1
		if steps == 0 || d < steps {
			nearest, steps = l.Name, d
		}
	}
	people := []life.Resident{{ID: "A", Home: home.Name, Shelters: names}, {ID: "B", Home: home.Name}}
	opts := life.Options{Routines: true}
	a, b := town(t, n, opts, people), town(t, n, opts, people)
	for i := range names {
		names[i] = "mutated"
	}
	a.SetRegion(procedural.Region{})
	check(t, a.SetRoadBlocked(home.Cell, true))
	count, err := a.Alert(n.Region, "fire", "", uint32(steps*2+1))
	check(t, err)
	if count != 2 || actor(t, a, "A").Destination != nearest || actor(t, a, "B").Destination != home.Name {
		t.Fatal("wrong fallback or changed default", count, actor(t, a, "A"), actor(t, a, "B"))
	}
	a.Advance(1)
	check(t, b.Restore(save(t, a)))
	a.Advance(uint32(steps - 1))
	for range steps - 1 {
		b.Advance(1)
	}
	dest, _ := n.Landmark(nearest)
	if !bytes.Equal(save(t, a), save(t, b)) || actor(t, a, "A").Position != dest.Cell || actor(t, a, "B").Position != home.Cell {
		t.Fatal("offscreen and restored travel disagree", actor(t, a, "A"), actor(t, b, "A"))
	}
	for _, w := range []*life.Town{a, b} {
		check(t, w.SetRoadBlocked(home.Cell, false))
		if actor(t, w, "A").Destination != home.Name {
			t.Fatal("reopened primary did not preempt shelter")
		}
		w.Advance(uint32(steps + 1))
		if got := actor(t, w, "A"); got.Activity != "idle" || got.Position != home.Cell {
			t.Fatal("did not return and resume schedule", got)
		}
	}
}

func TestShelterRoadCutAndCheckpoint(t *testing.T) {
	n := network(t, 42)
	hub, primary, alt := n.Landmarks[0], n.Landmarks[1], n.Landmarks[2]
	route := n.Route(hub.Cell, primary.Cell)
	// Block a road short of the primary while leaving the shelter reachable.
	var gate procedural.Cell
	found := false
	for _, c := range route[2 : len(route)-1] {
		blocked := func(v procedural.Cell) bool { return v == c }
		if len(n.RouteAvoiding(route[1], primary.Cell, blocked)) == 0 && len(n.RouteAvoiding(route[1], alt.Cell, blocked)) > 0 {
			gate, found = c, true
			break
		}
	}
	if !found {
		t.Fatal("missing branch")
	}
	cfg := life.Config{Network: n, Options: life.Options{Routines: true}, Residents: []life.Resident{{ID: "A", Home: hub.Name, Shelters: []string{alt.Name}}}}
	plugin := life.NewPlugin(cfg)
	for _, invalid := range [][]string{{"unknown"}, {alt.Name, alt.Name}} {
		cfg.Residents[0].Shelters[0] = "invalid"
		cfg.Residents[0].Shelters = invalid
		if _, err := life.NewCampaign(cfg); err == nil {
			t.Fatal("invalid shelters accepted")
		}
	}
	app := engine(t, store.NewSimulation(), plugin)
	w := create(t, app, "shelters", core.WorldPlay)
	a, _ := life.Of(w)
	check(t, a.Respond("A", "emergency", primary.Name, 5000))
	a.Advance(1)
	check(t, a.SetRoadBlocked(gate, true))
	if actor(t, a, "A").Destination != alt.Name {
		t.Fatal("missed road cut")
	}
	cp, err := w.CheckpointResources()
	check(t, err)
	hash := w.StateHash()
	check(t, a.SetRoadBlocked(alt.Cell, true))
	a.Advance(100)
	if actor(t, a, "A").Position != route[1] {
		t.Fatal("walked while cut off")
	}
	check(t, a.SetRoadBlocked(alt.Cell, false))
	a.Advance(500)
	if actor(t, a, "A").Position != alt.Cell {
		t.Fatal("failed to leave after shelter reopened")
	}
	check(t, w.RestoreResources(cp))
	if w.StateHash() != hash || actor(t, a, "A").Destination != alt.Name {
		t.Fatal("checkpoint lost shelter")
	}
	check(t, a.Respond("A", "second", hub.Name, 10))
	if actor(t, a, "A").Destination != hub.Name {
		t.Fatal("second response kept old fallback")
	}
}
