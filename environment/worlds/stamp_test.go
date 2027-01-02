package worlds

import (
	"maps"
	"math"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/environment/procedural"
)

// stampSize is the patch size the stamping tests mesh with: smaller than
// the roads' own, so a road touches a smaller share of the patches.
const stampSize = 16

// stamped samples the roads' terrain into fresh patches, stamps the
// network into them and returns the patches with the samples and the
// patches of the update.
type stamped struct {
	p         *Patches
	before    map[procedural.Cell]sampleAt // every sample the patches hold
	changed   []procedural.Cell
	evaluated []procedural.Cell
}

type sampleAt struct {
	h int32
	b Biome
}

func stampNetwork(t *testing.T, c RoadConfig, n *Network, workers int) stamped {
	t.Helper()
	s := stamped{p: generate(t, n.Seed, stampSize, c.Region, workers), before: map[procedural.Cell]sampleAt{}}
	a := s.p.area
	for z := a.Min[2]; z < a.Max[2]; z++ {
		for x := a.Min[0]; x < a.Max[0]; x++ {
			h, b := s.p.sample(x, z)
			s.before[procedural.Cell{X: x, Z: z}] = sampleAt{h, b}
		}
	}
	if err := s.p.Stamp(n.Stamps()); err != nil {
		t.Fatal(err)
	}
	var err error
	if s.changed, err = s.p.Update(t.Context(), workers); err != nil {
		t.Fatal(err)
	}
	s.evaluated = slices.Clone(s.p.evaluated)
	return s
}

