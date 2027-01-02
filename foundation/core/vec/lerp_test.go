package vec_test

import (
	"math"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/vec"
)

// refLerp blends one transform by the kernel's documented formula.
func refLerp(a, b transform, t float32) transform {
	if t == 0 {
		return a
	}
	if t == 1 {
		return b
	}
	u := 1 - t
	var out transform
	for _, c := range []int{0, 1, 2, 7, 8, 9} { // position and scale
		out[c] = mul(a[c], u) + mul(b[c], t)
	}
	qa, qb := a[3:7], [4]float32(b[3:7])
	if mul(qa[0], qb[0])+mul(qa[1], qb[1])+mul(qa[2], qb[2])+mul(qa[3], qb[3]) < 0 {
		qb = [4]float32{-qb[0], -qb[1], -qb[2], -qb[3]}
	}
	var q [4]float32
	for c := range q {
		q[c] = mul(qa[c], u) + mul(qb[c], t)
	}
	lenSq := mul(q[0], q[0]) + mul(q[1], q[1]) + mul(q[2], q[2]) + mul(q[3], q[3])
	inv := 1 / float32(math.Sqrt(float64(lenSq)))
	for c := range q {
		out[3+c] = q[c] * inv
	}
	return out
}

func lerpOne(a, b transform, t float32) transform {
	ta, tb, dst := newTransforms(1), newTransforms(1), newTransforms(1)
	setTransform(ta, 0, a)
	setTransform(tb, 0, b)
	vec.LerpTransformsScalar(dst, ta, tb, t)
	return getTransform(dst, 0)
}

func near(got, want transform, tolerance float64) bool {
	for i := range got {
		if !(math.Abs(float64(got[i])-float64(want[i])) <= tolerance) {
			return false
		}
	}
	return true
}

func TestLerpTransformsCases(t *testing.T) {
	sqrtHalf := float32(math.Sqrt(0.5))
	sin225, cos225 := float32(math.Sin(math.Pi/8)), float32(math.Cos(math.Pi/8))
	rest := transform{0, 0, 0, 0, 0, 0, 1, 1, 1, 1}
	quarterY := transform{0, 0, 0, 0, sqrtHalf, 0, sqrtHalf, 1, 1, 1} // 90 degrees about Y
	tests := []struct {
		name string
		a, b transform
		t    float32
		want transform
	}{
		{"position and scale halfway",
			transform{0, 10, -4, 0, 0, 0, 1, 1, 1, 1},
			transform{2, 20, 4, 0, 0, 0, 1, 3, 1, 5},
			0.5,
			transform{1, 15, 0, 0, 0, 0, 1, 2, 1, 3}},
		{"position a quarter of the way",
			transform{0, 8, -8, 0, 0, 0, 1, 1, 1, 1},
			transform{4, 0, 8, 0, 0, 0, 1, 1, 1, 1},
			0.25,
			transform{1, 6, -4, 0, 0, 0, 1, 1, 1, 1}},
		{"rotation halfway is half the angle", rest, quarterY, 0.5,
			transform{0, 0, 0, 0, sin225, 0, cos225, 1, 1, 1}},
		// -q is the same rotation as q; the blend must not go the long way
		// round through the opposite orientation.
		{"rotation takes the shorter arc", rest,
			transform{0, 0, 0, 0, -sqrtHalf, 0, -sqrtHalf, 1, 1, 1}, 0.5,
			transform{0, 0, 0, 0, sin225, 0, cos225, 1, 1, 1}},
		{"same rotation stays put", quarterY, quarterY, 0.3, quarterY},
		{"extrapolates past b",
			transform{1, 1, 1, 0, 0, 0, 1, 1, 1, 1},
			transform{2, 3, 4, 0, 0, 0, 1, 1, 1, 1},
			2,
			transform{3, 5, 7, 0, 0, 0, 1, 1, 1, 1}},
		{"extrapolates before a",
			transform{1, 1, 1, 0, 0, 0, 1, 1, 1, 1},
			transform{2, 3, 4, 0, 0, 0, 1, 1, 1, 1},
			-1,
			transform{0, -1, -2, 0, 0, 0, 1, 1, 1, 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := lerpOne(tt.a, tt.b, tt.t)
			if !near(got, tt.want, 1e-6) {
				t.Fatalf("got  %v\nwant %v", got, tt.want)
			}
			if ref := refLerp(tt.a, tt.b, tt.t); !sameTransform(got, ref) {
				t.Fatalf("got       %v\nreference %v", got, ref)
			}
		})
	}
}

