package vec_test

import (
	"math"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/vec"
)

// batchLengths are the batch sizes every kernel is tested at: empty, one,
// and sizes on both sides of multiples of 4, 8 and 16, so that a vector tier
// tested with the same tables has its main loop and its tail both covered.
var batchLengths = []int{0, 1, 2, 3, 4, 5, 7, 8, 9, 15, 16, 17, 31, 32, 33, 100}

var (
	nan     = float32(math.NaN())
	posInf  = float32(math.Inf(1))
	negInf  = float32(math.Inf(-1))
	negZero = float32(math.Copysign(0, -1))
)

// mul returns x*y rounded to float32 exactly once. The float64 product of
// two float32 values is exact (48 significant bits fit in 53), and the
// explicit conversion rounds it, so no compiler on any target can fuse this
// product into a following addition. The reference implementations build
// every product with it.
func mul(x, y float32) float32 {
	return float32(float64(x) * float64(y))
}

// same reports whether got and want are the same float32 bit for bit. All
// NaNs count as the same value: which NaN an operation yields is up to the
// CPU.
func same(got, want float32) bool {
	return math.Float32bits(got) == math.Float32bits(want) || (got != got && want != want)
}

func sameSlice(got, want []float32) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if !same(got[i], want[i]) {
			return false
		}
	}
	return true
}

func sameMat4(got, want vec.Mat4) bool {
	return sameSlice(got[:], want[:])
}

// newRand returns a generator with a fixed seed, so every run tests the same
// data.
func newRand(seed uint64) *rand.Rand {
	return rand.New(rand.NewPCG(seed, 0x9e3779b97f4a7c15))
}

// randFloat returns a value in [-scale, scale) with a full random mantissa,
// so products and sums are almost never exact.
func randFloat(r *rand.Rand, scale float32) float32 {
	return (r.Float32()*2 - 1) * scale
}

func randFloats(r *rand.Rand, n int, scale float32) []float32 {
	s := make([]float32, n)
	for i := range s {
		s[i] = randFloat(r, scale)
	}
	return s
}

func randMat4s(r *rand.Rand, n int) []vec.Mat4 {
	ms := make([]vec.Mat4, n)
	for i := range ms {
		for j := range ms[i] {
			ms[i][j] = randFloat(r, 4)
		}
	}
	return ms
}

// randAffines returns matrices whose bottom row is (0, 0, 0, 1).
func randAffines(r *rand.Rand, n int) []vec.Mat4 {
	ms := randMat4s(r, n)
	for i := range ms {
		ms[i][3], ms[i][7], ms[i][11], ms[i][15] = 0, 0, 0, 1
	}
	return ms
}

func newAABBs(n int) vec.AABBs {
	return vec.AABBs{
		MinX: make([]float32, n), MinY: make([]float32, n), MinZ: make([]float32, n),
		MaxX: make([]float32, n), MaxY: make([]float32, n), MaxZ: make([]float32, n),
	}
}

// setBox sets box i to the given minimum and maximum corners.
func setBox(b vec.AABBs, i int, minX, minY, minZ, maxX, maxY, maxZ float32) {
	b.MinX[i], b.MinY[i], b.MinZ[i] = minX, minY, minZ
	b.MaxX[i], b.MaxY[i], b.MaxZ[i] = maxX, maxY, maxZ
}

// randAABBs returns boxes with centres within ±spread and half-sizes up to
// 1.
func randAABBs(r *rand.Rand, n int, spread float32) vec.AABBs {
	b := newAABBs(n)
	for i := range n {
		cx, cy, cz := randFloat(r, spread), randFloat(r, spread), randFloat(r, spread)
		hx, hy, hz := r.Float32(), r.Float32(), r.Float32()
		setBox(b, i, cx-hx, cy-hy, cz-hz, cx+hx, cy+hy, cz+hz)
	}
	return b
}

// transform is one element of a vec.Transforms batch: position, rotation
// (x, y, z, w), scale.
type transform [10]float32

func newTransforms(n int) vec.Transforms {
	f := func() []float32 { return make([]float32, n) }
	return vec.Transforms{
		PosX: f(), PosY: f(), PosZ: f(),
		RotX: f(), RotY: f(), RotZ: f(), RotW: f(),
		ScaleX: f(), ScaleY: f(), ScaleZ: f(),
	}
}

// channels returns the ten slices of t in the order of a transform's
// elements.
func channels(t vec.Transforms) [10][]float32 {
	return [10][]float32{
		t.PosX, t.PosY, t.PosZ,
		t.RotX, t.RotY, t.RotZ, t.RotW,
		t.ScaleX, t.ScaleY, t.ScaleZ,
	}
}

func getTransform(t vec.Transforms, i int) transform {
	var out transform
	for c, s := range channels(t) {
		out[c] = s[i]
	}
	return out
}

func setTransform(t vec.Transforms, i int, v transform) {
	for c, s := range channels(t) {
		s[i] = v[c]
	}
}

func cloneTransforms(t vec.Transforms) vec.Transforms {
	out := newTransforms(t.Len())
	dst := channels(out)
	for c, s := range channels(t) {
		copy(dst[c], s)
	}
	return out
}

func sameTransform(got, want transform) bool {
	return sameSlice(got[:], want[:])
}

// randTransforms returns transforms with unit rotations.
func randTransforms(r *rand.Rand, n int) vec.Transforms {
	t := newTransforms(n)
	for i := range n {
		x, y, z, w := r.NormFloat64(), r.NormFloat64(), r.NormFloat64(), r.NormFloat64()
		l := math.Sqrt(x*x + y*y + z*z + w*w)
		setTransform(t, i, transform{
			randFloat(r, 100), randFloat(r, 100), randFloat(r, 100),
			float32(x / l), float32(y / l), float32(z / l), float32(w / l),
			r.Float32() + 0.5, r.Float32() + 0.5, r.Float32() + 0.5,
		})
	}
	return t
}

// mustPanic runs fn and fails unless it panics with one of this package's
// messages, which start with "vec: " and name the kernel.
func mustPanic(t *testing.T, kernel string, fn func()) {
	t.Helper()
	defer func() {
		t.Helper()
		v := recover()
		if v == nil {
			t.Errorf("%s: no panic", kernel)
			return
		}
		msg, ok := v.(string)
		if !ok || !strings.HasPrefix(msg, "vec: "+kernel+": ") {
			t.Errorf("%s: panicked with %v, want a message starting %q", kernel, v, "vec: "+kernel+": ")
		}
	}()
	fn()
}
