package physics

import (
	"math"
	"math/rand/v2"
	"testing"
)

// Keep the old segment calculation independent of the production edge
// tests, including the degeneracy checks and rounded products.
func referenceClosestSegments(p1, q1, p2, q2 vec3) (vec3, vec3) {
	const eps = 1e-12
	d1, d2, r := sub(q1, p1), sub(q2, p2), sub(p1, p2)
	a, e, f := dot(d1, d1), dot(d2, d2), dot(d2, r)
	var s, t float32
	switch {
	case a <= eps && e <= eps:
		return p1, p2
	case a <= eps:
		t = clamp(f/e, 0, 1)
	default:
		c := dot(d1, r)
		if e <= eps {
			s = clamp(-c/a, 0, 1)
		} else {
			b := dot(d1, d2)
			denom := float32(a*e) - float32(b*b)
			if denom > eps {
				s = clamp((float32(b*f)-float32(c*e))/denom, 0, 1)
			}
			t = (float32(b*s) + f) / e
			if t < 0 {
				t, s = 0, clamp(-c/a, 0, 1)
			} else if t > 1 {
				t, s = 1, clamp((b-c)/a, 0, 1)
			}
		}
	}
	return madd(p1, d1, s), madd(p2, d2, t)
}

// A tie keeps the earliest pair. Check the endpoints, then AB, BC and CA
// in the original order even when a nearer feature seems obvious.
func referenceSegmentTriangle(p, q vec3, r float32, a, b, c vec3) contact {
	n, _ := normalize(cross(sub(b, a), sub(c, a)))
	sp, sq := dot(sub(p, a), n), dot(sub(q, a), n)
	// The side the segment is on: that of its midpoint.
	side := float32(1)
	if sp+sq < 0 {
		side = -1
	}
	if (sp <= 0 && sq >= 0) || (sp >= 0 && sq <= 0) {
		x := p
		if sp != sq {
			x = madd(p, sub(q, p), sp/(sp-sq))
		}
		if inTriangle(x, a, b, c, n) {
			// The segment passes through the triangle: push it out to the
			// midpoint's side, by the depth of the end across.
			depth := max(0, float32(-side*sp), float32(-side*sq))
			return contact{dist: -(r + depth), normal: scale(n, side), point: x}
		}
	}
	// Apart: the closest pair has an end of the segment or an edge of the
	// triangle in it.
	bs, bt := p, closestOnTriangle(p, a, b, c)
	w := sub(bs, bt)
	best := dot(w, w)
	try := func(s, t vec3) {
		w := sub(s, t)
		if d := dot(w, w); d < best {
			bs, bt, best = s, t, d
		}
	}
	// A sphere has just one endpoint. Testing it again cannot improve best.
	if !same3(p, q) {
		try(q, closestOnTriangle(q, a, b, c))
	}
	s1, t1 := referenceClosestSegments(p, q, a, b)
	try(s1, t1)
	s1, t1 = referenceClosestSegments(p, q, b, c)
	try(s1, t1)
	s1, t1 = referenceClosestSegments(p, q, c, a)
	try(s1, t1)
	nn, d := normalize(sub(bs, bt))
	if d == 0 {
		nn = scale(n, side)
	}
	return contact{dist: d - r, normal: nn, point: bt}
}

func checkTriangleContactBits(t *testing.T, p, q vec3, r float32, a, b, c vec3) {
	t.Helper()
	got := segmentTriangle(p, q, r, a, b, c)
	want := referenceSegmentTriangle(p, q, r, a, b, c)
	if !same(got.dist, want.dist) || !same3(got.normal, want.normal) || !same3(got.point, want.point) {
		t.Fatalf("p=%v q=%v r=%g triangle=%v %v %v: got %+v, want %+v", p, q, r, a, b, c, got, want)
	}
}

var segmentTriangleCases = []struct {
	name string
	p, q vec3
}{
	{"sphere", vec3{0, .3, 0}, vec3{0, .3, 0}},
	{"vertical", vec3{.15, .25, -.5}, vec3{.15, 1.45, -.5}},
	{"diagonal", vec3{-2, .25, -1}, vec3{2, .8, 1}},
	{"crossing", vec3{0, -.45, 0}, vec3{0, .75, 0}},
	{"vertical-edge", vec3{1.5, .3, 0}, vec3{1.5, 1.5, 0}},
	{"ceiling", vec3{0, -.3, 0}, vec3{0, -1.5, 0}},
	{"corner", vec3{.1, -.35, 2.2}, vec3{.1, .85, 2.2}},
}