// TestLerpTransformsEnds proves t == 0 and t == 1 copy the inputs bit for
// bit, even values a blend would change: negative zero, NaN, a rotation that
// is not unit length. Blueprint §15.1 relies on it: a single step while
// paused forces alpha to 1 "so the stepped state is shown exactly".
func TestLerpTransformsEnds(t *testing.T) {
	const n = 5
	r := newRand(40)
	a, b := randTransforms(r, n), randTransforms(r, n)
	setTransform(a, 1, transform{negZero, nan, posInf, 0.1, 0.2, 0.3, 0.4, negZero, 1, 1})
	setTransform(b, 1, transform{nan, negZero, negInf, 3, 0, 0, 0, 0, 0, 0})
	setTransform(b, 3, transform{negZero, negZero, negZero, 0, 0, 0, 0, negZero, negZero, negZero})

	for _, end := range []struct {
		t    float32
		want vec.Transforms
	}{{0, a}, {1, b}} {
		dst := randTransforms(r, n) // stale data that must be overwritten
		vec.LerpTransformsScalar(dst, a, b, end.t)
		for i := range n {
			if got, want := getTransform(dst, i), getTransform(end.want, i); !sameTransform(got, want) {
				t.Fatalf("t = %v: transform %d = %v, want an exact copy of %v", end.t, i, got, want)
			}
		}
	}
}

func TestLerpTransformsMatchesReference(t *testing.T) {
	r := newRand(41)
	for _, alpha := range []float32{0, 1, 0.5, 0.25, 1.0 / 3, 0.9, 1e-7, 0.99999994, -0.5, 1.75} {
		for _, n := range batchLengths {
			a, b := randTransforms(r, n), randTransforms(r, n)
			dst := newTransforms(n)
			vec.LerpTransformsScalar(dst, a, b, alpha)
			for i := range n {
				got, want := getTransform(dst, i), refLerp(getTransform(a, i), getTransform(b, i), alpha)
				if !sameTransform(got, want) {
					t.Fatalf("t = %v, n = %d: transform %d =\n%v\nwant\n%v", alpha, n, i, got, want)
				}
			}
		}
	}
}

// TestLerpTransformsRotationProperties checks what the reference comparison
// cannot: blended rotations are unit length, and negating either input
// rotation changes at most the sign of the result.
func TestLerpTransformsRotationProperties(t *testing.T) {
	const n = 100
	r := newRand(42)
	a, b := randTransforms(r, n), randTransforms(r, n)
	flipped := cloneTransforms(b)
	for _, s := range [][]float32{flipped.RotX, flipped.RotY, flipped.RotZ, flipped.RotW} {
		for i := range s {
			s[i] = -s[i]
		}
	}
	for _, alpha := range []float32{0.1, 0.5, 0.9} {
		dst, dstFlipped := newTransforms(n), newTransforms(n)
		vec.LerpTransformsScalar(dst, a, b, alpha)
		vec.LerpTransformsScalar(dstFlipped, a, flipped, alpha)
		for i := range n {
			x, y, z, w := float64(dst.RotX[i]), float64(dst.RotY[i]), float64(dst.RotZ[i]), float64(dst.RotW[i])
			if l := math.Sqrt(x*x + y*y + z*z + w*w); math.Abs(l-1) > 1e-6 {
				t.Fatalf("t = %v: rotation %d has length %v", alpha, i, l)
			}
			// The blend lies between a and the nearer of b and -b, which
			// are at most a quarter turn apart in quaternion space, so it
			// is never on the far side of a.
			if dot := x*float64(a.RotX[i]) + y*float64(a.RotY[i]) + z*float64(a.RotZ[i]) + w*float64(a.RotW[i]); dot < -1e-6 {
				t.Fatalf("t = %v: rotation %d has dot product %v with a, want the shorter arc", alpha, i, dot)
			}
			// Exact ties (dot == 0) aside, b and -b blend to the same
			// quaternion: the kernel negates whichever is further.
			if got, want := getTransform(dstFlipped, i), getTransform(dst, i); !sameTransform(got, want) {
				t.Fatalf("t = %v: transform %d with b negated =\n%v\nwant\n%v", alpha, i, got, want)
			}
		}
	}
}

