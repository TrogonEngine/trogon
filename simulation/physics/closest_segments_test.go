package physics

import (
	"math"
	"math/rand/v2"
	"testing"
)

// Check both endpoints directly. An error in a losing edge or a signed
// zero can be invisible in the final triangle contact.
func TestClosestSegmentsBits(t *testing.T) {
	check := func(p, q, u, v vec3) {
		t.Helper()
		a, b := closestSegments(p, q, u, v)
		x, y := referenceClosestSegments(p, q, u, v)
		if !same3(a, x) || !same3(b, y) {
			t.Fatalf("segments %v %v and %v %v: got %v %v, want %v %v", p, q, u, v, a, b, x, y)
		}
	}
	nz := math.Float32frombits(1 << 31)
	check(vec3{-1, -1, nz}, vec3{-1, -2, nz}, vec3{nz, nz, 0}, vec3{0, 0, 1})
	for _, x := range []float32{-1, -math.SmallestNonzeroFloat32, nz, 0, math.SmallestNonzeroFloat32, math.Nextafter32(1, 0), 1, math.Nextafter32(1, 2)} {
		p, q := vec3{x, 0, nz}, vec3{x, 1, nz}
		u, v := vec3{nz, nz, nz}, vec3{1, 0, 0}
		check(p, p, u, v)
		check(p, q, u, u)
		check(u, v, p, q)
		check(q, p, v, u)
	}
	rng := rand.New(rand.NewPCG(918, 45))
	for _, scale := range []float32{1e-6, .001, 1, 1e9, 1e20} {
		n := func() float32 { return (2*rng.Float32() - 1) * scale }
		vec := func() vec3 { return vec3{n(), n(), n()} }
		for i := range 4096 {
			p, q, u, v := vec(), vec(), vec(), vec()
			switch i % 6 {
			case 0:
				q = p
			case 1:
				v = u
			case 2:
				q = add(p, sub(v, u))
			case 3:
				q[0], q[2], v[1] = p[0], p[2], u[1]
			}
			check(p, q, u, v)
		}
	}
}

func BenchmarkClosestSegments(b *testing.B) {
	rng := rand.New(rand.NewPCG(92, 48))
	vec := func() vec3 { return vec3{rng.Float32(), rng.Float32(), rng.Float32()} }
	var pairs [1024][4]vec3
	for i := range pairs {
		pairs[i] = [4]vec3{vec(), vec(), vec(), vec()}
	}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		s := &pairs[i%len(pairs)]
		closestSegments(s[0], s[1], s[2], s[3])
	}
}