func TestSegmentTriangleContactBits(t *testing.T) {
	a, b, c := vec3{-2, 0, -2}, vec3{0, 0, 2}, vec3{2, 0, -2}
	for _, tc := range segmentTriangleCases {
		checkTriangleContactBits(t, tc.p, tc.q, .3, a, b, c)
		checkTriangleContactBits(t, tc.q, tc.p, .3, a, c, b)
	}

	// A whole segment ties above the face, on the edge or in its plane.
	nz := math.Float32frombits(1 << 31)
	for _, y := range []float32{nz, 0, .5, -.5} {
		p, q := vec3{-.5, y, nz}, vec3{.5, y, 0}
		checkTriangleContactBits(t, p, q, 0, a, b, c)
		checkTriangleContactBits(t, q, p, .5, a, b, c)
		checkTriangleContactBits(t, vec3{nz, y, 0}, vec3{0, y, nz}, 0, a, b, c)
		checkTriangleContactBits(t, vec3{-1, y, -2}, vec3{1, y, -2}, .5, a, b, c)
	}
	// Approach an edge with segments just below and above the squared
	// length threshold used to treat an endpoint pair as a sphere.
	for _, dz := range []float32{math.Nextafter32(1e-6, 0), 1e-6, math.Nextafter32(1e-6, 1)} {
		p := vec3{1 + 5e-7, 1e-6, 0}
		checkTriangleContactBits(t, p, add(p, vec3{0, 0, -dz}), 1e-6, a, b, c)
	}
	// Degenerate triangles include a repeated vertex, a line and a point.
	checkTriangleContactBits(t, a, b, .25, a, a, c)
	checkTriangleContactBits(t, a, b, .25, a, vec3{0, 0, -2}, c)
	checkTriangleContactBits(t, b, b, 0, a, a, a)

	rng := rand.New(rand.NewPCG(57, 29))
	for _, s := range []float32{1e-22, 1e-7, 1e-6, .003, 1, 1 << 24, 1e9, 1e20} {
		value := func() float32 { return s * (2*rng.Float32() - 1) }
		vec := func() vec3 { return vec3{value(), value(), value()} }
		for i := range 1500 {
			p, q, a, b, c := vec(), vec(), vec(), vec(), vec()
			switch i % 5 {
			case 0:
				q = p
			case 1:
				q[0], q[2] = p[0], p[2]
			case 2:
				q = madd(p, sub(b, a), .5)
			}
			if i%17 == 0 {
				c = b
			}
			checkTriangleContactBits(t, p, q, s*rng.Float32(), a, b, c)
		}
	}
}

func BenchmarkSegmentTriangle(b *testing.B) {
	a, v, c := vec3{-2, 0, -2}, vec3{0, 0, 2}, vec3{2, 0, -2}
	for _, tc := range segmentTriangleCases {
		b.Run(tc.name, func(b *testing.B) {
			i := 0
			for b.Loop() {
				p, q := tc.p, tc.q
				shift := float32(i%64-32) / 1024
				p[0] += shift
				q[0] += shift
				segmentTriangle(p, q, .3, a, v, c)
				i++
			}
		})
	}
}

// Exercise constant-coordinate faces directly. Random triangles alone
// almost never align with an axis, or with one end of a vertical capsule.
func TestTrianglePlaneContactBits(t *testing.T) {
	rng := rand.New(rand.NewPCG(341, 49))
	for _, scale := range []float32{1e-22, 1e-6, 1, 1 << 25, 1e18, 1e20} {
		value := func() float32 { return scale * (2*rng.Float32() - 1) }
		vec := func() vec3 { return vec3{value(), value(), value()} }
		for axis := range 3 {
			for i := range 1024 {
				a, b, c, p, q := vec(), vec(), vec(), vec(), vec()
				b[axis], c[axis] = a[axis], a[axis]
				switch i % 8 {
				case 0:
					q = p
				case 1, 2, 3:
					q = p
					q[axis] += p[axis] - a[axis]
				case 4:
					q[axis] = p[axis]
				case 5:
					p = a
				case 6:
					c = b
				case 7:
					c[axis] = math.Nextafter32(a[axis], math.MaxFloat32)
				}
				if i%13 == 0 {
					p[axis] = a[axis]
				}
				if i%19 == 0 {
					p[(axis+1)%3] = 0
					q[(axis+1)%3] = math.Float32frombits(1 << 31)
				}
				checkTriangleContactBits(t, p, q, scale*.25, a, b, c)
			}
		}
	}

	// An edge reconstructed as a+(b-a) can overshoot b at large scale.
	// Its rounded result is closer than the closest original vertex.
	checkTriangleContactBits(t, vec3{}, vec3{}, 0, vec3{1 << 25, 0, 0}, vec3{1, 0, 0}, vec3{1, 0, 2})
}

func BenchmarkTriangleFace(b *testing.B) {
	for _, tc := range []struct {
		name          string
		a, b, c, p, q vec3
	}{
		{"wall-x", vec3{0, -2, -2}, vec3{0, 0, 2}, vec3{0, 2, -2}, vec3{.3, -.5, 0}, vec3{.3, .5, 0}},
		{"wall-z", vec3{-2, -2, 0}, vec3{0, 2, 0}, vec3{2, -2, 0}, vec3{0, -.5, .3}, vec3{0, .5, .3}},
		{"ramp", vec3{-2, -.5, -2}, vec3{0, 0, 2}, vec3{2, .5, -2}, vec3{.15, .5, -.5}, vec3{.15, 1.7, -.5}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				p, q := tc.p, tc.q
				p[1] += float32(i%64-32) / 1024
				q[1] += float32(i%64-32) / 1024
				segmentTriangle(p, q, .3, tc.a, tc.b, tc.c)
				i++
			}
		})
	}
}
