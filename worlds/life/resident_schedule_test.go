package life

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
)

func TestRoamHashCompatibility(t *testing.T) {
	numbers := []uint64{0, 1, 9, 10, 99, 100, 999, 1000, 1 << 32, 1 << 63, ^uint64(0) - 1, ^uint64(0)}
	random := rand.New(rand.NewPCG(42, 91))
	for len(numbers) < 120 {
		numbers = append(numbers, random.Uint64())
	}
	ids := []string{"", "a", "a/2/", "100%", "João 東京", "\x00\xff", strings.Repeat("X", 128)}
	for _, seed := range numbers {
		for _, visit := range numbers {
			for _, id := range ids {
				old := fmt.Sprintf("%d/%d/%s", seed, visit, id)
				var prefix [42]byte
				got := append(roamPrefix(prefix[:0], seed, visit), id...)
				h := fnv.New64a()
				h.Write([]byte(old))
				if !bytes.Equal(got, []byte(old)) || roamHash(seed, visit, id) != h.Sum64() {
					t.Fatalf("changed roaming seed %q", old)
				}
			}
		}
	}
	id := strings.Repeat("x", 2048)
	if n := testing.AllocsPerRun(1000, func() { roamHash(^uint64(0), ^uint64(0), id) }); n != 0 {
		t.Fatalf("roamHash allocated %v objects", n)
	}
}

// Reference the original separate interpolation and movement scans for a
// town with independent residents. A positive rate runs one fixed tick.
func fullResidentScan(t *Town, rate int, seconds uint32) {
	d := &t.data
	if rate > 0 {
		if d.TickRate != rate {
			d.SubTick = d.SubTick * rate / max(1, d.TickRate)
			d.TickRate = rate
		}
		d.SubTick++
		if d.SubTick < rate {
			return
		}
		d.SubTick = 0
		seconds = 1
		for i := range d.People {
			d.People[i].Previous = d.People[i].At
		}
	} else {
		d.SubTick, d.TickRate = 0, 0
	}
	end := d.Second + min(uint64(seconds), ^uint64(0)-d.Second)
	for i := range d.People {
		t.advancePerson(&d.People[i], d.Second, end)
	}
	d.Second = end
	if rate == 0 {
		for i := range d.People {
			d.People[i].Previous = d.People[i].At
		}
	}
}

func TestIndependentScheduleMatchesFullScan(t *testing.T) {
	n := walkTown(t).net
	people := make([]Resident, 64)
	for i := range people {
		r := Resident{ID: fmt.Sprintf("resident-%02d", i), Home: "hub"}
		switch {
		case i == 12 || i == 29:
			r.RestSeconds = 3
		case i%8 == 0:
			r.Shifts = []Shift{{Activity: "home", Place: "hub"}, {Second: 18, Activity: "work", Place: "landmark/1"}, {Second: 91, Activity: "sleep", Place: "hub"}}
		default:
			r.Shifts = []Shift{{Activity: "home", Place: "hub"}}
		}
		people[i] = r
	}
	build := func() *Town {
		v, err := New(n, Options{Routines: true, Roaming: true}, people)
		if err != nil {
			t.Fatal(err)
		}
		v.projection = &projection{}
		return v
	}
	fast, slow := build(), build()
	route := fast.Route(n.Landmarks[0].Cell, n.Landmarks[1].Cell)
	if len(route) < 3 {
		t.Fatal("short test route")
	}
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	var rewind [2]func() error
	var snapshot [2][]byte
	for i := range 185 {
		for side, v := range []*Town{fast, slow} {
			var err error
			switch i {
			case 4:
				must(v.Respond("resident-47", "help", "landmark/1", 15))
			case 22:
				rewind[side], err = v.checkpoint()
			case 25, 65:
				_, err = v.Alert(n.Region, "evacuate", "landmark/1", 13)
			case 34, 47:
				err = v.SetRoadBlocked(route[len(route)/2], i == 34)
			case 53:
				err = rewind[side]()
			case 78:
				snapshot[side], err = v.Save()
			case 117:
				err = v.Restore(snapshot[side])
			}
			must(err)
		}
		rate, seconds := 1, uint32(0)
		switch {
		case i == 100 || i == 155:
			rate, seconds = 0, Day-45
		case i%13 == 0:
			rate, seconds = 0, 4
		case i%7 < 3:
			rate = 2 + i%3
		}
		if rate == 0 {
			fast.Advance(seconds)
		} else {
			fast.Step(rate)
		}
		fullResidentScan(slow, rate, seconds)
		if !reflect.DeepEqual(fast.data, slow.data) {
			t.Fatalf("different time, resident or interpolation after update %d, second %d", i, fast.Time())
		}
		if i == 0 && (len(fast.awake) != 2 || fast.idleUntil != 18) {
			t.Fatalf("expected two roaming residents and a wake at 18, got %v and %d", fast.awake, fast.idleUntil)
		}
	}
}

func TestSettledResidentsWakeAndInterpolate(t *testing.T) {
	n := walkTown(t).net
	town, err := New(n, Options{Routines: true}, []Resident{{ID: "a", Home: "hub", Shifts: []Shift{{Activity: "home", Place: "hub"}}}})
	if err != nil {
		t.Fatal(err)
	}
	town.Advance(1)
	if town.idleUntil != ^uint64(0) {
		t.Fatal("fully settled town scheduled extra work")
	}
	town.projection = &projection{}
	if err = town.Respond("a", "help", "landmark/1", 10000); err != nil {
		t.Fatal(err)
	}
	town.Step(1)
	moving := town.data.People[0]
	if moving.Previous == moving.At || len(moving.route) == 0 {
		t.Fatal("resident did not wake")
	}
	rewind, err := town.checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := town.Save()
	if err != nil {
		t.Fatal(err)
	}
	for _, restore := range []func() error{rewind, func() error { return town.Restore(saved) }} {
		for range len(moving.route) {
			town.Step(1)
		}
		p := &town.data.People[0]
		if p.Previous == p.At {
			t.Fatal("lost interpolation on arrival")
		}
		town.Step(1)
		if p.Previous != p.At || town.idleUntil != p.ResponseUntil {
			t.Fatal("arrival did not settle")
		}
		if err = restore(); err != nil {
			t.Fatal(err)
		}
		town.Step(1)
		if p := &town.data.People[0]; p.Previous != moving.At || p.At != moving.route[0] {
			t.Fatal("restored walk slept through its next step")
		}
		if err = restore(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDenseWalkingMatchesFullScan(t *testing.T) {
	n := walkTown(t).net
	people := make([]Resident, 128)
	for i := range people {
		people[i] = Resident{ID: fmt.Sprintf("walker-%03d", i), Home: "hub", RestSeconds: uint16(1 + i%7)}
		if i%5 == 0 {
			people[i].Shifts = []Shift{{Second: 0, Activity: "walk", Place: "landmark/1"}, {Second: 120, Activity: "back", Place: "hub"}}
		}
	}
	newTown := func() *Town {
		v, err := New(n, Options{Routines: true, Roaming: true}, people)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	fast, slow := newTown(), newTown()
	for tick := range 600 {
		if tick == 90 {
			for _, town := range []*Town{fast, slow} {
				if err := town.Respond("walker-001", "assist", "landmark/1", 44); err != nil {
					t.Fatal(err)
				}
			}
		}
		rate := 1
		if tick%11 == 0 {
			rate = 2
		}
		fast.Step(rate)
		fullResidentScan(slow, rate, 0)
		if !reflect.DeepEqual(fast.data, slow.data) {
			t.Fatalf("different resident state after tick %d", tick)
		}
	}
}
