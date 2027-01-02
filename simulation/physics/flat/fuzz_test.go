package flat

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// randomShape returns a valid solid shape about size big.
func randomShape(r *rand.Rand, size float32) Shape {
	f := func(lo, hi float32) float32 { return (lo + r.Float32()*(hi-lo)) * size }
	switch r.IntN(4) {
	case 0:
		return Circle(f(.1, .6))
	case 1:
		return Capsule(v2{f(-.5, -.1), f(-.5, .5)}, v2{f(.1, .5), f(-.5, .5)}, f(.05, .3))
	case 2:
		return Box(v2{f(.05, .7), f(.05, .7)})
	}
	for {
		// Points on an ellipse are convex; retry when two are too close.
		n := 3 + r.IntN(MaxVertices-2)
		a, rx, ry := r.Float64()*6, f(.2, .7), f(.2, .7)
		var pts []v2
		for range n {
			pts = append(pts, v2{rx * float32(math.Cos(a)), ry * float32(math.Sin(a))})
			a += (.4 + .6*r.Float64()) * 2 * math.Pi / float64(n)
		}
		if s, err := Polygon(pts...); err == nil {
			return s
		}
	}
}

// fuzzCharacter walks characters through a random level of static, moving
// and turning colliders, slowly or at 50 m a step, and checks after every
// step that none is inside anything.
func fuzzCharacter(t *testing.T, seed uint64, steps int) {
	r := rand.New(rand.NewPCG(seed, 1))
	s := &Space{}
	around := func(d float32) v2 { return v2{(r.Float32()*2 - 1) * d, (r.Float32()*2 - 1) * d} }
	for i := range 40 {
		c := with(i+1, randomShape(r, 2), around(8), rotated(r.Float32()*6))
		if i < 5 {
			c.Motion = Kinematic
		}
		c.OneWay = i%7 == 6
		c.Trigger = i%13 == 12
		if err := s.Add(c); err != nil {
			t.Fatal(err)
		}
	}
	// A closed room, so that nothing falls for ever.
	for i, c := range []Collider{rect(101, -11, -11, 11, -10), rect(102, -11, 10, 11, 11), rect(103, -11, -11, -10, 11), rect(104, 10, -11, 11, 11)} {
		c.ID = id(101 + i)
		if err := s.Add(c); err != nil {
			t.Fatal(err)
		}
	}
	chars := make([]Character, 0, 3)
	for i := range 1 + r.IntN(3) {
		c := hero(v2{})
		switch r.IntN(3) {
		case 0:
			c = tall(v2{})
		case 1:
			c.Shape = Circle(.4)
			c.TopDown = true
		}
		c.ID = id(201 + i)
		for try := 0; try < 200 && !free(s, chars, c); try++ {
			c.Position = around(9)
		}
		if free(s, chars, c) {
			chars = append(chars, c)
		}
	}
	fast := float32(6)
	if r.IntN(3) == 0 {
		fast = 3000
	}
	var push [5]v2
	var spin [5]float32
	for k := range steps {
		for i := range chars {
			c := &chars[i]
			if k%20 == 0 {
				c.Velocity = around(fast)
			}
			if !c.TopDown {
				fall(c)
			}
			c.DropThrough = r.IntN(30) == 0
		}
		for i := range push {
			if k%20 == 0 {
				push[i], spin[i] = around(.1), (r.Float32()-.5)*.1
				if r.IntN(10) == 0 {
					push[i], spin[i] = around(6), (r.Float32()-.5)*6
				}
			}
			p, _ := s.Collider(id(i + 1))
			to := p.Position.Add(push[i])
			if to.Len() > 9 {
				push[i] = push[i].Mul(-1)
				to = p.Position
			}
			move(t, s, i+1, to, p.Rotation+spin[i])
		}
		before := slices.Clone(chars)
		if err := s.Step(dt, chars); err != nil {
			t.Fatal(err)
		}
		for i, c := range chars {
			if c.Position != c.Position || c.Velocity != c.Velocity || max(abs(c.Position[0]), abs(c.Position[1])) > 10 {
				t.Fatalf("seed %d step %d: left the room: %+v", seed, k, c)
			}
			for j := range s.items {
				it := &s.items[j]
				if !it.used || it.ID == c.ID || it.Trigger || it.OneWay {
					continue
				}
				// A push may leave it inside the pusher, and then says so.
				if slices.ContainsFunc(s.Crushed(), func(e physics.Crushed) bool { return e.Character == c.ID && e.Pusher == it.ID }) {
					continue
				}
				if g := gap(c.Shape, c.Position, 0, it.Shape, it.Position, it.Rotation); g < -1e-4 {
					t.Fatalf("seed %d step %d: %v inside collider %d at %v, from %v at %v", seed, k, -g, it.ID[15], c.Position, before[i].Position, before[i].Velocity)
				}
			}
		}
	}
}

// free reports whether c fits where it is.
func free(s *Space, others []Character, c Character) bool {
	for _, o := range others {
		if gap(c.Shape, c.Position, 0, o.Shape, o.Position, 0) < .01 {
			return false
		}
	}
	return clear(s, c) > .01
}

func abs(x float32) float32 { return max(x, -x) }

func FuzzCharacter(f *testing.F) {
	for seed := range uint64(40) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, seed uint64) { fuzzCharacter(t, seed, 120) })
}
