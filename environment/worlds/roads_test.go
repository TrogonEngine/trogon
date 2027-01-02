package worlds

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/trogonengine/trogon/environment/procedural"
)

func TestHeightMatchesGroundSamples(t *testing.T) {
	r := procedural.Region{MinX: -4, MinZ: -3, MaxX: 5, MaxZ: 7}
	n := Network{Region: r, ground: newGround(r)}
	for k := range n.ground.height {
		n.ground.height[k] = int32((k*k*313)%1709) - 911
	}
	// Include both triangles, their shared edge, the final row and
	// column, and a region extending past the generated samples.
	for _, area := range []procedural.Region{r, {MinX: -5, MinZ: -2, MaxX: 4, MaxZ: 9}} {
		n.Region = area
		sample := func(i, j int32) float64 {
			cm, _, _ := n.Ground(procedural.Cell{X: min(i, area.MaxX-1), Z: min(j, area.MaxZ-1)})
			return float64(cm) / 100
		}
		for x := area.MinX * 8; x < area.MaxX*8; x++ {
			for z := area.MinZ * 8; z < area.MaxZ*8; z++ {
				i, j := x>>3, z>>3
				u, v := float64(x&7)/8, float64(z&7)/8
				low, high := sample(i, j), sample(i+1, j+1)
				across := sample(i+1, j)
				if v > u {
					across, u, v = sample(i, j+1), v, u
				}
				want := float32(low + float64(u*(across-low)) + float64(v*(high-across)))
				got, ok := n.Height(float32(x)/8, float32(z)/8)
				if !ok || math.Float32bits(got) != math.Float32bits(want) {
					t.Fatalf("eighths (%d,%d) got %g %t, want %g", x, z, got, ok, want)
				}
			}
		}
	}
}

