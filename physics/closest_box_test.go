package physics

import (
	"math"
	"math/rand/v2"
	"testing"
)

func TestClosestBoxPointBits(t *testing.T) {
	check := func(p, q, half vec3) {
		t.Helper()
		d := sub(q, p)
		got, want := closestBoxPoint(p, d, half), referenceClosestBoxPoint(p, d, half)
		if !same3(got, want) {
			t.Fatalf("p=%v q=%v half=%v got %v, want %v", p, q, half, got, want)
		}
	}
	unit := vec3{1, 1, 1}
	nz := math.Float32frombits(1 << 31)
	check(vec3{nz, 0, 2}, vec3{0, nz, 2}, unit)
	check(vec3{nz, 0, 2}, vec3{nz, math.SmallestNonzeroFloat32, 2}, unit)
	check(vec3{1 << 25, 3, 0}, vec3{1, 2, 1}, unit) // p+(q-p) differs from q
	check(vec3{3, 2, -.5}, vec3{1, 2, .5}, unit)    // rounded distances tie near t=1
	check(vec3{-1, 2, 0}, vec3{1, 2, 0}, unit)      // entire segment ties

	r := rand.New(rand.NewPCG(123, 45))
	for _, s := range []float32{1e-22, 1e-6, 1, 1 << 25, 1e18, 1e20} {
		value := func() float32 { return (8*r.Float32() - 4) * s }
		point := func() vec3 { return vec3{value(), value(), value()} }
		for range 2000 {
			p, q := point(), point()
			if r.IntN(3) == 0 {
				axis := r.IntN(3)
				q[axis] = p[axis]
			}
			check(p, q, vec3{s * r.Float32(), s * r.Float32(), s * r.Float32()})
		}
	}
}

// Keep the original clamped distance and search order. Equal distances
// can select different contact points, especially close to an endpoint.
func referenceClosestBoxPoint(lp, d, half vec3) vec3 {
	if d == (vec3{}) {
		return madd(lp, d, 0)
	}
	f := func(t float32) float32 {
		x := madd(lp, d, t)
		delta := sub(x, clampBox(x, half))
		return dot(delta, delta)
	}
	lo, hi := float32(0), float32(1)
	const g = 0.618034
	m1, m2 := hi-float32(g*(hi-lo)), lo+float32(g*(hi-lo))
	f1, f2 := f(m1), f(m2)
	for range 40 {
		if f1 <= f2 {
			hi, m2, f2 = m2, m1, f1
			m1 = hi - float32(g*(hi-lo))
			f1 = f(m1)
		} else {
			lo, m1, f1 = m1, m2, f2
			m2 = lo + float32(g*(hi-lo))
			f2 = f(m2)
		}
	}
	t := (lo + hi) / 2
	if f(0) <= f(t) {
		t = 0
	}
	if f(1) < f(t) {
		t = 1
	}
	return madd(lp, d, t)
}
