package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/trogonengine/worlds/life"
)

var allOptions = life.Options{Routines: true, Roaming: true, Errands: true, PersistentDrops: true}

func start(t *testing.T, opts life.Options) *game {
	t.Helper()
	g, err := newGame(12, opts)
	if err != nil {
		t.Fatal(err)
	}
	return g
}
func encoded(t *testing.T, g *game) []byte {
	t.Helper()
	data, err := g.encode()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func walk(t *testing.T, g *game, to cell) {
	t.Helper()
	path := g.net.Route(g.player, to)
	if len(path) == 0 {
		t.Fatal("no path", g.player, to)
	}
	for _, c := range path[1:] {
		g.tick(c.X-g.player.X, c.Z-g.player.Z)
		for range stepTicks {
			g.tick(0, 0)
		}
		if g.player != c {
			t.Fatalf("blocked walking into %v from %v", c, g.player)
		}
	}
}

func TestAllOptions(t *testing.T) {
	for mask := range 16 {
		o := life.Options{Routines: mask&1 != 0, Roaming: mask&2 != 0, Errands: mask&4 != 0, PersistentDrops: mask&8 != 0}
		g := start(t, o)
		before := encoded(t, g)
		g.drop()
		g.talk()
		g.alarm()
		if mask == 0 && !bytes.Equal(before, encoded(t, g)) {
			t.Fatal("disabled commands changed state")
		}
		_, active := g.active()
		if active != o.Errands || (len(g.town.GroundItems(g.net.Region)) == 1) != o.PersistentDrops {
			t.Fatal("independent options", mask)
		}
		a, ok := g.town.Lookup("NIA")
		if ok != (o.Roaming || o.Routines || o.Errands) || (a.Activity == "shelter") != o.Routines {
			t.Fatal("unexpected resident state", mask, a)
		}
		saved := encoded(t, g)
		copy := start(t, o)
		if err := copy.decode(saved); err != nil || !bytes.Equal(saved, encoded(t, copy)) {
			t.Fatal("round trip", mask, err)
		}
	}
}

// Save an active delivery and two drops, move beyond the local draw
// region, and recover in a separate process with fresh engine state.
func TestRestart(t *testing.T) {
	g := start(t, allOptions)
	hub := g.net.Landmarks[0].Cell
	const key = "TROGON_VILLAGE_TEST_SLOT"
	if path := os.Getenv(key); path != "" {
		if err := g.load(path); err != nil {
			t.Fatal(err)
		}
		j, ok := g.active()
		if !ok || g.rewards != 0 || g.player != g.net.Landmarks[2].Cell || len(g.town.GroundItems(g.net.Region)) != 2 {
			t.Fatal("missing progress")
		}
		// Resolve the moving recipient's current cell, not its home.
		for attempts := 0; attempts < 12; attempts++ {
			target, _ := g.town.Lookup(j.To)
			if nearby(g.player, target.Position) {
				break
			}
			walk(t, g, target.Position)
		}
		g.talk()
		if g.rewards != 1 {
			t.Fatal("delivery did not complete", g.message)
		}
		if err := g.town.Deliver(j, g.player); err == nil {
			t.Fatal("repeated delivery")
		}
		walk(t, g, hub)
		g.pickup()
		if err := g.save(path); err != nil {
			t.Fatal(err)
		}
		return
	}
	g.talk()
	g.drop()
	g.selected = 1
	g.drop()
	walk(t, g, g.net.Landmarks[2].Cell)
	if len(g.town.GroundItems(g.visibleRegion())) != 0 {
		t.Fatal("out-of-region items still drawn")
	}
	g.alarm()
	g.wait()
	slot := filepath.Join(t.TempDir(), "my village.save")
	if err := g.save(slot); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestRestart$")
	cmd.Env = append(os.Environ(), key+"="+slot)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	if err := g.load(slot); err != nil {
		t.Fatal(err)
	}
	it, ok := g.town.FindItem("HAMMER")
	ground := g.town.GroundItems(g.net.Region)
	if !ok || it.Holder != life.Player || g.rewards != 1 || len(ground) != 1 || ground[0].ID != "LANTERN" || ground[0].Placement.Cell != hub {
		t.Fatalf("invalid final state: %+v %+v", it, ground)
	}
	if _, active := g.active(); active {
		t.Fatal("completed errand reappeared")
	}
}

func TestBadSaveNeverReplacesCampaign(t *testing.T) {
	slot := filepath.Join(t.TempDir(), "slot")
	g := start(t, allOptions)
	g.drop()
	if err := g.save(slot); err != nil {
		t.Fatal(err)
	}
	other := start(t, life.Options{PersistentDrops: true})
	reset := encoded(t, other)
	if other.load(slot) == nil || other.save(slot) == nil || !bytes.Equal(reset, encoded(t, other)) {
		t.Fatal("incompatible options accepted")
	}
	want := encoded(t, g)
	if err := g.load(slot); err != nil || !bytes.Equal(want, encoded(t, g)) {
		t.Fatal(err)
	}
	if err := os.WriteFile(slot, want[:len(want)/2], 0600); err != nil {
		t.Fatal(err)
	}
	if g.load(slot) == nil || g.save(slot) == nil || !bytes.Equal(want, encoded(t, g)) {
		t.Fatal("corrupt file replaced state")
	}
	got, err := os.ReadFile(slot)
	if err != nil || !bytes.Equal(got, want[:len(want)/2]) {
		t.Fatal("original bytes changed", err)
	}
}

func TestEveryRoadIsWalkable(t *testing.T) {
	g := start(t, life.Options{})
	for _, l := range g.net.Landmarks {
		walk(t, g, l.Cell)
	}
}

func TestWrongSeedWithSimulationOff(t *testing.T) {
	g := start(t, life.Options{})
	other, err := newGame(26, life.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if g.decode(encoded(t, other)) == nil {
		t.Fatal("wrong map accepted")
	}
}
