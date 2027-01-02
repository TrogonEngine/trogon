package life_test

import (
	"bytes"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds/life"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	cp "github.com/trogonengine/trogon/foundation/core/contracts/physics"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/simulation/physics"
)

func TestPassageRetry(t *testing.T) {
	cfg := buildings(t)
	cfg.Options.Errands = true
	door := cfg.Network.Landmarks[0].Cell
	var loaded life.Readiness
	calls := 0
	cfg.Passage = func(*life.Town, life.Destination) life.Readiness {
		calls++
		return loaded
	}
	a := campaign(t, cfg)
	before := save(t, a)
	enter := func() life.Readiness {
		t.Helper()
		_, err := a.EnterInterior("mill", door)
		var pending *life.PassagePending
		if !errors.As(err, &pending) || !bytes.Equal(save(t, a), before) {
			t.Fatalf("premature crossing: %v", err)
		}
		return pending.Readiness
	}
	dst := enter().Destination
	loaded = life.Readiness{Destination: dst, Ground: true, Collision: true, Path: true}
	loaded.Destination.Building = "shop" // same layout, different instance
	if got := enter(); got != (life.Readiness{Destination: dst}) {
		t.Fatal("stale door", got)
	}
	loaded.Destination = dst
	for _, field := range []*bool{&loaded.Collision, &loaded.Ground, &loaded.Path} {
		*field = false
		if got := enter(); got != loaded {
			t.Fatal("lost missing resource", got)
		}
		*field = true
	}
	previous := calls
	check(t, a.SetRoadBlocked(door, true))
	if _, err := a.EnterInterior("mill", door); err == nil || calls != previous {
		t.Fatal("closed door")
	}
	check(t, a.SetRoadBlocked(door, false))
	if _, err := a.EnterInterior("mill", procedural.Cell{X: door.X + 1, Z: door.Z}); err == nil || calls != previous {
		t.Fatal("moved away")
	}
	spawn, err := a.EnterInterior("mill", door)
	check(t, err)
	if spawn != dst.Cell {
		t.Fatal("changed landing")
	}
	_, err = a.ExitInterior(spawn)
	var pending *life.PassagePending
	if !errors.As(err, &pending) || !pending.Destination.Outdoors || pending.Destination.Cell != door || a.ActiveInterior() != "mill" {
		t.Fatal("reused entry on exit", err)
	}
}

