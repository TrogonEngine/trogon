package nav_test

import (
	"math"
	"slices"
	"testing"

	nav "github.com/trogonengine/trogon/simulation/navigation"
)

// With Bends a straight walk between the points of a path stays on the mesh,
// also inside polygons whose corners do not lie in one plane.
func TestMeshQueryBends(t *testing.T) {
	const n = 65
	heights := make([]float64, n*n)
	for i := range heights {
		x, z := float64(i%n)*.5, float64(i/n)*.5
		heights[i] = float64(1.2*math.Sin(x*.5)) + float64(.8*math.Cos(z*.4))
	}
	cfg := meshConfig(32)
	cfg.TileSize = 160 // one tile: the edges of two need not meet in height
	cfg.Bounds = nav.Bounds{Min: vec{Y: -4}, Max: vec{X: 32, Y: 5, Z: 32}}
	m := bake(t, cfg, append(crates(4, 32), nav.Solid{Shape: nav.SolidGround, Spacing: .5, Width: n, Depth: n, Heights: heights})...)
	plain, bends := nav.MeshQuery{}, nav.MeshQuery{Bends: true}
	added := 0
	for i := range 24 {
		from, to := vec{X: 1 + float64(i)/2, Z: 2}, vec{X: 31, Z: 1 + float64(i)}
		a, b := plain.Find(m, from, to), bends.Find(m, from, to)
		if a.Reason != b.Reason || a.Cost != b.Cost || !slices.Equal(a.Polys, b.Polys) {
			t.Fatalf("walk %d: %v with %v, %v with %v", i, a.Reason, a.Cost, b.Reason, b.Cost)
		}
		// The corners seen from above stay, in order.
		rest := a.Points
		for _, p := range b.Points {
			if len(rest) > 0 && p == rest[0] {
				rest = rest[1:]
			}
		}
		if len(rest) > 0 {
			t.Fatalf("walk %d lost the corners %v", i, rest)
		}
		added += len(b.Points) - len(a.Points)
		for k := range max(1, len(b.Points)) - 1 {
			p, q := b.Points[k], b.Points[k+1]
			for s := range 20 {
				f := float64(s) / 20
				at := vec{X: p.X + (q.X-p.X)*f, Y: p.Y + (q.Y-p.Y)*f, Z: p.Z + (q.Z-p.Z)*f}
				_, ground, ok := m.Nearest(at, vec{X: .01, Y: 3, Z: .01})
				if !ok || math.Abs(ground.Y-at.Y) > cfg.CellHeight+1e-6 {
					t.Fatalf("walk %d leg %d: at %v the ground is %v", i, k, at, ground)
				}
			}
		}
	}
	if added == 0 {
		t.Error("no walk went over a bend")
	}
	find := func() { bends.Find(m, vec{X: 1, Z: 2}, vec{X: 31, Z: 2}) }
	if n := testing.AllocsPerRun(20, find); n != 0 {
		t.Errorf("a warm query allocates %v times", n)
	}
	// Flat ground has no bends.
	flat := bake(t, meshConfig(24), floor(24))
	from, to := vec{X: 1, Z: 1}, vec{X: 20, Z: 13}
	if a, b := plain.Find(flat, from, to), bends.Find(flat, from, to); !slices.Equal(a.Points, b.Points) {
		t.Errorf("on flat ground: %v, want %v", b.Points, a.Points)
	}
}
