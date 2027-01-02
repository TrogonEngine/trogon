package life_test

import (
	"bytes"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds/life"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func twoBenches(t *testing.T) life.Config {
	cfg := workshop(t)
	cfg.Stations = append(cfg.Stations, life.Station{ID: "spare", Slots: []procedural.Cell{cfg.Network.Landmarks[0].Cell}, UseSeconds: 5})
	cfg.Residents[1].Shifts[0].Alternatives = []life.StationChoice{{Station: "spare", PenaltySeconds: 1000}}
	return cfg
}

func TestNeedAndQueueAge(t *testing.T) {
	cfg := workshop(t)
	cfg.Residents[0].Shifts[0].NeedSeconds = 9
	w := campaign(t, cfg)
	if !actor(t, w, "B").UsingStation() || !actor(t, w, "A").Booking.Waiting() {
		t.Fatal("B must go first by need")
	}
	w.Advance(10)
	if !actor(t, w, "B").Booking.Waiting() || !actor(t, w, "A").Travelling {
		t.Fatal("A's wait must eventually outweigh B's priority")
	}
}

func TestAlternativeCapacityAndShift(t *testing.T) {
	cfg := twoBenches(t)
	cfg.Residents[0].Shifts[0].NeedSeconds = 1
	worker := &cfg.Residents[1]
	worker.Shifts = append(worker.Shifts, life.Shift{Second: 4, Activity: "forge", Station: "bench"})
	w := campaign(t, cfg)
	a := actor(t, w, "A")
	if !a.UsingStation() || a.Booking.Station != "spare" || a.Booking.Until != 5 || !actor(t, w, "B").UsingStation() {
		t.Fatal("occupied primary must use spare", a)
	}
	w.Advance(2)
	slices.Reverse(cfg.Residents)
	other := campaign(t, cfg)
	check(t, other.Restore(save(t, w)))
	w.Advance(2)
	if !actor(t, w, "A").Booking.Waiting() {
		t.Fatal("station no longer allowed by shift")
	}
	w.Advance(500)
	for range 502 {
		other.Advance(1)
	}
	if !bytes.Equal(save(t, w), save(t, other)) {
		t.Fatal("time skip and restored replay disagree")
	}
}

func TestAlternativeDistanceAndClosure(t *testing.T) {
	cfg := twoBenches(t)
	cfg.Residents = cfg.Residents[1:]
	s := &cfg.Residents[0].Shifts[0]
	far := cfg.Stations[0].Slots[0]
	near := cfg.Stations[1].Slots[0]
	steps := uint16(len(cfg.Network.Route(near, far)) - 1)
	s.Alternatives[0].PenaltySeconds = steps
	w := campaign(t, cfg)
	if actor(t, w, "A").Booking.Station != "bench" {
		t.Fatal("equal score must prefer primary")
	}
	check(t, w.SetRoadBlocked(far, true))
	if actor(t, w, "A").Booking.Station != "spare" {
		t.Fatal("did not plan around blocked primary")
	}
	check(t, w.SetRoadBlocked(far, false))
	if actor(t, w, "A").Booking.Station != "spare" {
		t.Fatal("reopening preempted an active claim")
	}
	w.Advance(5)
	if actor(t, w, "A").Booking.Station != "bench" {
		t.Fatal("did not reconsider at expiry")
	}
	s.Alternatives[0].PenaltySeconds--
	if actor(t, campaign(t, cfg), "A").Booking.Station != "spare" {
		t.Fatal("shorter effective walk must win")
	}
}

func TestAlternativeValidationAndCheckpoint(t *testing.T) {
	cfg := twoBenches(t)
	cfg.Residents[0].Shifts[0].NeedSeconds = 1
	plugin := life.NewPlugin(cfg)
	for _, id := range []string{"", "absent", "bench"} {
		cfg.Residents[1].Shifts[0].Alternatives[0].Station = id
		if _, err := life.NewCampaign(cfg); err == nil {
			t.Fatal("accepted invalid substitute", id)
		}
	}
	app := engine(t, store.NewSimulation(), plugin)
	w := create(t, app, "alternatives", core.WorldPlay)
	a, _ := life.Of(w)
	if actor(t, a, "A").Booking.Station != "spare" {
		t.Fatal("authored alternatives mutated after plugin creation")
	}
	cp, err := w.CheckpointResources()
	check(t, err)
	hash := w.StateHash()
	check(t, a.Respond("A", "fire", "hub", 50))
	if hash == w.StateHash() || actor(t, a, "A").Booking.Station != "" {
		t.Fatal("interruption did not release slot")
	}
	check(t, w.RestoreResources(cp))
	if w.StateHash() != hash || actor(t, a, "A").Booking.Station != "spare" {
		t.Fatal("checkpoint lost alternate station")
	}
}
