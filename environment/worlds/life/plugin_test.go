package life_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds/life"
	"github.com/trogonengine/trogon/foundation/core"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func engine(t *testing.T, plugins ...core.Plugin) *core.App {
	t.Helper()
	app := core.NewApp(plugins...)
	check(t, app.Start())
	t.Cleanup(func() { check(t, app.Shutdown()) })
	return app
}

func create(t *testing.T, app *core.App, name string, mode core.WorldMode) *core.World {
	t.Helper()
	w, err := app.CreateWorld(core.WorldConfig{Name: name, Mode: mode, StepOnly: mode == core.WorldPlay})
	check(t, err)
	return w
}

func step(t *testing.T, app *core.App, w *core.World, n int) {
	t.Helper()
	for range n {
		check(t, w.RequestTicks(1))
		app.Clock().RequestTicks(1)
		check(t, app.Frame(time.Millisecond))
	}
}

func TestPluginOptIn(t *testing.T) {
	disabled := engine(t, life.NewPlugin(life.Config{}))
	if _, ok := life.Of(create(t, disabled, "empty", core.WorldPlay)); ok {
		t.Fatal("installed disabled plugin")
	}
	cfg := life.Config{Network: network(t, 42), Options: life.Options{Roaming: true}, WorldName: "active", Residents: residents()}
	app := engine(t, store.NewPlugin(), life.NewPlugin(cfg))
	for _, w := range []*core.World{create(t, app, "edit", core.WorldEdit), create(t, app, "other", core.WorldPlay)} {
		if _, ok := life.Of(w); ok {
			t.Fatal("installed on unrelated world")
		}
	}
	w := create(t, app, "active", core.WorldPlay)
	if _, ok := life.Of(w); !ok {
		t.Fatal("missing town")
	}
}

func TestSimulationAndCheckpoint(t *testing.T) {
	cfg := life.Config{Network: network(t, 42), Options: life.Options{Routines: true, Roaming: true, Errands: true}, Residents: residents()}
	p := life.NewPlugin(cfg)
	cfg.Residents[0].Shifts[0].Place = "absent"
	app := engine(t, store.NewSimulation(), p)
	w := create(t, app, "main", core.WorldPlay)
	other := create(t, app, "other", core.WorldPlay)
	a, _ := life.Of(w)
	b, _ := life.Of(other)
	store, _ := cw.StoreOf(w)
	step(t, app, w, 90)
	if a == b || b.Time() != 0 || a.Time() != 1 || a.Fraction(0) != .5 {
		t.Fatal("world clock isolation")
	}
	r := actor(t, a, "Rui")
	e, ok := store.Lookup(life.ResidentEntity(r.ID))
	if !ok || r.Position == r.Previous {
		t.Fatal("resident did not move", r)
	}
	tr := store.Get(e, cw.TransformComponentID).(*cw.Transform)
	if tr.Position[0] != float32(r.Previous.X+r.Position.X+1)/2 || tr.Position[2] != float32(r.Previous.Z+r.Position.Z+1)/2 {
		t.Fatal("wrong interpolated transform", tr, r)
	}
	cp, err := w.CheckpointResources()
	check(t, err)
	hash, tick := w.StateHash(), w.Tick()
	for range 2 {
		check(t, a.Respond("Rui", "shelter", "hub", 4))
		if w.StateHash() == hash {
			t.Fatal("response absent from hash")
		}
		a.SetRegion(procedural.Region{})
		step(t, app, w, 70)
		if store.Len() != 0 || a.Time() != 2 {
			t.Fatal("offscreen simulation")
		}
		check(t, w.RestoreResources(cp))
		check(t, w.SetTick(tick))
		if w.StateHash() != hash || store.Len() != 2 || a.Time() != 1 {
			t.Fatal("checkpoint did not restore")
		}
	}
	step(t, app, w, 30)
	if a.Time() != 2 || store.Len() != 2 {
		t.Fatal("clock or region lost")
	}
}

