package vec_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/vec"
)

// The benchmarks call the scalar tier by name, so their numbers stay the
// scalar baseline once a vector tier exists. Sizes are frame-shaped: the
// 10,000 entities of the tick budget, a crowd's worth of joints, one audio
// buffer.

func BenchmarkCullAABBsScalar(b *testing.B) {
	const n = 10000
	r := newRand(70)
	boxes := randAABBs(r, n, 40)
	// Five planes, as for a frustum with no far plane.
	planes := []vec.Plane{
		{X: 1, D: 20}, {X: -1, D: 20}, {Y: 1, D: 20}, {Y: -1, D: 20}, {Z: -1, D: 20},
	}
	visible := make([]uint32, n)
	b.ReportAllocs()
	var count int
	for b.Loop() {
		count = vec.CullAABBsScalar(visible, planes, boxes)
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/n, "ns/box")
	if count == 0 || count == n {
		b.Fatalf("benchmark data is one-sided: %d of %d visible", count, n)
	}
}

func BenchmarkMulMat4BatchScalar(b *testing.B) {
	const n = 10000
	r := newRand(71)
	ma, mb, dst := randMat4s(r, n), randMat4s(r, n), make([]vec.Mat4, n)
	b.ReportAllocs()
	for b.Loop() {
		vec.MulMat4BatchScalar(dst, ma, mb)
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/n, "ns/matrix")
}

func BenchmarkBuildJointPaletteScalar(b *testing.B) {
	const n = 64 * 64 // 64 skinned characters of 64 joints
	r := newRand(72)
	joints, inverseBind, palette := randAffines(r, n), randAffines(r, n), make([]vec.Mat4, n)
	b.ReportAllocs()
	for b.Loop() {
		vec.BuildJointPaletteScalar(palette, joints, inverseBind)
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/n, "ns/joint")
}

func BenchmarkLerpTransformsScalar(b *testing.B) {
	const n = 10000
	r := newRand(73)
	ta, tb, dst := randTransforms(r, n), randTransforms(r, n), newTransforms(n)
	b.ReportAllocs()
	for b.Loop() {
		vec.LerpTransformsScalar(dst, ta, tb, 0.37)
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/n, "ns/transform")
}

func BenchmarkMixIntoScalar(b *testing.B) {
	const n = 1024 // 512 stereo frames
	r := newRand(74)
	src, dst := randFloats(r, n, 1), make([]float32, n)
	b.ReportAllocs()
	b.SetBytes(n * 4)
	for b.Loop() {
		// A gain of zero keeps dst from growing without bound over the run
		// while doing the same arithmetic.
		vec.MixIntoScalar(dst, src, 0)
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/n, "ns/sample")
}
