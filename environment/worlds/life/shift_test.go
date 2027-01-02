package life

import (
	"fmt"
	"runtime"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
)

// shiftTown has residents spread over the landmarks who all leave for
// another one at the same second.
func shiftTown(tb testing.TB, half int32, landmarks, residents int) *Town {
	tb.Helper()
	terrain, err := worlds.New(worlds.DefaultConfig())
	if err != nil {
		tb.Fatal(err)
	}
	cfg := worlds.DefaultRoadConfig()
	cfg.Region = procedural.Region{MinX: -half, MinZ: -half, MaxX: half, MaxZ: half}
	cfg.Landmarks = landmarks
	roads, err := terrain.Roads(cfg)
	if err != nil {
		tb.Fatal(err)
	}
	n, err := roads.Generate(tb.Context(), 42, 0)
	if err != nil {
		tb.Fatal(err)
	}
	people := make([]Resident, residents)
	for i := range people {
		home, work := n.Landmarks[i%len(n.Landmarks)].Name, n.Landmarks[(i*7+i/len(n.Landmarks)+3)%len(n.Landmarks)].Name
		people[i] = Resident{ID: fmt.Sprintf("r%04d", i), Home: home, Shifts: []Shift{
			{Activity: "home", Place: home}, {Second: 60, Activity: "work", Place: work}}}
	}
	town, err := New(n, Options{Routines: true}, people)
	if err != nil {
		tb.Fatal(err)
	}
	town.Advance(59)
	return town
}

// The tick that starts a shift searches the roads once per goal, not once
// per resident, and gives everyone the way that Route finds.
func TestShiftSearchesOncePerGoal(t *testing.T) {
	town := shiftTown(t, 128, 20, 500)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	town.Advance(2)
	runtime.ReadMemStats(&after)
	left := 0
	for i := range town.data.People {
		p := &town.data.People[i]
		if len(p.route) == 0 {
			continue
		}
		left++
		l, _ := town.net.Landmark(p.shift(60).Place)
		if want := town.Route(p.At, l.Cell); !slices.Equal(p.route, want[1:]) {
			t.Fatalf("%s walks %v, want %v", p.ID, p.route, want[1:])
		}
	}
	if left < 400 {
		t.Fatalf("only %d residents left", left)
	}
	if got, most := after.TotalAlloc-before.TotalAlloc, uint64(4<<20); got > most {
		t.Fatalf("the shift allocates %d bytes, want at most %d", got, most)
	}
	if got := len(town.walks.goals.held); got > len(town.net.Landmarks) {
		t.Fatalf("%d searches for %d goals", got, len(town.net.Landmarks))
	}
}

func BenchmarkShiftChange(b *testing.B) {
	for _, s := range []struct {
		half      int32
		landmarks int
	}{{64, 12}, {256, 40}} {
		b.Run(fmt.Sprintf("%dm", 2*s.half), func(b *testing.B) {
			town := shiftTown(b, s.half, s.landmarks, 500)
			start, err := town.Save()
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				b.StopTimer()
				if err := town.Restore(start); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
				town.Advance(2)
			}
		})
	}
}

// Many different walks stay within the memory set aside for them.
func TestWalkCacheMemory(t *testing.T) {
	var s shelf[int]
	total := 0
	for i := range 3 * maxWalks {
		size := i % 97
		s.put(walkKey{from: procedural.Cell{X: int32(i)}}, i, size, 1000)
		total = 0
		for _, n := range s.sizes {
			total += n
		}
		if total != s.size || total > 1000 || len(s.held) != len(s.order) || len(s.sizes) != len(s.order) || len(s.order) > maxWalks {
			t.Fatalf("holds %d values of size %d, counted %d", len(s.held), total, s.size)
		}
		if _, ok := s.held[walkKey{from: procedural.Cell{X: int32(i)}}]; !ok {
			t.Fatal("dropped the newest")
		}
	}
	if total == 0 {
		t.Fatal("kept nothing")
	}
}