// Use a real generated room, physics space and streamed exterior. Keep two
// dormant records as well as the recovery item travelling through the door.
func TestStreamedPassage(t *testing.T) {
	cfg := buildings(t)
	cfg.Options.Errands = true
	cfg.Residents = residents()
	cfg.ItemSpawnBudget = 1
	shop := cfg.Interiors[1]
	hub, door := cfg.Network.Landmarks[0].Cell, cfg.Network.Landmarks[1].Cell
	cfg.Items = []life.Item{
		{ID: "journal", Kind: "book", Owner: "Rui", Count: 1, Condition: 81, Placement: life.Placement{Cell: door}},
		{ID: "crate", Kind: "box", Count: 2, Placement: life.Placement{Cell: hub}},
		{ID: "shelf", Kind: "wood", Count: 1, Placement: life.Placement{Interior: shop.ID}},
	}
	var m *terrain.Map
	var sp cp.Space
	var room procedural.Region
	var route []procedural.Cell
	floorID := uuid.UUID{25}
	cfg.Passage = func(a *life.Town, d life.Destination) life.Readiness {
		r := life.Readiness{Destination: d}
		if d.Building != shop.ID {
			return r
		}
		if !d.Outdoors {
			r.Ground = room.MinX <= d.Cell.X && d.Cell.X < room.MaxX && room.MinZ <= d.Cell.Z && d.Cell.Z < room.MaxZ
			g, ok := sp.Ground(floorID)
			r.Collision = ok && g.Origin[1] == float32(d.FloorCM)/100
			r.Path = len(route) > 0 && route[0] == shop.Layout.Spawn
			return r
		}
		cell, ok := m.PatchCell(float32(d.Cell.X), float32(d.Cell.Z))
		if !ok {
			return r
		}
		if p, ok := m.Patch(cell); ok {
			h, _ := p.At(d.Cell.X, d.Cell.Z)
			r.Ground = h == d.FloorCM
		}
		r.Collision = m.GroundLoaded(cell)
		r.Path = len(a.Route(d.Cell, hub)) > 0
		return r
	}
	app := engine(t, store.NewSimulation(), physics.NewPlugin(), terrain.NewPlugin(terrain.DefaultConfig()), life.NewPlugin(cfg))
	w := create(t, app, "passage", core.WorldPlay)
	a, _ := life.Of(w)
	s, _ := cw.StoreOf(w)
	sp, _ = cp.SpaceOf(w)
	m, _ = terrain.Of(w)
	land, err := s.Spawn(uuid.UUID{1})
	check(t, err)
	_, err = s.Add(land, terrain.TerrainComponentID)
	check(t, err)
	focus, err := s.Spawn(uuid.UUID{2})
	check(t, err)
	tr, err := s.Add(focus, cw.TransformComponentID)
	check(t, err)
	tr.(*cw.Transform).Position = mgl32.Vec3{float32(door.X), 0, float32(door.Z)}
	_, err = s.Add(focus, terrain.FocusComponentID)
	check(t, err)
	step(t, app, w, 3)
	patch, ok := m.PatchCell(float32(door.X), float32(door.Z))
	if !ok || !m.GroundLoaded(patch) {
		t.Fatal("no outdoor ground")
	}
	roots := func(want ...string) {
		t.Helper()
		for _, it := range cfg.Items {
			if _, ok := s.Lookup(life.ItemEntity(it.ID)); ok != slices.Contains(want, it.ID) {
				t.Fatal("unexpected projection", it.ID, want)
			}
		}
	}
	roots("crate", "journal")
	job, err := a.Request("Rui", hub)
	check(t, err)
	check(t, a.PickUp(life.Player, "journal", door))
	before := save(t, a)
	_, err = a.EnterInterior(shop.ID, door)
	var wait *life.PassagePending
	if !errors.As(err, &wait) || !bytes.Equal(before, save(t, a)) {
		t.Fatal("crossed early", err)
	}
	room, ok = shop.RoomRegion(shop.Layout.Spawn)
	if !ok {
		t.Fatal("no room")
	}
	route, err = shop.Layout.Solve()
	check(t, err)
	check(t, sp.SetGround(floorID, cp.Ground{Origin: mgl32.Vec3{float32(room.MinX), float32(shop.FloorCM) / 100, float32(room.MinZ)}, Spacing: float32(shop.Layout.RoomSize), Width: 2, Depth: 2, Heights: make([]float32, 4), Layer: 2}))
	spawn, err := a.EnterInterior(shop.ID, door)
	check(t, err)
	s.Get(focus, terrain.FocusComponentID).(*terrain.Focus).Active = false
	s.Touch()
	step(t, app, w, 2)
	roots("shelf")
	if m.GroundLoaded(patch) || m.Streaming().Resident != 0 {
		t.Fatal("exterior retained")
	}
	slot := filepath.Join(t.TempDir(), "save")
	verify := func(id string, goal procedural.Cell) {
		t.Helper()
		it, ok := a.FindItem("journal")
		if !ok || it.Holder != life.Player || it.Owner != "Rui" || it.Count != 1 || it.Condition != 81 || a.ActiveInterior() != id {
			t.Fatal("custody", it, id)
		}
		if c, ok := a.Objective(job); !ok || c != goal {
			t.Fatal("lost destination", c, goal)
		}
		if !slices.Equal(a.GroundItemsIn("", cfg.Network.Region), cfg.Items[1:2]) || !slices.Equal(a.GroundItemsIn(shop.ID, cfg.Network.Region), cfg.Items[2:]) {
			t.Fatal("duplicate or lost item")
		}
	}
	verify(shop.ID, spawn)
	check(t, a.SaveFile(slot))
	check(t, a.Restore(before))
	check(t, a.LoadFile(slot))
	verify(shop.ID, spawn)
	exitPending := func(ground bool) {
		t.Helper()
		before := save(t, a)
		_, err := a.ExitInterior(spawn)
		if !errors.As(err, &wait) || wait.Ground != ground || wait.Collision || !wait.Path || !bytes.Equal(before, save(t, a)) {
			t.Fatal("unexpected exit", err)
		}
		t.Log(err)
	}
	exitPending(false)
	owner := uuid.UUID{7}
	check(t, m.RequestPatches(owner, terrain.PlayerPath, []procedural.Cell{patch}))
	step(t, app, w, 1)
	exitPending(true)
	s.Get(focus, terrain.FocusComponentID).(*terrain.Focus).Active = true
	s.Touch()
	step(t, app, w, 2)
	m.ReleasePatches(owner)
	at, err := a.ExitInterior(spawn)
	check(t, err)
	if at != door {
		t.Fatal("wrong return", at)
	}
	sp.RemoveGround(floorID)
	step(t, app, w, 2)
	roots("crate")
	verify("", hub)
	outside := save(t, a)
	check(t, a.LoadFile(slot))
	step(t, app, w, 2)
	roots("shelf")
	verify(shop.ID, spawn)
	check(t, a.Restore(outside))
	step(t, app, w, 2)
	roots("crate")
	verify("", hub)
	check(t, a.Deliver(job, hub))
	if a.Deliver(job, hub) == nil {
		t.Fatal("duplicate delivery")
	}
}
