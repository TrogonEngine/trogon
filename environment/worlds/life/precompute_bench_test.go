package life_test

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/trogonengine/trogon/environment/worlds/life"
)

func population(tb testing.TB, count int, mode string) *life.Town {
	tb.Helper()
	cfg := objectConfig(tb, 0)
	cfg.Options = life.Options{Routines: true, Roaming: true}
	for i := range count {
		r := life.Resident{ID: fmt.Sprintf("resident-%05d", i), Home: "hub"}
		switch mode {
		case "home":
			r.Shifts = []life.Shift{{Activity: "home", Place: "hub"}}
		case "commute":
			// A new destination every 60 seconds, staggered over the minute.
			for j := range 16 {
				r.Shifts = append(r.Shifts, life.Shift{Second: j*60 + i%60, Activity: "commute", Place: []string{"hub", "landmark/1"}[j%2]})
			}
		case "roam":
			r.RestSeconds = 3
		}
		cfg.Residents = append(cfg.Residents, r)
	}
	town, err := life.NewCampaign(cfg)
	if err != nil {
		tb.Fatal(err)
	}
	town.Advance(1)
	return town
}

func BenchmarkResidentSecond(b *testing.B) {
	for _, mode := range []string{"home", "commute", "roam"} {
		b.Run(mode, func(b *testing.B) {
			t := population(b, 1024, mode)
			b.ReportAllocs()
			for b.Loop() {
				t.Step(1)
			}
		})
	}
}

// Force a cold path by reconstructing the derived walks from a snapshot.
// Changes, rests, travel and a day crossing must yield identical saved state.
func TestItineraryReplay(t *testing.T) {
	n := network(t, 42)
	people := residents()
	people = append(people, life.Resident{ID: "Costa", Home: "hub", RoamRadius: 10},
		life.Resident{ID: "Ana", Home: "hub", Shifts: []life.Shift{{Second: 9, Activity: "out", Place: "landmark/1"}, {Second: 77, Activity: "in", Place: "hub"}}})
	opts := life.Options{Routines: true, Roaming: true}
	a, b := town(t, n, opts, people), town(t, n, opts, people)
	h := sha256.New()
	path := a.Route(n.Landmarks[0].Cell, n.Landmarks[1].Cell)
	if len(path) < 3 {
		t.Fatal("short route")
	}
	for i := range 220 {
		for _, w := range []*life.Town{a, b} {
			switch i {
			case 21, 153:
				check(t, w.Respond("Rui", "alert", "hub", 17))
			case 50, 86:
				check(t, w.SetRoadBlocked(path[len(path)/2], i == 50))
			case 112:
				_, err := w.Alert(n.Region, "shelter", "", 7)
				check(t, err)
			}
			switch {
			case i == 146:
				w.Advance(life.Day - 230)
			case i%9 == 0:
				w.Advance(5)
			default:
				w.Step(1)
			}
		}
		x, err := a.Save()
		check(t, err)
		y, err := b.Save()
		check(t, err)
		if !bytes.Equal(x, y) {
			t.Fatalf("different save after step %d (time %d)", i, a.Time())
		}
		h.Write(x)
		check(t, b.Restore(y))
	}
	t.Logf("itinerary trace %x", h.Sum(nil))
}

// Keep a known fraction of the population roaming over the entire day.
// Unlike commute, this fixture never settles into a long overnight pause.
func BenchmarkResidentMixed(b *testing.B) {
	for _, moving := range []int{1, 16, 128, 512} {
		b.Run(fmt.Sprintf("moving-%d", moving), func(b *testing.B) {
			cfg := objectConfig(b, 0)
			cfg.Options = life.Options{Routines: true, Roaming: true}
			for i := range 1024 {
				r := life.Resident{ID: fmt.Sprintf("resident-%05d", i), Home: "hub", RestSeconds: 3}
				if i%(1024/moving) != 0 {
					r.Shifts = []life.Shift{{Activity: "home", Place: "hub"}}
				}
				cfg.Residents = append(cfg.Residents, r)
			}
			town, err := life.NewCampaign(cfg)
			if err != nil {
				b.Fatal(err)
			}
			town.Advance(1)
			b.ReportAllocs()
			for b.Loop() {
				town.Step(1)
			}
		})
	}
}
