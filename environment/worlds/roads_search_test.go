package worlds

import (
	"container/heap"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/environment/procedural"
)

// plainQueue and plainRoad are the road search written the plain way: one
// whole search per road, by cost and then by index.
type plainQueue []item

func (q plainQueue) Len() int           { return len(q) }
func (q plainQueue) Less(i, j int) bool { return q[i].before(q[j]) }
func (q plainQueue) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *plainQueue) Push(x any)        { *q = append(*q, x.(item)) }
func (q *plainQueue) Pop() any {
	h := *q
	it := h[len(h)-1]
	*q = h[:len(h)-1]
	return it
}

func plainRoad(raw *ground, road []bool, r rule, target int32) ([]int32, []bool) {
	cost, from, q := make([]int64, len(road)), make([]int32, len(road)), &plainQueue{}
	for i, ok := range road {
		cost[i], from[i] = math.MaxInt64, -1
		if ok {
			cost[i] = 0
			heap.Push(q, item{0, int32(i)})
		}
	}
	var nb [4]int32
	for q.Len() > 0 {
		it := heap.Pop(q).(item)
		if it.cost > cost[it.i] {
			continue
		}
		if it.i == target {
			var path []int32
			for c := target; c >= 0; c = from[c] {
				path = append(path, c)
			}
			slices.Reverse(path)
			return path, nil
		}
		for _, b := range raw.neighbours(it.i, &nb) {
			if c := it.cost + stepCost(raw, road, it.i, b); r(it.i, b).rule == "" && c < cost[b] {
				cost[b], from[b] = c, it.i
				heap.Push(q, item{c, b})
			}
		}
	}
	reached := make([]bool, len(cost))
	for i, c := range cost {
		reached[i] = c != math.MaxInt64
	}
	return nil, reached
}

// broken is ground with cliffs, water and rock, and with few distinct
// heights, so that many ways cost the same.
func broken(r *rand.Rand, w, d int32) *ground {
	gr := newGround(procedural.Region{MaxX: w, MaxZ: d})
	for i := range gr.height {
		gr.height[i] = int32(r.IntN(3)) * 20
		switch k := r.IntN(20); {
		case k < 2:
			gr.height[i] = 500
		case k < 4:
			gr.biome[i] = Rock
		case k < 6:
			gr.biome[i], gr.height[i] = Water, -30
		case k < 12:
			gr.biome[i] = Forest
		default:
			gr.biome[i] = Grass
		}
	}
	return gr
}

// A search that goes on as the network grows lays the same roads as one
// that starts over for each, ties included, and reaches the same cells.
func TestRoadSearchGoesOn(t *testing.T) {
	g := roads(t, DefaultRoadConfig())
	found, lost := 0, 0
	for seed := range uint64(60) {
		r := rand.New(rand.NewPCG(seed, 1))
		raw := broken(r, 9+int32(r.IntN(40)), 9+int32(r.IntN(40)))
		allowed := g.roadRule(raw)
		network := make([]bool, len(raw.height))
		search := newRoadSearch(raw, make([]bool, len(network)), allowed)
		pick := func() int32 { return int32(r.IntN(len(network))) }
		hub := pick()
		network[hub] = true
		search.join(hub)
		for range 12 {
			target := pick()
			want, reached := plainRoad(raw, network, allowed, target)
			got, had := search.to(target)
			if !slices.Equal(got, want) || !slices.Equal(had, reached) {
				t.Fatalf("seed %d: road to %d is %v, want %v", seed, target, got, want)
			}
			if want == nil {
				lost++
				continue
			}
			found++
			for _, c := range got {
				if !network[c] {
					network[c] = true
					search.join(c)
				}
			}
		}
	}
	if found < 100 || lost < 20 {
		t.Fatalf("%d roads and %d without a way are too few to tell", found, lost)
	}
}

// All roads together look at each step a few times, not once per road.
func TestRoadSearchWork(t *testing.T) {
	const size, landmarks = 200, 40
	g := roads(t, DefaultRoadConfig())
	raw := newGround(procedural.Region{MaxX: size, MaxZ: size})
	for i := range raw.biome {
		raw.biome[i] = Grass
	}
	steps := 0
	r := g.roadRule(raw)
	search := newRoadSearch(raw, make([]bool, len(raw.height)), func(a, b int32) blockage { steps++; return r(a, b) })
	search.join(0)
	rnd := rand.New(rand.NewPCG(3, 3))
	for range landmarks {
		cells, _ := search.to(int32(rnd.IntN(len(raw.height))))
		for _, c := range cells {
			if !search.road[c] {
				search.join(c)
			}
		}
	}
	if most := 4 * 4 * len(raw.height); steps > most {
		t.Fatalf("%d steps looked at for %d cells and %d roads, want at most %d", steps, len(raw.height), landmarks, most)
	}
	if n := testing.AllocsPerRun(5, func() {
		q := make(queue, 0, 64)
		for i := range 64 {
			q.push(item{int64(i * 37 % 64), int32(i)})
		}
		for range 64 {
			q.pop()
		}
	}); n > 1 {
		t.Fatalf("the queue allocates %v times for 64 cells", n)
	}
}

// The sweeps find the lowest bank over every cell, as measured from each
// road cell in turn.
func TestBanksReachFromEveryRoad(t *testing.T) {
	for seed := range uint64(20) {
		r := rand.New(rand.NewPCG(seed, 2))
		gr := broken(r, 1+int32(r.IntN(12)), 1+int32(r.IntN(12)))
		road := make([]bool, len(gr.height))
		for i := range road {
			road[i] = r.IntN(8) == 0
		}
		lo, hi := gr.banks(road, 15)
		for i := range road {
			low, high := int64(-math.MaxInt64), int64(math.MaxInt64)
			at := gr.cell(int32(i))
			for j, ok := range road {
				if ok {
					c := gr.cell(int32(j))
					far := 15 * int64(abs(at.X-c.X)+abs(at.Z-c.Z))
					low, high = max(low, int64(gr.height[j])-far), min(high, int64(gr.height[j])+far)
				}
			}
			if lo[i] != low || hi[i] != high {
				t.Fatalf("seed %d: banks at %v are %d to %d, want %d to %d", seed, at, lo[i], hi[i], low, high)
			}
		}
	}
}