// TestLerpTransformsNonFinite proves the documented degenerate cases and
// that a bad transform does not disturb its neighbours.
func TestLerpTransformsNonFinite(t *testing.T) {
	const n = 9
	r := newRand(43)
	a, b := randTransforms(r, n), randTransforms(r, n)
	cleanA, cleanB := cloneTransforms(a), cloneTransforms(b)

	// Both rotations all-zero: the blend has zero length.
	a.RotX[2], a.RotY[2], a.RotZ[2], a.RotW[2] = 0, 0, 0, 0
	b.RotX[2], b.RotY[2], b.RotZ[2], b.RotW[2] = 0, 0, 0, 0
	nanPos := getTransform(a, 4)
	nanPos[0] = nan
	setTransform(a, 4, nanPos)
	infScale := getTransform(b, 6)
	infScale[9] = posInf
	setTransform(b, 6, infScale)

	dst, clean := newTransforms(n), newTransforms(n)
	vec.LerpTransformsScalar(dst, a, b, 0.5)
	vec.LerpTransformsScalar(clean, cleanA, cleanB, 0.5)

	for i := range n {
		got := getTransform(dst, i)
		switch i {
		case 2:
			for c := 3; c < 7; c++ {
				if got[c] == got[c] {
					t.Fatalf("zero-length rotation: component %d = %v, want NaN", c, got[c])
				}
			}
			if want := getTransform(clean, i); !sameSlice(got[:3], want[:3]) || !sameSlice(got[7:], want[7:]) {
				t.Fatalf("zero-length rotation changed position or scale: %v, want %v", got, want)
			}
		case 4:
			if got[0] == got[0] {
				t.Fatalf("NaN position: PosX = %v, want NaN", got[0])
			}
			if want := getTransform(clean, i); !sameSlice(got[1:], want[1:]) {
				t.Fatalf("NaN position leaked into other components: %v, want %v", got, want)
			}
		case 6:
			if got[9] != posInf {
				t.Fatalf("Inf scale: ScaleZ = %v, want +Inf", got[9])
			}
			if want := getTransform(clean, i); !sameSlice(got[:9], want[:9]) {
				t.Fatalf("Inf scale leaked into other components: %v, want %v", got, want)
			}
		default:
			if want := getTransform(clean, i); !sameTransform(got, want) {
				t.Fatalf("transform %d was disturbed by a neighbour: %v, want %v", i, got, want)
			}
		}
	}
}

func TestLerpTransformsInPlace(t *testing.T) {
	const n = 17
	r := newRand(44)
	a, b := randTransforms(r, n), randTransforms(r, n)
	want := newTransforms(n)
	vec.LerpTransformsScalar(want, a, b, 0.3)

	for _, alias := range []string{"a", "b"} {
		ca, cb := cloneTransforms(a), cloneTransforms(b)
		dst := ca
		if alias == "b" {
			dst = cb
		}
		vec.LerpTransformsScalar(dst, ca, cb, 0.3)
		for i := range n {
			if got, w := getTransform(dst, i), getTransform(want, i); !sameTransform(got, w) {
				t.Fatalf("dst is %s: transform %d = %v, want %v", alias, i, got, w)
			}
		}
	}
}

func TestLerpTransformsPreconditions(t *testing.T) {
	// dst, a or b as a whole has a different length.
	for which := range 3 {
		ts := [3]vec.Transforms{newTransforms(4), newTransforms(4), newTransforms(4)}
		ts[which] = newTransforms(3)
		mustPanic(t, "LerpTransforms", func() {
			vec.LerpTransformsScalar(ts[0], ts[1], ts[2], 0.5)
		})
	}
	// One slice of one argument has a different length; t == 1 must check
	// too, although it only copies.
	for which := range 3 {
		for channel := range 10 {
			for _, alpha := range []float32{0.5, 1} {
				ts := [3]vec.Transforms{newTransforms(4), newTransforms(4), newTransforms(4)}
				short := make([]float32, 3)
				switch channel {
				case 0:
					ts[which].PosX = short
				case 1:
					ts[which].PosY = short
				case 2:
					ts[which].PosZ = short
				case 3:
					ts[which].RotX = short
				case 4:
					ts[which].RotY = short
				case 5:
					ts[which].RotZ = short
				case 6:
					ts[which].RotW = short
				case 7:
					ts[which].ScaleX = short
				case 8:
					ts[which].ScaleY = short
				case 9:
					ts[which].ScaleZ = short
				}
				mustPanic(t, "LerpTransforms", func() {
					vec.LerpTransformsScalar(ts[0], ts[1], ts[2], alpha)
				})
			}
		}
	}
	// Nothing to do is not an error.
	vec.LerpTransformsScalar(vec.Transforms{}, vec.Transforms{}, newTransforms(0), 0.5)
}
