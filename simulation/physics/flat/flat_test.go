package flat

import (
	"math"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

type v2 = mgl32.Vec2

const dt = float32(1) / 60

var all = physics.Filter{Mask: physics.AllLayers, Triggers: true}

// id returns the UUID that sorts as n.
func id(n int) uuid.UUID {
	return uuid.UUID{0: 1, 12: byte(n >> 24), 13: byte(n >> 16), 14: byte(n >> 8), 15: byte(n)}
}

// with returns a default collider of the given shape, changed by opts.
func with(n int, s Shape, pos v2, opts ...func(*Collider)) Collider {
	c := DefaultCollider()
	c.ID, c.Shape, c.Position = id(n), s, pos
	for _, o := range opts {
		o(&c)
	}
	return c
}

func oneWay(c *Collider)    { c.OneWay = true }
func kinematic(c *Collider) { c.Motion = Kinematic }
func trigger(c *Collider)   { c.Trigger = true }
func rotated(a float32) func(*Collider) {
	return func(c *Collider) { c.Rotation = a }
}
func layer(l uint32) func(*Collider) { return func(c *Collider) { c.Layer = l } }

// rect is a box collider from its corners.
func rect(n int, x0, y0, x1, y1 float32, opts ...func(*Collider)) Collider {
	return with(n, Box(v2{(x1 - x0) / 2, (y1 - y0) / 2}), v2{(x0 + x1) / 2, (y0 + y1) / 2}, opts...)
}

func space(t testing.TB, cs ...Collider) *Space {
	t.Helper()
	s := &Space{}
	for _, c := range cs {
		if err := s.Add(c); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func poly3(t testing.TB, pts ...v2) Shape {
	t.Helper()
	s, err := Polygon(pts...)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// hero is a default character at pos, with ID 1000000.
func hero(pos v2) Character {
	c := DefaultCharacter()
	c.ID, c.Position = id(1000000), pos
	return c
}

// tall is hero as a capsule of the same size.
func tall(pos v2) Character {
	c := hero(pos)
	c.Shape = Capsule(v2{0, .3}, v2{0, 1.5}, .3)
	return c
}

// bodies runs a test for a box and a capsule.
func bodies(t *testing.T, f func(t *testing.T, at func(v2) Character)) {
	t.Run("box", func(t *testing.T) { f(t, hero) })
	t.Run("capsule", func(t *testing.T) { f(t, tall) })
}

func step(t testing.TB, s *Space, cs ...*Character) {
	t.Helper()
	list := make([]Character, len(cs))
	for i, c := range cs {
		list[i] = *c
	}
	if err := s.Step(dt, list); err != nil {
		t.Fatal(err)
	}
	for i, c := range cs {
		*c = list[i]
	}
}

const gravity = 20

// fall adds a tick of gravity.
func fall(c *Character) { c.Velocity[1] = max(c.Velocity[1]-gravity*dt, -20) }

// settle lets a character fall for n ticks.
func settle(t testing.TB, s *Space, c *Character, n int) {
	t.Helper()
	for range n {
		c.Velocity[0] = 0
		fall(c)
		step(t, s, c)
	}
}

func near(a, b, eps float32) bool { return math.Abs(float64(a)-float64(b)) <= float64(eps) }

func nearV(a, b v2, eps float32) bool { return near(a[0], b[0], eps) && near(a[1], b[1], eps) }

// world returns a shape's points in world space, computed apart from the
// package's hulls.
func world(s Shape, pos v2, rot float32) [][2]float64 {
	sin, cos := math.Sincos(float64(rot))
	var out [][2]float64
	for _, v := range s.v[:s.n] {
		x, y := float64(v[0]), float64(v[1])
		out = append(out, [2]float64{float64(pos[0]) + cos*x - sin*y, float64(pos[1]) + sin*x + cos*y})
	}
	return out
}

// gap is the signed distance between two shapes by brute force: the best
// separating axis among all edge normals and all directions between points.
func gap(a Shape, ap v2, ar float32, b Shape, bp v2, br float32) float64 {
	pa, pb := world(a, ap, ar), world(b, bp, br)
	best := math.Inf(-1)
	try := func(x, y float64) {
		l := math.Hypot(x, y)
		if l < 1e-9 {
			return
		}
		x, y = x/l, y/l
		maxA, minB := math.Inf(-1), math.Inf(1)
		for _, p := range pa {
			maxA = max(maxA, p[0]*x+p[1]*y)
		}
		for _, p := range pb {
			minB = min(minB, p[0]*x+p[1]*y)
		}
		best = max(best, minB-maxA)
	}
	for _, ps := range [][][2]float64{pa, pb} {
		for i := range ps {
			e := ps[(i+1)%len(ps)]
			dx, dy := e[0]-ps[i][0], e[1]-ps[i][1]
			try(dy, -dx)
			try(-dy, dx)
		}
	}
	for _, p := range pa {
		for _, q := range pb {
			try(q[0]-p[0], q[1]-p[1])
		}
	}
	if math.IsInf(best, -1) { // two points at one place
		best = 0
	}
	return best - float64(a.radius) - float64(b.radius)
}

// clear is how far a character is from the nearest solid it collides
// with, one-way colliders left out.
func clear(s *Space, c Character) float64 {
	best := math.Inf(1)
	for i := range s.items {
		it := &s.items[i]
		if it.used && it.ID != c.ID && !it.Trigger && !it.OneWay && it.Layer&c.Mask != 0 {
			best = min(best, gap(c.Shape, c.Position, 0, it.Shape, it.Position, it.Rotation))
		}
	}
	return best
}
