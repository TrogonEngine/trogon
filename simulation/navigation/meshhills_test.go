package nav_test

import (
	"math"
	"math/rand/v2"
	"testing"

	nav "github.com/trogonengine/trogon/simulation/navigation"
)

// hills is ground of size by size metres with a height for each place.
func hills(size float64, height func(x, z float64) float64) nav.Solid {
	const spacing = .5
	n := int(size/spacing) + 1
	s := nav.Solid{Shape: nav.SolidGround, Spacing: spacing, Width: n, Depth: n, Heights: make([]float64, n*n)}
	for i := range s.Heights {
		s.Heights[i] = height(float64(i%n)*spacing, float64(i/n)*spacing)
	}
	return s
}

func bump(x, z, cx, cz, h, w float64) float64 {
	return h * math.Exp(-((x-cx)*(x-cx)+(z-cz)*(z-cz))/(w*w))
}

// The polygons follow a hill inside one tile, so an agent on its top finds
// its way down, and one that walks over it does not pass through it.
func TestMeshRoundHill(t *testing.T) {
	for _, tile := range []int{64, 160} {
		for _, h := range []float64{1, 2, 3, 4} {
			cfg := meshConfig(32)
			cfg.TileSize = tile
			ground := func(x, z float64) float64 { return bump(x, z, 6.4, 6.4, h, 1.5*h) }
			m := bake(t, cfg, hills(32, ground))
			q := nav.MeshQuery{Bends: true}
			top := vec{X: 6.4, Y: h, Z: 6.4}
			if p := q.Find(m, top, vec{X: 28, Z: 28}); p.Partial {
				t.Errorf("hill of %v m: from the top: %v", h, p.Reason)
			}
			p := q.Find(m, vec{X: .8, Y: ground(.8, 6.4), Z: 6.4}, vec{X: 12.4, Y: ground(12.4, 6.4), Z: 6.4})
			if p.Partial {
				t.Fatalf("hill of %v m: over it: %v", h, p.Reason)
			}
			for i := range len(p.Points) - 1 {
				for k := range 21 {
					a, b, f := p.Points[i], p.Points[i+1], float64(k)/20
					at := vec{X: a.X + f*(b.X-a.X), Y: a.Y + f*(b.Y-a.Y), Z: a.Z + f*(b.Z-a.Z)}
					if d := at.Y - ground(at.X, at.Z); math.Abs(d) > cfg.MaxClimb+3*cfg.CellHeight {
						t.Fatalf("hill of %v m: %v is %.2f m off the ground, path %v", h, at, d, p.Points)
					}
				}
			}
		}
	}
}

// parts returns how many pieces the mesh falls into.
func parts(m nav.Mesh) int {
	seen, n := map[nav.PolyRef]bool{}, 0
	for _, r := range m.Refs(nil) {
		if seen[r] {
			continue
		}
		n++
		seen[r] = true
		for open := []nav.PolyRef{r}; len(open) > 0; {
			next := m.Neighbours(open[0], nil)
			open = open[1:]
			for _, o := range next {
				if !seen[o] {
					seen[o] = true
					open = append(open, o)
				}
			}
		}
	}
	return n
}

// Hills and crates on the seam of two tiles leave no gap in it: a ray goes
// through wherever an agent can walk.
func TestMeshHillOnSeam(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for level := range 60 {
		cfg := meshConfig(25.6)
		cfg.TileSize = 64
		cfg.Bounds.Max.Y = 8
		h, cx, cz, w := 1+2*r.Float64(), 12.8+2*r.Float64(), 6+12*r.Float64(), 5+r.Float64()
		ground := func(x, z float64) float64 { return bump(x, z, cx, cz, h, w) }
		solids := []nav.Solid{hills(26, ground)}
		var crates []vec
		for range r.IntN(4) {
			x, z := 12.8+3*r.Float64(), r.Float64()*25
			crates = append(crates, vec{X: x, Z: z})
			solids = append(solids, box(vec{X: x, Y: ground(x, z), Z: z}, vec{X: .5, Y: 1.2, Z: .5}))
		}
		m := bake(t, cfg, solids...)
		q := nav.MeshQuery{Extents: vec{X: .2, Y: 1, Z: .2}}
		blocked := 0
		for z := 1.05; z < 24.5; z += .1 {
			clear := true
			for _, c := range crates {
				clear = clear && (math.Abs(c.Z-z) > 1.5 || c.X > 15)
			}
			if clear && q.Raycast(m, vec{X: 12.5, Y: ground(12.5, z), Z: z}, vec{X: 13.1, Y: ground(13.1, z), Z: z}).Hit {
				blocked++
			}
		}
		if blocked > 0 {
			t.Errorf("level %d: %d rays across the seam blocked on open ground", level, blocked)
		}
		if n := parts(m); n > 1 && len(crates) == 0 {
			t.Errorf("level %d: %d parts", level, n)
		}
	}
}