func roads(t testing.TB, c RoadConfig) *Roads {
	t.Helper()
	tr, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	g, err := tr.Roads(c)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func unreachable(t *testing.T, err error) *Unreachable {
	t.Helper()
	var u *Unreachable
	if !errors.As(err, &u) {
		t.Fatalf("got %v, want an unreachable landmark", err)
	}
	return u
}

// rawGround samples the terrain the roads start from, independently of
// Generate.
func rawGround(t *testing.T, c RoadConfig, seed uint64) func(procedural.Cell) (int32, Biome) {
	t.Helper()
	p := generate(t, seed, c.PatchSize, c.Region, 1)
	return func(c procedural.Cell) (int32, Biome) { return p.sample(c.X, c.Z) }
}

func adjacent(a, b procedural.Cell) bool { return abs(a.X-b.X)+abs(a.Z-b.Z) == 1 }

// stroll walks route on the graded ground with the play limits and fails
// on any step the character could not take.
func stroll(t *testing.T, n *Network, ch Character, route []procedural.Cell) {
	t.Helper()
	for i := 1; i < len(route); i++ {
		a, b := route[i-1], route[i]
		ha, _, okA := n.Ground(a)
		hb, bb, okB := n.Ground(b)
		switch {
		case !okA || !okB || !adjacent(a, b):
			t.Fatalf("seed %d: step %v -> %v leaves the region or jumps", n.Seed, a, b)
		case abs64(int64(hb)-int64(ha)) > ch.StepCM:
			t.Fatalf("seed %d: step %v -> %v climbs %d cm", n.Seed, a, b, hb-ha)
		case bb == Water && -int64(hb) > ch.WadeCM:
			t.Fatalf("seed %d: step into %v is %d cm deep", n.Seed, b, -hb)
		}
	}
}

// For 100 fixed seeds every required landmark is reached. A failure
// prints the diagnostic, which names the seed, the blocked cell and the
// rule.
func TestRoadsReachEveryLandmark(t *testing.T) {
	c := DefaultRoadConfig()
	g := roads(t, c)
	for seed := range uint64(100) {
		n, err := g.Generate(t.Context(), seed, 0)
		if err != nil {
			t.Error(err)
			continue
		}
		if len(n.Landmarks) != 1+c.Landmarks || n.Landmarks[0].Name != HubName || len(n.Roads) != c.Landmarks {
			t.Fatalf("seed %d: %d landmarks, %d roads", seed, len(n.Landmarks), len(n.Roads))
		}
		hub := n.Landmarks[0].Cell
		on := map[procedural.Cell]bool{hub: true}
		for i, r := range n.Roads {
			l := n.Landmarks[i+1]
			if r.Landmark != l.Name || r.Cells[len(r.Cells)-1] != l.Cell || !on[r.Cells[0]] {
				t.Fatalf("seed %d: road %d does not join %s to the network", seed, i, l.Name)
			}
			for j, cell := range r.Cells {
				if j > 0 && !adjacent(r.Cells[j-1], cell) {
					t.Fatalf("seed %d: road to %s jumps at %v", seed, l.Name, cell)
				}
				on[cell] = true
			}
		}
		for cell := range on {
			h, b, _ := n.Ground(cell)
			if !n.Road(cell) || b != Path {
				t.Fatalf("seed %d: road cell %v is %s", seed, cell, b)
			}
			for _, d := range []procedural.Cell{{X: 1}, {Z: 1}} {
				next := procedural.Cell{X: cell.X + d.X, Z: cell.Z + d.Z}
				if hn, _, _ := n.Ground(next); on[next] && abs64(int64(hn)-int64(h)) > c.GradeCM {
					t.Fatalf("seed %d: road climbs %d cm from %v to %v", seed, hn-h, cell, next)
				}
			}
		}
		for _, l := range n.Landmarks[1:] {
			route := n.Route(hub, l.Cell)
			if len(route) == 0 || route[0] != hub || route[len(route)-1] != l.Cell {
				t.Fatalf("seed %d: no route to %s", seed, l.Name)
			}
			stroll(t, n, c.Character, route)
			if h, _, _ := n.Ground(l.Cell); h != l.HeightCM || l.Node != nodeSites {
				t.Fatalf("seed %d: %+v", seed, l)
			}
		}
		// Props come after the corridors: none stands near a road.
		for _, p := range n.Props {
			cell := procedural.Cell{X: p.X, Z: p.Z}
			_, b, _ := n.Ground(cell)
			if b != Forest || n.Reserved(cell) {
				t.Fatalf("seed %d: prop at %v on %s", seed, cell, b)
			}
			for road := range on {
				if abs(road.X-cell.X) <= c.ClearM && abs(road.Z-cell.Z) <= c.ClearM {
					t.Fatalf("seed %d: prop at %v in the corridor of %v", seed, cell, road)
				}
			}
		}
		if len(n.Props) == 0 {
			t.Fatalf("seed %d: no props", seed)
		}
	}
}

// A landmark authored on the same cell for 100 seeds is either reached
// or reported with the seed, a blocked cell that really breaks the named
// rule and the reachable cell next to it.
func TestRoadsReportUnreachableAcrossSeeds(t *testing.T) {
	c := DefaultRoadConfig()
	tower := procedural.Cell{X: 0, Z: 40}
	c.Authored = map[string]procedural.Cell{"tower": tower}
	g := roads(t, c)
	rules := map[string]int{}
	for seed := range uint64(100) {
		n, err := g.Generate(t.Context(), seed, 0)
		if err == nil {
			if l, ok := n.Landmark("tower"); !ok || l.Cell != tower || l.Node != nodeAuthored {
				t.Fatalf("seed %d: tower %+v", seed, l)
			}
			stroll(t, n, c.Character, n.Route(n.Landmarks[0].Cell, tower))
			rules["reached"]++
			continue
		}
		if n != nil {
			t.Fatalf("seed %d: returned a network with %v", seed, err)
		}
		u := unreachable(t, err)
		if u.Seed != seed || u.Landmark != "tower" || u.At != tower || u.Node != nodeAuthored || u.Check != CheckRoad || !adjacent(u.From, u.Blocked) {
			t.Fatalf("seed %d: %+v", seed, *u)
		}
		ground := rawGround(t, c, seed)
		hf, _ := ground(u.From)
		hb, b := ground(u.Blocked)
		var broken bool
		switch u.Rule {
		case RuleWater:
			broken = b == Water && -int64(hb) > c.Character.WadeCM && u.Value == -int64(hb)
		case RuleBiome:
			broken = slices.Contains(c.Exclude, b) && u.Biome == b
		case RuleSlope:
			broken = abs64(int64(hb)-int64(hf)) > c.RiseCM
		}
		if !broken {
			t.Fatalf("seed %d: cell %v (%s, %d cm) from %v (%d cm) does not break rule %s", seed, u.Blocked, b, hb, u.From, hf, u.Rule)
		}
		for _, want := range []string{fmt.Sprintf("seed %d:", seed), fmt.Sprintf("cell %d,%d", u.Blocked.X, u.Blocked.Z), "rule " + u.Rule} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("%q does not name %q", err, want)
			}
		}
		rules[u.Rule]++
	}
	if rules["reached"] == 0 || rules[RuleWater] == 0 || rules[RuleBiome] == 0 {
		t.Fatalf("outcomes %v: want reached, water and biome", rules)
	}
}

