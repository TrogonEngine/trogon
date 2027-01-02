package vec_test

import (
	"math"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/vec"
)

func TestBlend(t *testing.T) {
	t.Logf("AVX2=%t AVX512=%t", vec.AVX2(), vec.AVX512())
	r := newRand(825)
	for n := 0; n <= 65; n++ {
		a, b := randFloats(r, n+2, 8)[1:n+1], randFloats(r, n, 2)
		want := make([]float32, n)
		vec.BlendScalar(want, a, b, -.19, 1.19)
		left, right := slices.Clone(a), slices.Clone(b)
		vec.Blend(left, left, b, -.19, 1.19)
		vec.Blend(right, a, right, -.19, 1.19)
		got := make([]float32, n+2)
		got[0], got[n+1] = 1, 2
		vec.Blend(got[1:n+1], a, b, -.19, 1.19)
		if !sameSlice(left, want) || !sameSlice(right, want) || !sameSlice(got[1:n+1], want) || got[0] != 1 || got[n+1] != 2 {
			t.Fatalf("blend or tail changed at length %d", n)
		}
	}
}

func TestBlendLengths(t *testing.T) {
	for _, blend := range []func([]float32, []float32, []float32, float32, float32){vec.Blend, vec.BlendScalar} {
		func() {
			out := make([]float32, 17)
			out[0] = 5
			defer func() {
				if recover() == nil || out[0] != 5 {
					t.Fatal("bad lengths must panic before writing")
				}
			}()
			blend(out, out, out[:16], 0, 0)
		}()
	}
}

func TestPaletteAliases(t *testing.T) {
	r := newRand(826)
	// Non-affine bottom rows must still be ignored, even in place.
	a, b := randMat4s(r, 19), randMat4s(r, 19)
	a[0][3], b[2][15] = float32(math.NaN()), float32(math.Inf(1))
	for _, right := range [][]vec.Mat4{a, b} {
		want := make([]vec.Mat4, len(a))
		vec.BuildJointPaletteScalar(want, a, right)
		x, y := slices.Clone(a), slices.Clone(right)
		vec.BuildJointPalette(x, x, right)
		vec.BuildJointPalette(y, a, y)
		for i := range want {
			if !sameMat4(x[i], want[i]) || !sameMat4(y[i], want[i]) {
				t.Fatalf("incorrect in-place palette at joint %d", i)
			}
		}
	}
}
