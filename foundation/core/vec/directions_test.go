package vec_test

import (
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/vec"
)

func TestTransformDirections(t *testing.T) {
	r := newRand(918)
	for _, n := range batchLengths {
		src := vec.Vec3s{X: randFloats(r, n, 4), Y: randFloats(r, n, 4), Z: randFloats(r, n, 4)}
		if n >= 8 {
			src.X[1], src.Y[2], src.Z[3], src.X[n-1] = nan, posInf, negZero, negInf
		}
		var m vec.Mat3
		for i := range m {
			m[i] = randFloat(r, 4)
		}
		for _, run := range []func(vec.Vec3s, vec.Vec3s, vec.Mat3){vec.TransformDirectionsScalar, vec.TransformDirections} {
			out := vec.Vec3s{X: slices.Clone(src.X), Y: slices.Clone(src.Y), Z: slices.Clone(src.Z)}
			run(out, out, m)
			for row, results := range [][]float32{out.X, out.Y, out.Z} {
				for i, v := range results {
					want := mul(src.X[i], m[row]) + mul(src.Y[i], m[row+3]) + mul(src.Z[i], m[row+6])
					if !same(v, want) {
						t.Fatalf("n=%d, direction %d, component %d: got %v, want %v", n, i, row, v, want)
					}
				}
			}
		}
	}
}

func TestTransformDirectionsLengths(t *testing.T) {
	v := vec.Vec3s{X: make([]float32, 8), Y: make([]float32, 8), Z: make([]float32, 8)}
	v.X[0] = 9
	in := v
	in.Z = in.Z[:7]
	defer func() {
		if recover() == nil || v.X[0] != 9 {
			t.Fatal("length mismatch must panic before updating dst")
		}
	}()
	vec.TransformDirections(v, in, vec.Mat3{})
}

func BenchmarkTransformDirections(b *testing.B) {
	const n = 4096
	r := newRand(919)
	src := vec.Vec3s{X: randFloats(r, n, 4), Y: randFloats(r, n, 4), Z: randFloats(r, n, 4)}
	dst := vec.Vec3s{X: make([]float32, n), Y: make([]float32, n), Z: make([]float32, n)}
	m := vec.Mat3{.25, .5, -.5, -.5, .7, 2, 1, 0, .2}
	b.Run("scalar", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			vec.TransformDirectionsScalar(dst, src, m)
		}
	})
	b.Run("dispatch", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			vec.TransformDirections(dst, src, m)
		}
	})
}