func TestHiddenResidentsReconcileExternalSpawns(t *testing.T) {
	cfg := life.Config{Network: network(t, 42), Options: life.Options{Roaming: true}, Residents: residents()}
	app := engine(t, store.NewSimulation(), life.NewPlugin(cfg))
	w := create(t, app, "hidden", core.WorldPlay)
	town, _ := life.Of(w)
	s, _ := cw.StoreOf(w)
	step(t, app, w, 3)
	town.SetRegion(procedural.Region{})
	step(t, app, w, 3)
	if s.Len() != 0 {
		t.Fatal("region did not unload")
	}
	start, rev := town.Time(), s.Changes()
	step(t, app, w, 60)
	if town.Time() != start+1 || s.Changes() != rev {
		t.Fatal("hidden residents should advance without writing to the world")
	}
	id := life.ResidentEntity("Rui")
	_, err := s.Spawn(id)
	check(t, err)
	other, err := s.Spawn(life.ResidentEntity("unrelated"))
	check(t, err)
	step(t, app, w, 1)
	if _, ok := s.Lookup(id); ok || !s.Alive(other) {
		t.Fatal("external spawn was not reconciled")
	}
	town.SetRegion(cfg.Network.Region)
	step(t, app, w, 2)
	if _, ok := s.Lookup(id); !ok || !s.Alive(other) {
		t.Fatal("region did not reload")
	}
}

func TestResidentProjectionRebinds(t *testing.T) {
	cfg := life.Config{Network: network(t, 42), Options: life.Options{Roaming: true}, Residents: residents()}
	app := engine(t, store.NewSimulation(), life.NewPlugin(cfg))
	w := create(t, app, "residents", core.WorldPlay)
	s, _ := cw.StoreOf(w)
	step(t, app, w, 4)
	id := life.ResidentEntity("Rui")
	e, ok := s.Lookup(id)
	if !ok {
		t.Fatal("missing resident")
	}
	want := s.Get(e, cw.TransformComponentID).(*cw.Transform).Position
	// Even a direct edit without Touch must be corrected on the next frame.
	s.Get(e, cw.TransformComponentID).(*cw.Transform).Position[1] += 20
	step(t, app, w, 1)
	if got := s.Get(e, cw.TransformComponentID).(*cw.Transform).Position; got != want {
		t.Fatalf("external position survived: %v, want %v", got, want)
	}
	check(t, s.Destroy(e))
	other, err := s.Spawn(life.ResidentEntity("unrelated"))
	check(t, err)
	component, err := s.Add(other, cw.TransformComponentID)
	check(t, err)
	sentinel := mgl32.Vec3{100, 200, 300}
	component.(*cw.Transform).Position = sentinel
	step(t, app, w, 3)
	restored, ok := s.Lookup(id)
	if !ok || s.Get(restored, cw.TransformComponentID).(*cw.Transform).Position != want {
		t.Fatal("resident was not reprojected after slot reuse")
	}
	if s.Get(other, cw.TransformComponentID).(*cw.Transform).Position != sentinel {
		t.Fatal("projection wrote to the reused slot")
	}
}

func TestResidentProjectionRegionSwitch(t *testing.T) {
	n := network(t, 42)
	cfg := life.Config{Network: n, Options: life.Options{Routines: true}}
	for _, home := range n.Landmarks[:2] {
		cfg.Residents = append(cfg.Residents, life.Resident{
			ID: home.Name, Home: home.Name,
			Shifts: []life.Shift{{Activity: "home", Place: home.Name}},
		})
	}
	app := engine(t, store.NewSimulation(), life.NewPlugin(cfg))
	w := create(t, app, "stream", core.WorldPlay)
	town, _ := life.Of(w)
	s, _ := cw.StoreOf(w)
	for _, i := range []int{0, 1, 0} {
		c := n.Landmarks[i].Cell
		town.SetRegion(procedural.Region{MinX: c.X, MaxX: c.X + 1, MinZ: c.Z, MaxZ: c.Z + 1})
		step(t, app, w, 4)
		if _, ok := s.Lookup(life.ResidentEntity(n.Landmarks[i].Name)); !ok || s.Len() != 1 {
			t.Fatalf("wrong resident after region change to %d", i)
		}
		// Reintroduce an out-of-region root while interpolation is cached.
		_, err := s.Spawn(life.ResidentEntity(n.Landmarks[1-i].Name))
		check(t, err)
		step(t, app, w, 1)
		if s.Len() != 1 {
			t.Fatal("out-of-region resident remained live after an external spawn")
		}
	}
}