// Deliberately broken fixtures: a landmark in a lake, a landmark in an
// excluded forest, a rise limit too low for the terrain and roads graded
// steeper than the character can climb.
// Each diagnostic names the seed, the blocked cell and the rule, and no
// network is published. The cells are goldens for seed 3; the sweep above
// checks that such cells really break their rule.
func TestBrokenRoadFixtures(t *testing.T) {
	lake, grove := procedural.Cell{X: -4, Z: -57}, procedural.Cell{X: -39, Z: -60}
	for _, tc := range []struct {
		name string
		edit func(*RoadConfig)
		want Unreachable
	}{
		{"landmark in a lake", func(c *RoadConfig) { c.Authored = map[string]procedural.Cell{"lake": lake} }, Unreachable{
			Landmark: "lake", At: lake, Node: nodeAuthored, Check: CheckRoad,
			From: procedural.Cell{X: -5, Z: -62}, Blocked: procedural.Cell{X: -4, Z: -62}, Biome: Water,
			Rule: RuleWater, Value: 61, Limit: 40,
		}},
		{"landmark in an excluded forest", func(c *RoadConfig) {
			c.Exclude = []Biome{Rock, Forest}
			c.Authored = map[string]procedural.Cell{"grove": grove}
		}, Unreachable{
			Landmark: "grove", At: grove, Node: nodeAuthored, Check: CheckRoad,
			From: procedural.Cell{X: -37, Z: -60}, Blocked: procedural.Cell{X: -38, Z: -60}, Biome: Forest,
			Rule: RuleBiome,
		}},
		{"terrain steeper than roads may grade", func(c *RoadConfig) { c.RiseCM, c.GradeCM = 10, 10 }, Unreachable{
			Landmark: "landmark/1", At: procedural.Cell{X: 47, Z: 53}, Node: nodeSites, Check: CheckRoad,
			From: procedural.Cell{X: -38, Z: 16}, Blocked: procedural.Cell{X: -37, Z: 16}, Biome: Forest,
			Rule: RuleSlope, Value: 47, Limit: 10,
		}},
		{"roads steeper than the character", func(c *RoadConfig) { c.GradeCM, c.Character.StepCM = 60, 20 }, Unreachable{
			Landmark: "landmark/2", At: procedural.Cell{X: 12, Z: 40}, Node: nodeSites, Check: CheckWalk,
			From: procedural.Cell{X: 24, Z: 31}, Blocked: procedural.Cell{X: 24, Z: 32}, Biome: Path,
			Rule: RuleSlope, Value: 54, Limit: 20,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const seed = 3
			c := DefaultRoadConfig()
			tc.edit(&c)
			n, err := roads(t, c).Generate(t.Context(), seed, 0)
			if n != nil {
				t.Fatal("published a network with an unreachable landmark")
			}
			u := unreachable(t, err)
			want := tc.want
			want.Seed = seed
			if *u != want {
				t.Fatalf("got  %+v\nwant %+v", *u, want)
			}
			for _, s := range []string{"seed 3:", fmt.Sprintf("cell %d,%d", want.Blocked.X, want.Blocked.Z), "rule " + want.Rule} {
				if !strings.Contains(err.Error(), s) {
					t.Fatalf("%q does not name %q", err, s)
				}
			}
			t.Log(err)
		})
	}
}

func TestRoadsDeterministic(t *testing.T) {
	g := roads(t, DefaultRoadConfig())
	const seeds = 20
	run := func(workers int) []*Network {
		out := make([]*Network, seeds)
		var wg sync.WaitGroup
		for w := range workers {
			wg.Go(func() {
				for seed := w; seed < seeds; seed += workers {
					n, err := g.Generate(context.Background(), uint64(seed), workers)
					if err != nil {
						t.Error(err)
						return
					}
					out[seed] = n
				}
			})
		}
		wg.Wait()
		return out
	}
	want := run(1)
	for _, workers := range []int{3, 8} {
		if got := run(workers); !reflect.DeepEqual(got, want) {
			t.Fatalf("%d workers changed the networks", workers)
		}
	}
	if reflect.DeepEqual(want[0].Roads, want[1].Roads) {
		t.Fatal("seeds 0 and 1 share their roads")
	}
}

