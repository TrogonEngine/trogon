package physics

import (
	"math"
	"math/rand/v2"
	"testing"
)

// Compare the in-place solver directly with the original vector math.
// An old row with positive mass must not survive a fixed or degenerate pair.
func TestContactRowBits(t *testing.T) {
	rng := rand.New(rand.NewPCG(140, 67))
	value := func() float32 {
		switch rng.IntN(10) {
		case 0:
			return 0
		case 1:
			return math.Float32frombits(1 << 31)
		case 2:
			return math.SmallestNonzeroFloat32
		}
		return 2*rng.Float32() - 1
	}
	vec := func() vec3 { return vec3{value(), value(), value()} }
	side := func() slot { return slot{im: abs(value()), inv: [3]vec3{vec(), vec(), vec()}} }
	got := row{mass: 1}
	for i := range 10000 {
		a, b := side(), side()
		if i%3 == 0 {
			b = slot{}
		}
		if i%9 == 0 {
			a = slot{}
		}
		ra, rb, u := vec(), vec(), vec()
		want := row{xa: cross(ra, u), xb: cross(rb, u)}
		want.ia, want.ib = a.turned(want.xa), b.turned(want.xb)
		if k := a.im + b.im + dot(want.xa, want.ia) + dot(want.xb, want.ib); k > 0 {
			want.mass = 1 / k
		}
		got.set(&a, &b, &ra, &rb, &u)
		if !same3(got.xa, want.xa) || !same3(got.xb, want.xb) ||
			!same3(got.ia, want.ia) || !same3(got.ib, want.ib) || !same(got.mass, want.mass) {
			t.Fatalf("row %d got %+v, want %+v", i, got, want)
		}
		d := sub(ra, rb)
		if !same(anchorDistance2(&ra, &rb), dot(d, d)) {
			t.Fatalf("anchor distance %d differs for %v and %v", i, ra, rb)
		}
	}
}
