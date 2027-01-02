package worlds

import (
	"math/rand/v2"
	"runtime"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/environment/procedural"
)

// plainRoute searches the region from the start and takes the sides of a
// cell in order, which says which of several shortest walks is the one.
func plainRoute(n *Network, from, to procedural.Cell, blocked func(procedural.Cell) bool) []procedural.Cell {
	if !n.Road(from) || !n.Road(to) {
		return nil
	}
	came := map[procedural.Cell]procedural.Cell{from: from}
	queue := []procedural.Cell{from}
	for i := 0; i < len(queue); i++ {
		at := queue[i]
		for _, c := range []procedural.Cell{{X: at.X - 1, Z: at.Z}, {X: at.X + 1, Z: at.Z}, {X: at.X, Z: at.Z - 1}, {X: at.X, Z: at.Z + 1}} {
			if _, seen := came[c]; !seen && n.Road(c) && !blocked(c) {
				came[c] = at
				queue = append(queue, c)
			}
		}
	}
	if _, ok := came[to]; !ok {
		return nil
	}
	out := []procedural.Cell{to}
	for c := to; c != from; {
		c = came[c]
		out = append(out, c)
	}
	slices.Reverse(out)
	return out
}

// maze is a network with many ways between any two cells.
func maze(r *rand.Rand, w, d int32) *Network {
	n := &Network{ground: newGround(procedural.Region{MinX: -3, MinZ: 5, MaxX: w - 3, MaxZ: d + 5})}
	n.road = make([]bool, w*d)
	for i := range n.road {
		n.road[i] = r.IntN(6) != 0
	}
	n.paths = newPaths(n.ground, n.road)
	return n
}

// One search from the goal gives the same walks as a search from each
// start, side by side with closures that a walker may leave.
func TestRoutesFromOneSearch(t *testing.T) {
	walks, cut, closed := 0, 0, 0
	for seed := range uint64(40) {
		r := rand.New(rand.NewPCG(seed, 5))
		n := maze(r, 1+int32(r.IntN(14)), 1+int32(r.IntN(14)))
		shut := map[procedural.Cell]bool{}
		for i := range n.road {
			if seed%2 == 0 && r.IntN(7) == 0 {
				shut[n.ground.cell(int32(i))] = true
			}
		}
		blocked := func(c procedural.Cell) bool { return shut[c] }
		to := n.ground.cell(int32(r.IntN(len(n.road))))
		if seed%8 == 0 {
			shut[to] = true
		}
		d := n.Distances(to, blocked)
		if (d != nil) != n.Road(to) {
			t.Fatalf("seed %d: distances from %v, road %v", seed, to, n.Road(to))
		}
		for i := range n.road {
			from := n.ground.cell(int32(i))
			want := plainRoute(n, from, to, blocked)
			if got := n.RouteAvoiding(from, to, blocked); !slices.Equal(got, want) {
				t.Fatalf("seed %d: %v to %v goes %v, want %v", seed, from, to, got, want)
			}
			if d == nil {
				continue
			}
			if shut[to] {
				// Only the walk itself refuses a closed goal.
				closed++
				want = plainRoute(n, from, to, func(c procedural.Cell) bool { return c != to && shut[c] })
			}
			steps, ok := d.Steps(from)
			if got := d.Route(from); !slices.Equal(got, want) || ok != (want != nil) || ok && steps != len(want)-1 {
				t.Fatalf("seed %d: %v to %v goes %v in %d steps, want %v", seed, from, to, got, steps, want)
			}
			if want == nil {
				cut++
			} else {
				walks++
			}
		}
	}
	if walks < 500 || cut < 100 || closed < 20 {
		t.Fatalf("%d walks, %d cut off and %d to a closed goal are too few to tell", walks, cut, closed)
	}
}

// A walk costs what the roads cost, not what the region does.
func TestRouteMemoryFollowsRoads(t *testing.T) {
	c := DefaultRoadConfig()
	c.Region = procedural.Region{MinX: -128, MinZ: -128, MaxX: 128, MaxZ: 128}
	n, err := roads(t, c).Generate(t.Context(), 42, 1)
	if err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	const walks = 100
	runtime.ReadMemStats(&before)
	for i := range walks {
		if len(n.Route(n.Landmarks[i%2].Cell, n.Landmarks[2].Cell)) == 0 {
			t.Fatal("no walk")
		}
	}
	runtime.ReadMemStats(&after)
	if each, region := (after.TotalAlloc-before.TotalAlloc)/walks, uint64(len(n.road)); each > region {
		t.Fatalf("a walk allocates %d bytes in a region of %d cells", each, region)
	}
}