func TestRoadConfigOwnsAuthoredLandmarks(t *testing.T) {
	c := DefaultRoadConfig()
	tower := procedural.Cell{X: 3, Z: 4}
	c.Authored = map[string]procedural.Cell{"tower": tower}
	g := roads(t, c)
	delete(c.Authored, "tower")
	if got := g.Config().Authored["tower"]; got != tower {
		t.Errorf("editing the input moved the tower to %v", got)
	}
	g.Config().Authored["tower"] = procedural.Cell{X: 1}
	if got := g.Config().Authored["tower"]; got != tower {
		t.Errorf("editing the returned configuration moved the tower to %v", got)
	}
}

func TestRoadConfigRejected(t *testing.T) {
	tr, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	huge := DefaultRoadConfig()
	huge.Region = procedural.Region{MinX: math.MinInt32, MinZ: math.MinInt32, MaxX: math.MaxInt32, MaxZ: math.MaxInt32}
	if _, err := tr.Roads(huge); err == nil {
		t.Error("accepted region exceeding the road cell limit")
	}
	huge = DefaultRoadConfig()
	huge.Landmarks = math.MaxInt
	if _, err := tr.Roads(huge); err == nil {
		t.Error("accepted more generated landmarks than cells")
	}
	for name, edit := range map[string]func(*RoadConfig){
		"empty region":       func(c *RoadConfig) { c.Region = procedural.Region{} },
		"no landmarks":       func(c *RoadConfig) { c.Landmarks = 0 },
		"zero spacing":       func(c *RoadConfig) { c.Spacing = 0 },
		"zero step":          func(c *RoadConfig) { c.Character.StepCM = 0 },
		"zero grade":         func(c *RoadConfig) { c.GradeCM = 0 },
		"reserved name":      func(c *RoadConfig) { c.Authored = map[string]procedural.Cell{"landmark/0": {}} },
		"hub name":           func(c *RoadConfig) { c.Authored = map[string]procedural.Cell{HubName: {}} },
		"outside the region": func(c *RoadConfig) { c.Authored = map[string]procedural.Cell{"far": {X: 64}} },
		"bad patch size":     func(c *RoadConfig) { c.PatchSize = 3 },
	} {
		c := DefaultRoadConfig()
		edit(&c)
		g, err := tr.Roads(c)
		if err == nil {
			_, err = g.Generate(t.Context(), 0, 1)
		}
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestGradingKeepsTheLimit(t *testing.T) {
	// A road climbing 3 m in four steps, then flat, graded to 50 cm.
	gr := newGround(procedural.Region{MaxX: 8, MaxZ: 1})
	copy(gr.height, []int32{0, 0, 300, 300, 300, 300, 0, -1})
	road := []bool{true, true, true, true, true, true, true, true}
	out := gr.graded(road, 50)
	for i := 1; i < len(road); i++ {
		if d := abs64(int64(out.height[i]) - int64(out.height[i-1])); d > 50 {
			t.Fatalf("graded %v climbs %d cm", out.height, d)
		}
	}
	// Flat ground stays as it is.
	flat := newGround(procedural.Region{MaxX: 4, MaxZ: 1})
	copy(flat.height, []int32{120, 120, 120, 120})
	if got := flat.graded(road[:4], 10).height; !slices.Equal(got, flat.height) {
		t.Fatalf("flat road graded to %v", got)
	}
}

func TestClearanceAtCoordinateLimits(t *testing.T) {
	gr := newGround(procedural.Region{MinX: math.MinInt32, MaxX: math.MinInt32 + 3, MinZ: -1, MaxZ: 1})
	set := []bool{true, false, false, false, false, false}
	if got := gr.dilate(set, 1); !slices.Equal(got, []bool{true, true, false, true, true, false}) {
		t.Fatal(got)
	}
	if got := gr.dilate(set, math.MaxInt32); slices.Contains(got, false) {
		t.Fatal(got)
	}
}