// For 100 seeds, the roads stamped into terrain patches show in the
// meshes: every sample of the region matches Network.Ground, road cells
// at every level that has a vertex on them, the character walks the
// meshes to every landmark, the shoulders add no cliff, and the update
// regenerates only the patches that hold a stamp.
func TestStampedRoadsShowInTheMeshes(t *testing.T) {
	c := DefaultRoadConfig()
	g := roads(t, c)
	var patches, evaluated, changed, stamps, roadCells, shoulderCells int
	var edgeBefore, edgeAfter, maxPinched int64
	var pinched int
	for seed := range uint64(100) {
		n, err := g.Generate(t.Context(), seed, 0)
		if err != nil {
			t.Fatal(err)
		}
		s := stampNetwork(t, c, n, 0)
		p := s.p
		first, last := p.Range()
		total := int(last.X-first.X+1) * int(last.Z-first.Z+1)

		// Only the patches that hold a stamped cell are evaluated, and
		// only those that read a changed sample report a change.
		hold := map[procedural.Cell]bool{}
		for _, st := range n.Stamps() {
			hold[procedural.Cell{X: floorDiv(st.Cell.X, stampSize), Z: floorDiv(st.Cell.Z, stampSize)}] = true
			if st.Path != n.Road(st.Cell) {
				t.Fatalf("seed %d: stamp %+v", seed, st)
			}
			if st.Path {
				roadCells++
			} else {
				shoulderCells++
			}
		}
		if got := setOf(s.evaluated); !maps.Equal(got, hold) || len(hold) >= total {
			t.Fatalf("seed %d: evaluated %v, want the %d of %d patches holding a stamp %v", seed, s.evaluated, len(hold), total, hold)
		}
		reads := map[procedural.Cell]bool{}
		for cell, was := range s.before {
			if h, b := p.sample(cell.X, cell.Z); (sampleAt{h, b}) != was {
				p.touch(reads, cell.X, cell.Z)
			}
		}
		if !maps.Equal(setOf(s.changed), reads) {
			t.Fatalf("seed %d: changed %v, want %v", seed, s.changed, reads)
		}
		patches += total
		evaluated += len(s.evaluated)
		changed += len(s.changed)
		stamps += len(n.Stamps())

		// Full-detail vertices carry the stamped ground of the whole
		// region, exactly: heights are whole centimetres, so the tolerance
		// is zero beyond the float32 rounding of the same metre value.
		mesh0 := newGround(c.Region)
		levels := p.Levels()
		for z := first.Z; z <= last.Z; z++ {
			for x := first.X; x <= last.X; x++ {
				for lod := range levels {
					for _, v := range mesh(t, p, procedural.Cell{X: x, Z: z}, lod, Seams{lod, lod, lod, lod}).Vertices {
						cell := procedural.Cell{X: int32(v.Position[0]), Z: int32(v.Position[2])}
						h, b, ok := n.Ground(cell)
						if !ok {
							continue
						}
						if lod > 0 && !n.Road(cell) {
							continue
						}
						if v.Position[1] != float32(float64(h)/100) || v.Biome != b {
							t.Fatalf("seed %d level %d: vertex %v %s, ground %d cm %s", seed, lod, v.Position, v.Biome, h, b)
						}
						if lod == 0 {
							i := mesh0.at(cell)
							mesh0.height[i], mesh0.biome[i] = int32(math.Round(float64(v.Position[1])*100)), v.Biome
						}
					}
				}
			}
		}
		for i := range mesh0.height {
			cell := mesh0.cell(int32(i))
			if h, b, _ := n.Ground(cell); h != mesh0.height[i] || b != mesh0.biome[i] {
				t.Fatalf("seed %d: mesh at %v is %d cm %s, ground %d cm %s", seed, cell, mesh0.height[i], mesh0.biome[i], h, b)
			}
		}

		// The walk check of Generate, on the meshes: the character reaches
		// every landmark from the hub, along the roads.
		hub := mesh0.at(n.Landmarks[0].Cell)
		reached := mesh0.flood([]int32{hub}, g.walkRule(mesh0))
		for _, l := range n.Landmarks {
			if !reached[mesh0.at(l.Cell)] {
				t.Fatalf("seed %d: %s is off the walk on the meshes", seed, l.Name)
			}
			route := n.Route(n.Landmarks[0].Cell, l.Cell)
			for i := 1; i < len(route); i++ {
				a, b := mesh0.at(route[i-1]), mesh0.at(route[i])
				if r, v, limit := c.Character.Step(mesh0.height[a], mesh0.height[b], mesh0.biome[b]); r != "" {
					t.Fatalf("seed %d: road to %s breaks %s at %v: %d cm, limit %d", seed, l.Name, r, route[i], v, limit)
				}
			}
		}

		// No step beside a road grows past the shoulder limit or the
		// terrain's own step, and the road edges lose their cliffs.
		road := make([]bool, len(mesh0.height))
		for i := range road {
			road[i] = n.Road(mesh0.cell(int32(i)))
		}
		lo, hi := mesh0.banks(road, c.ShoulderCM)
		for i := range mesh0.height {
			a := mesh0.cell(int32(i))
			for _, d := range []procedural.Cell{{X: 1}, {Z: 1}} {
				b := procedural.Cell{X: a.X + d.X, Z: a.Z + d.Z}
				j, ok := mesh0.index(b)
				if !ok {
					continue
				}
				after := abs64(int64(mesh0.height[j]) - int64(mesh0.height[i]))
				raw := abs64(int64(s.before[b].h) - int64(s.before[a].h))
				roadA, roadB := n.Road(a), n.Road(b)
				switch {
				case roadA && roadB:
					if after > c.GradeCM {
						t.Fatalf("seed %d: road climbs %d cm from %v to %v", seed, after, a, b)
					}
				case !roadA && !roadB && after > max(raw, c.ShoulderCM):
					t.Fatalf("seed %d: %v to %v steps %d cm, was %d, shoulder limit %d", seed, a, b, after, raw, c.ShoulderCM)
				}
				if roadA != roadB {
					road, side := int32(i), j
					if roadB {
						road, side = j, int32(i)
					}
					cut := abs64(int64(s.before[mesh0.cell(side)].h) - int64(mesh0.height[road]))
					edgeBefore, edgeAfter = max(edgeBefore, cut), max(edgeAfter, after)
					// Two roads closer than the shoulders allow pinch the
					// band between them; half the pinch adds to the limit.
					limit := c.ShoulderCM
					if pinch := lo[road] - hi[road]; pinch > 0 {
						limit += (pinch + 1) / 2
						pinched++
						maxPinched = max(maxPinched, after)
					}
					if after > limit {
						t.Fatalf("seed %d: road edge %v to %v steps %d cm, limit %d", seed, a, b, after, limit)
					}
				}
			}
		}
	}
	t.Logf("100 seeds: %d stamps (%d road, %d shoulder); %d of %d patches of %d m evaluated, %d changed",
		stamps, roadCells, shoulderCells, evaluated, patches, stampSize, changed)
	t.Logf("steepest road edge: %d cm on the graded ground before the shoulders, %d cm after; %d edges beside pinched road cells, steepest %d cm",
		edgeBefore, edgeAfter, pinched, maxPinched)
	if evaluated >= patches {
		t.Fatal("stamping regenerated every patch")
	}
}

