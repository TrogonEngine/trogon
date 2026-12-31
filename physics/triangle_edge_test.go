package physics

import (
	"math"
	"testing"
)

func TestTriangleEdgeContactBits(t *testing.T) {
	// The projection from A towards C rounds Z down. The same edge
	// evaluated from C towards A recovers the query's exact Z.
	a, b, c := vec3{0, 0, -2}, vec3{2, 0, 0}, vec3{0, 0, 2}
	nz := math.Float32frombits(1 << 31)
	p := vec3{nz, 0x1p-26, .6}
	if first := closestOnTriangle(p, a, b, c); first[2] >= p[2] {
		t.Fatalf("expected A to C to round below %v, got %v", p, first)
	}
	// Straddle the sphere threshold and overflow the squared length.
	for _, h := range []float32{0, math.Nextafter32(1e-6, 0), 1e-6, math.Nextafter32(1e-6, 1), 1.2, 1e20} {
		q := p
		q[1] += h
		checkTriangleContactBits(t, p, q, .3, a, b, c)
		checkTriangleContactBits(t, neg(p), neg(q), .3, neg(a), neg(b), neg(c))
		// Reconstructing the segment point at t=0 turns its -0 into +0.
		// Substituting p directly would change the normal's sign bit.
		got := segmentTriangle(p, q, .3, a, b, c)
		if !same(got.point[2], p[2]) || !same(got.normal[0], 0) {
			t.Fatalf("height %g: expected C to A with positive zero normal X, got %+v", h, got)
		}
	}
}

func BenchmarkTriangleEdge(b *testing.B) {
	for _, tc := range []struct {
		name         string
		p            vec3
		height, rise float32
	}{
		{"sphere", vec3{-.2, .2, .6}, 0, 0},
		{"vertical", vec3{-.2, .2, .6}, 1.2, 0},
		{"ramp-vertex", vec3{-.15, .1, 2.15}, 1.2, .8},
		{"short", vec3{0, 0x1p-26, .6}, 1e-6, 0},
	} {
		b.Run(tc.name, func(b *testing.B) {
			a, v, c := vec3{0, 0, -2}, vec3{2, tc.rise, 0}, vec3{0, 0, 2}
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				p := tc.p
				p[2] += float32(i%64-32) / 1024
				q := p
				q[1] += tc.height
				segmentTriangle(p, q, .3, a, v, c)
				i++
			}
		})
	}
}
