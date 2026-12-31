package physics

import (
	"math"
	"math/rand/v2"
	"testing"
)

// Keep the original choice of segment endpoint on penetration and the
// original search on separation. Ties affect the point even at equal depth.
func referenceSegmentBox(p, q vec3, r float32, center vec3, rot quat, half vec3) contact {
	lp, lq := unrotate(rot, sub(p, center)), unrotate(rot, sub(q, center))
	if !segmentHitsBox(lp, lq, half) {
		x := referenceClosestBoxPoint(lp, sub(lq, lp), half)
		c := clampBox(x, half)
		n, l := normalize(sub(x, c))
		return contact{dist: l - r, normal: rotate(rot, n), point: add(center, rotate(rot, c))}
	}
	best, axis, sign := boxPush(lp, lq, half, r)
	var n vec3
	n[axis] = sign
	deep := lp
	if (lq[axis]-lp[axis])*sign < 0 {
		deep = lq
	}
	deep[axis] = sign * half[axis]
	return contact{dist: -best, normal: rotate(rot, n), point: add(center, rotate(rot, clampBox(deep, half)))}
}

var segmentBoxCases = []struct {
	name string
	p, q vec3
	rot  quat
}{
	{"wall", vec3{1.3, -.6, 0}, vec3{1.3, .6, 0}, ident()},
	{"floor", vec3{.2, 1.3, -.4}, vec3{.2, 2.5, -.4}, ident()},
	{"ceiling", vec3{.2, -2.5, -.4}, vec3{.2, -1.3, -.4}, ident()},
	{"rotated", vec3{1.7, -.6, .2}, vec3{1.7, .6, .2}, normQuat(quat{W: 1, V: vec3{.1, .2, .15}})},
	{"edge", vec3{1.2, -2, 1.2}, vec3{1.2, -.8, 1.2}, ident()},
}

func TestSegmentBoxContactBits(t *testing.T) {
	check := func(p, q vec3, r float32, center vec3, rot quat, half vec3) {
		t.Helper()
		got := segmentBox(p, q, r, center, rot, half)
		want := referenceSegmentBox(p, q, r, center, rot, half)
		if !same(got.dist, want.dist) || !same3(got.normal, want.normal) || !same3(got.point, want.point) {
			t.Fatalf("p=%v q=%v radius=%v center=%v rot=%v half=%v: got %+v, want %+v", p, q, r, center, rot, half, got, want)
		}
	}
	unit := vec3{1, 1, 1}
	for _, tc := range segmentBoxCases {
		check(tc.p, tc.q, .3, vec3{}, tc.rot, unit)
		check(tc.q, tc.p, .3, vec3{}, tc.rot, unit)
	}
	nz := math.Float32frombits(1 << 31)
	check(vec3{nz, 1, nz}, vec3{0, 2, 0}, 0, vec3{}, ident(), unit)
	check(vec3{0, -2, nz}, vec3{nz, -1, 0}, 0, vec3{}, ident(), unit)
	check(vec3{nz, 0, nz}, vec3{0, nz, 0}, 0, vec3{}, ident(), vec3{})
	check(vec3{-2, -2, -2}, vec3{2, 2, 2}, .25, vec3{}, ident(), unit)
	check(vec3{3, 2, -.5}, vec3{1, 2, .5}, 1, vec3{}, ident(), unit)
	check(vec3{0, -1 << 25, 0}, vec3{0, -1.25, 0}, .25, vec3{}, ident(), unit)

	rng := rand.New(rand.NewPCG(39, 17))
	value := func() float32 { return rng.Float32()*2 - 1 }
	vector := func() vec3 { return vec3{value(), value(), value()} }
	for _, s := range []float32{1e-22, 1e-6, 1, 1 << 25, 1e18, 1e20} {
		for i := range 1500 {
			center := scale(vector(), s)
			half := scale(vec3{rng.Float32(), rng.Float32(), rng.Float32()}, s)
			p, q := scale(vector(), 2*s), scale(vector(), 2*s)
			switch i % 5 {
			case 0, 1:
				q[0], q[2] = p[0], p[2]
			case 2:
				q = p
			case 3:
				q = center
			}
			rot := ident()
			if i%3 == 0 {
				rot = normQuat(quat{W: value(), V: vector()})
			}
			check(p, q, s*rng.Float32(), center, rot, half)
		}
	}
}