func TestStreamedDrops(t *testing.T) {
	n := network(t, 42)
	cfg := life.Config{Network: n, Options: life.Options{PersistentDrops: true}, Residents: residents(),
		Items: []life.Item{{ID: "axe", Kind: "tool", Count: 1, Holder: life.Player}},
		OnSpawn: func(b *cw.CommandBuffer, ref cw.Ref, spawn life.Spawn) {
			if spawn.Item.ID == "axe" {
				b.Add(ref, cw.NameComponentID)
			}
		},
	}
	app := engine(t, store.NewSimulation(), life.NewPlugin(cfg))
	w := create(t, app, "main", core.WorldPlay)
	a, _ := life.Of(w)
	store, _ := cw.StoreOf(w)
	c := n.Landmarks[0].Cell
	spot := life.Placement{Cell: c, OffsetCM: [3]int32{25, 12, 75}, Rotation: [3]int32{0, 90000, 0}}
	check(t, a.Drop(life.Player, "axe", spot))
	path := filepath.Join(t.TempDir(), "world.json")
	check(t, a.SaveFile(path))
	step(t, app, w, 1)
	id := life.ItemEntity("axe")
	for range 2 {
		e, ok := store.Lookup(id)
		if !ok || store.Len() != 1 || !store.Has(e, cw.NameComponentID) {
			t.Fatal("spawn failed")
		}
		tr := store.Get(e, cw.TransformComponentID).(*cw.Transform)
		y, _ := n.Height(float32(c.X)+.25, float32(c.Z)+.75)
		if tr.Position.Sub(mgl32.Vec3{float32(c.X) + .25, y + .12, float32(c.Z) + .75}).Len() > .0051 || tr.Rotation.Rotate(mgl32.Vec3{1, 0, 0}).Sub(mgl32.Vec3{0, 0, -1}).Len() > 1e-6 {
			t.Fatal("incorrect placement", tr)
		}
		a.SetRegion(procedural.Region{})
		step(t, app, w, 1)
		if store.Len() != 0 || len(a.GroundItems(n.Region)) != 1 {
			t.Fatal("unload changed custody")
		}
		a.SetRegion(n.Region)
		step(t, app, w, 1)
	}
	check(t, a.PickUp(life.Player, "axe", c))
	step(t, app, w, 1)
	if store.Len() != 0 {
		t.Fatal("still present after pickup")
	}
	check(t, a.AddItem(life.Item{ID: "late", Kind: "tool", Count: 1, Placement: spot}))
	step(t, app, w, 1)
	check(t, a.LoadFile(path))
	step(t, app, w, 1)
	if _, ok := store.Lookup(id); !ok || store.Len() != 1 {
		t.Fatal("stale projections after loading")
	}
	check(t, a.SaveFile(path))
	before := save(t, a)
	bad := []byte("unrelated file")
	check(t, os.WriteFile(path, bad, 0600))
	if a.SaveFile(path) == nil || a.LoadFile(path) == nil || !bytes.Equal(before, save(t, a)) {
		t.Fatal("corrupt slot committed")
	}
	got, err := os.ReadFile(path)
	check(t, err)
	if !bytes.Equal(bad, got) {
		t.Fatal("overwrote unrelated file")
	}
}

func TestPluginFeatureMatrix(t *testing.T) {
	n := network(t, 42)
	for mask := range 16 {
		o := life.Options{Routines: mask&1 != 0, Roaming: mask&2 != 0, Errands: mask&4 != 0, PersistentDrops: mask&8 != 0}
		cfg := life.Config{Options: o, Network: n, Residents: residents(), Items: []life.Item{
			{ID: "key", Kind: "key", Count: 1, Placement: life.Placement{Cell: n.Landmarks[0].Cell}},
		}}
		app := engine(t, store.NewSimulation(), life.NewPlugin(cfg))
		w := create(t, app, "game", core.WorldPlay)
		step(t, app, w, 1)
		s, _ := cw.StoreOf(w)
		a, ok := life.Of(w)
		if ok != (mask != 0) {
			t.Fatal("unexpected campaign", mask)
		}
		want := 0
		if o.PersistentDrops {
			want++
		}
		if o.Roaming || o.Routines || o.Errands {
			want += len(cfg.Residents)
		}
		if s.Len() != want {
			t.Fatalf("mask %d: %d entities, want %d", mask, s.Len(), want)
		}
		if ok {
			before := save(t, a)
			check(t, a.Restore(before))
			if !bytes.Equal(before, save(t, a)) {
				t.Fatal("round trip", mask)
			}
			if mask == 8 && a.Fraction(0) != 1 {
				t.Fatal("objects-only clock")
			}
		}
	}
}
