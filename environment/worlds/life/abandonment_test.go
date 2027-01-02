package life_test

import (
	"bytes"
	"testing"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds/life"
	"github.com/trogonengine/trogon/foundation/core"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestAbandonmentAndClaim(t *testing.T) {
	cfg := objectConfig(t, 0)
	cfg.AbandonedLifetime = 10
	cfg.Residents = residents()
	cfg.Options.Errands = true
	hub, away := cfg.Network.Landmarks[0].Cell, cfg.Network.Landmarks[1].Cell
	a := campaign(t, cfg)
	for _, id := range []string{"held", "ordinary", "claimed", "expires", "air"} {
		check(t, a.AddItem(carried(id)))
		if id != "held" && id != "air" {
			check(t, a.Drop(life.Player, id, life.Placement{Cell: hub}))
		}
	}
	check(t, a.Throw(life.Player, "air", life.Placement{Cell: hub, OffsetCM: [3]int32{0, 120, 0}}, [3]int32{}))
	check(t, a.AllowPickup(life.Player, "claimed", "Rui"))
	before := save(t, a)
	if a.AbandonItem("Rui", "claimed") == nil || a.AbandonItem(life.Player, "held") == nil || a.AbandonItem(life.Player, "air") == nil || !bytes.Equal(before, save(t, a)) {
		t.Fatal("invalid abandonment changed custody")
	}
	check(t, a.AbandonItem(life.Player, "claimed"))
	check(t, a.AbandonItem(life.Player, "expires"))
	check(t, a.Restore(save(t, a)))
	if it, _ := a.FindItem("claimed"); !it.Abandoned || it.Owner != "" || it.PickupBy != "" || it.CleanupAt != 10 {
		t.Fatal(it)
	}
	a.Advance(9)
	check(t, a.PickUp("Rui", "claimed", hub))
	if a.PickUp(life.Player, "claimed", hub) == nil {
		t.Fatal("claimed twice")
	}
	check(t, a.Drop("Rui", "claimed", life.Placement{Cell: hub}))
	check(t, a.Settle("claimed", life.Placement{Cell: away}))
	a.SetRegion(procedural.Region{})
	b := campaign(t, cfg)
	check(t, b.Restore(save(t, a)))
	a.Advance(1)
	for range 60 {
		b.Step(60)
	}
	for _, w := range []*life.Town{a, b} {
		if _, ok := w.FindItem("expires"); ok {
			t.Fatal("expired item survived")
		}
		if it, ok := w.FindItem("ordinary"); !ok || it.Owner != life.Player {
			t.Fatal("ordinary drop removed")
		}
		if it, ok := w.FindItem("claimed"); !ok || it.Owner != "Rui" || it.Abandoned || it.CleanupAt != 0 {
			t.Fatal(it)
		}
		job, err := w.Request("Rui", hub)
		check(t, err)
		if job.ItemID != "claimed" || w.AbandonItem("Rui", "claimed") == nil {
			t.Fatal("claim missing from errand index, or objective removed", job)
		}
		w.Advance(life.Day)
		check(t, w.Restore(save(t, w)))
	}
	cfg.AbandonedLifetime++
	if campaign(t, cfg).Restore(save(t, a)) == nil {
		t.Fatal("accepted incompatible cleanup policy")
	}
}

func TestAbandonmentProtection(t *testing.T) {
	cfg := objectConfig(t, 0)
	cfg.Residents = residents()
	cfg.Options.Errands = true
	w := campaign(t, cfg)
	hub, away := cfg.Network.Landmarks[0].Cell, cfg.Network.Landmarks[1].Cell
	for _, id := range []string{"protected", "spare"} {
		check(t, w.AddItem(life.Item{ID: id, Kind: "tool", Count: 1, Owner: "Rui", Placement: life.Placement{Cell: away}, Protected: id == "protected"}))
	}
	if w.AbandonItem("Rui", "protected") == nil {
		t.Fatal("abandoned a protected item")
	}
	check(t, w.AbandonItem("Rui", "spare"))
	w.Advance(100 * life.Day)
	check(t, w.Restore(save(t, w)))
	if it, ok := w.FindItem("spare"); !ok || !it.Abandoned || it.CleanupAt != 0 {
		t.Fatal("default cleanup removed item")
	}
	job, err := w.Offer("Rui", hub)
	check(t, err)
	if job.ItemID != "" {
		t.Fatal("protected or abandoned item offered", job)
	}
	for _, it := range []life.Item{
		{ID: "bad", Kind: "tool", Count: 1, Abandoned: true, Protected: true},
		{ID: "bad", Kind: "tool", Count: 1, Abandoned: true, Owner: life.Player},
		{ID: "bad", Kind: "tool", Count: 1, CleanupAt: w.Time() + 1},
	} {
		if w.AddItem(it) == nil {
			t.Fatal("accepted invalid state", it)
		}
	}
}

func TestCleanupCheckpointAndSpawnBudget(t *testing.T) {
	cfg := objectConfig(t, 6)
	cfg.AbandonedLifetime = 1
	cfg.ItemSpawnBudget = 1
	for i := range cfg.Items {
		cfg.Items[i].Owner = life.Player
	}
	app := engine(t, store.NewSimulation(), life.NewPlugin(cfg))
	w := create(t, app, "cleanup", core.WorldPlay)
	a, _ := life.Of(w)
	s, _ := cw.StoreOf(w)
	step(t, app, w, 1)
	before := w.StateHash()
	for _, i := range []int{0, 3} {
		check(t, a.AbandonItem(life.Player, cfg.Items[i].ID))
	}
	pending := w.StateHash()
	if pending == before {
		t.Fatal("abandonment missing from replay hash")
	}
	restore, err := w.CheckpointResources()
	check(t, err)
	tick := w.Tick()
	var final uint64
	for i := range 2 {
		a.Advance(1)
		step(t, app, w, 5)
		if s.Len() != 4 || a.PendingItemSpawns() != 0 {
			t.Fatal("stale projection or queue", s.Len())
		}
		for _, j := range []int{0, 3} {
			if _, ok := s.Lookup(life.ItemEntity(cfg.Items[j].ID)); ok {
				t.Fatal("expired root survived")
			}
		}
		if i == 1 && final != w.StateHash() {
			t.Fatal("rewind diverged")
		}
		final = w.StateHash()
		check(t, w.RestoreResources(restore))
		check(t, w.SetTick(tick))
		if w.StateHash() != pending {
			t.Fatal("checkpoint lost deadline")
		}
	}
}
