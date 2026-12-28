package studio

import (
	"image"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func snapFrame() gizmoFrame {
	return gizmoFrame{eye: vec{0, 0, 20}, inverse: mgl32.QuatIdent(), viewport: image.Rect(40, 30, 1240, 750), focal: 700}
}

func scattered(r *rand.Rand, n int) []vec {
	out := make([]vec, n)
	for i := range out {
		// Steps of a quarter, so that some places are taken twice.
		out[i] = vec{float32(r.IntN(100)-50) / 4, float32(r.IntN(60)-30) / 4, float32(r.IntN(20)-10) / 4}
	}
	return out
}

// The corner that wins is the one that a search through all pairs finds.
func TestCornerSnapFindsTheNearestPair(t *testing.T) {
	g, r, found := snapFrame(), rand.New(rand.NewPCG(1, 2)), 0
	for round := range 300 {
		c := &cornerSnap{own: scattered(r, 1+round%4), others: scattered(r, 10+4*round)}
		delta := vec{r.Float32(), r.Float32(), 0}
		allowed := func(v vec) vec { return v }
		if round%3 == 0 {
			allowed = func(v vec) vec { return vec{v[0], 0, v[2]} }
		}
		seen := func(p vec) (image.Point, bool) {
			at := g.project(p)
			return at, p[2] < g.eye[2]-.01 && at.In(g.viewport)
		}
		best, want, at, on := cornerReach*cornerReach, delta, vec{}, false
		for _, p := range c.own {
			a, ok := seen(p.Add(delta))
			for _, o := range c.others {
				b, there := seen(o)
				d := b.Sub(a)
				if far := d.X*d.X + d.Y*d.Y; ok && there && far < best {
					next := delta.Add(allowed(o.Sub(p.Add(delta))))
					if end := g.project(p.Add(next)).Sub(b); end.X*end.X+end.Y*end.Y <= 4 {
						best, want, at, on = far, next, o, true
					}
				}
			}
		}
		if got := c.pull(g, delta, allowed); got != want || c.on != on || on && c.at != at {
			t.Fatalf("round %d: %v at %v %v, want %v at %v %v", round, got, c.at, c.on, want, at, on)
		}
		if on {
			found++
		}
	}
	if found < 100 {
		t.Fatal("only", found, "rounds found a corner")
	}
}

func BenchmarkCornerSnap(b *testing.B) {
	r := rand.New(rand.NewPCG(1, 2))
	c := &cornerSnap{own: scattered(r, 1000*20), others: scattered(r, 4000)}
	g := snapFrame()
	for b.Loop() {
		c.pull(g, vec{.1, .1, 0}, func(v vec) vec { return v })
	}
}