func BenchmarkSegmentBox(b *testing.B) {
	for _, tc := range segmentBoxCases {
		b.Run(tc.name, func(b *testing.B) {
			half := vec3{1, 1, 1}
			i := 0
			for b.Loop() {
				shift := float32(i%64-32) / 1024
				segmentBox(tc.p, tc.q, .3, vec3{shift, -shift, shift}, tc.rot, half)
				i++
			}
		})
	}
}

// The last point minimizes the exact distance in both cases. When float32
// distances tie, the original search returns an earlier point instead.
func TestClosestBoxEndTies(t *testing.T) {
	half := vec3{1, 1, 1}
	p := vec3{2, -3, 0}
	for _, y := range []float32{-1, -1.000001} {
		d := sub(vec3{2, y, 0}, p)
		want := referenceClosestBoxPoint(p, d, half)
		if same3(want, madd(p, d, 1)) {
			t.Fatalf("expected a tie with an earlier point at y=%g", y)
		}
		if got := closestBoxPoint(p, d, half); !same3(got, want) {
			t.Fatalf("y=%g: got %v, want %v", y, got, want)
		}
	}
}

// A rotation by the canonical identity still adds two signed zeros. The
// result on a zero coordinate must match the original cross products.
func TestSegmentBoxSignedZeros(t *testing.T) {
	nz := math.Float32frombits(1 << 31)
	coords := []float32{0, nz, 1, -1, .5, -.5, 2, -2}
	signed := func(mask int) vec3 {
		return vec3{coords[mask&1], coords[(mask>>1)&1], coords[(mask>>2)&1]}
	}
	for mask := range 8 {
		rot := quat{W: 1, V: signed(mask)}
		half := vec3{1, 1, 1}
		for _, x := range coords {
			for _, y := range coords {
				for _, z := range coords {
					p := vec3{x, y, z}
					if mask == 0 {
						want := add(p, vec3{})
						if !same3(rotate(rot, p), want) || !same3(unrotate(rot, p), want) {
							t.Fatalf("identity rotation changes zero signs for %v", p)
						}
					}
					for _, q := range [...]vec3{p, {x, y + .75, z}} {
						center := signed(7 - mask)
						got := segmentBox(p, q, .25, center, rot, half)
						want := referenceSegmentBox(p, q, .25, center, rot, half)
						if !same(got.dist, want.dist) || !same3(got.normal, want.normal) || !same3(got.point, want.point) {
							t.Fatalf("mask=%d p=%v q=%v: got %+v, want %+v", mask, p, q, got, want)
						}
					}
				}
			}
		}
	}
}

func TestFiniteBits(t *testing.T) {
	for _, bits := range []uint32{0, 1, 0x007fffff, 0x00800000, 0x7f7fffff, 0x7f800000, 0x7f800001, 0x7fc00000, 0x7fffffff} {
		for _, sign := range []uint32{0, 1 << 31} {
			x := math.Float32frombits(bits | sign)
			want := !math.IsNaN(float64(x)) && !math.IsInf(float64(x), 0)
			if finite(x) != want || finite3(vec3{0, x, 1}) != want {
				t.Fatalf("finite(%08x): want %t", bits|sign, want)
			}
		}
	}
}

// Exercise tangency and immediate neighbours at scales where squared
// gaps can become subnormal or overflow. The reference uses clampBox.
func TestRoundedBoxLimits(t *testing.T) {
	for _, s := range []float32{1e-22, 1e-7, 1, 1 << 25, 1e18, 1e20} {
		b := shape{box: true, rot: ident(), half: vec3{s, s, s}}
		for _, ab := range [][2]vec3{
			{{2, 0, 0}, {2, 0, 0}},
			{{2, 3, 0}, {2, -3, 0}},
			{{2, -3, 2}, {2, 3, 2}},
			{{-2, 2, -3}, {-2, 2, 3}},
			{{-2, 2, 3}, {-2, 2, -3}},
			{{-3, -2, 0}, {2, -2, -2}},
		} {
			q := shape{a: scale(ab[0], s), b: scale(ab[1], s)}
			d := referenceSegmentBox(q.a, q.b, 0, b.center, b.rot, b.half).dist
			for _, r := range []float32{0, s, math.Nextafter32(d, 0), d, math.Nextafter32(d, math.MaxFloat32)} {
				if math.IsInf(float64(r), 0) {
					continue
				}
				q.radius = r
				want := referenceSegmentBox(q.a, q.b, r, b.center, b.rot, b.half).dist < 0
				if got := roundedBoxOverlap(&b, &q); got != want {
					t.Fatalf("scale=%g a=%v b=%v radius=%g: got %v, want %v", s, q.a, q.b, r, got, want)
				}
			}
		}
	}
}