// The WORLDS-01 invariants hold on stamped terrain: adjacent patches meet
// on the same vertices and normals at every pair of levels, corners agree
// in every patch and level, and the meshes do not depend on the workers.
func TestStampedRoadsKeepSeams(t *testing.T) {
	c := DefaultRoadConfig()
	g := roads(t, c)
	for seed := range uint64(4) {
		n, err := g.Generate(t.Context(), seed, 0)
		if err != nil {
			t.Fatal(err)
		}
		want := stampNetwork(t, c, n, 1)
		p := want.p
		first, last := p.Range()
		for z := first.Z; z <= last.Z; z++ {
			for x := first.X; x <= last.X; x++ {
				cell := procedural.Cell{X: x, Z: z}
				if x < last.X {
					checkSeams(t, p, cell, 0)
				}
				if z < last.Z {
					checkSeams(t, p, cell, 2)
				}
				if x > first.X && z > first.Z {
					checkCorner(t, p, cell)
				}
			}
		}
		for _, workers := range []int{3, 16} {
			got := stampNetwork(t, c, n, workers)
			if !slices.Equal(got.changed, want.changed) || !slices.Equal(got.evaluated, want.evaluated) || !slices.Equal(snapshot(t, got.p), snapshot(t, p)) {
				t.Fatalf("seed %d: %d workers changed the stamped patches", seed, workers)
			}
		}
	}
}

// The shoulders cut and fill toward the road and keep terrain that is
// already close.
func TestShouldersBank(t *testing.T) {
	// A road at 0 cm in the middle of a row of cliffs.
	gr := newGround(procedural.Region{MaxX: 9, MaxZ: 1})
	copy(gr.height, []int32{500, 500, 500, 500, 0, -400, -400, 20, -400})
	road := make([]bool, 9)
	road[4] = true
	got := gr.shoulders(gr, road, 30)
	if want := []int32{120, 90, 60, 30, 0, -30, -60, 20, -120}; !slices.Equal(got, want) {
		t.Fatalf("shoulders %v, want %v", got, want)
	}
}

func setOf(cs []procedural.Cell) map[procedural.Cell]bool {
	out := map[procedural.Cell]bool{}
	for _, c := range cs {
		out[c] = true
	}
	return out
}

// BenchmarkStampRoads stamps the default road network of seed 42 into
// its 32 m patches and clears it again, one update each.
func BenchmarkStampRoads(b *testing.B) {
	c := DefaultRoadConfig()
	n, err := roads(b, c).Generate(b.Context(), 42, 0)
	if err != nil {
		b.Fatal(err)
	}
	p := generate(b, 42, c.PatchSize, c.Region, 0)
	stamps := n.Stamps()
	i := 0
	for b.Loop() {
		i++
		s := stamps
		if i%2 == 0 {
			s = nil
		}
		if err := p.Stamp(s); err != nil {
			b.Fatal(err)
		}
		if _, err := p.Update(b.Context(), 0); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRoadsGenerate(b *testing.B) {
	g := roads(b, DefaultRoadConfig())
	for b.Loop() {
		if _, err := g.Generate(b.Context(), 42, 0); err != nil {
			b.Fatal(err)
		}
	}
}
