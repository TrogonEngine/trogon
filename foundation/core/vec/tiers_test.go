package vec_test

import (
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/vec"
)

// TestDispatchMatchesScalar compares each kernel's unsuffixed name with its
// scalar reference. Keep the SIMD implementations bit-exact, including
// the tails on either side of a vector boundary.
func TestDispatchMatchesScalar(t *testing.T) {
	r := newRand(60)
	for _, n := range batchLengths {
		planes := []vec.Plane{
			{X: 1, D: 3}, {X: -1, D: 3}, {Y: 1, D: 3}, {Y: -1, D: 3}, {Z: -1, D: 3},
		}
		boxes := randAABBs(r, n, 6)
		got, want := make([]uint32, n), make([]uint32, n)
		gotN := vec.CullAABBs(got, planes, boxes)
		wantN := vec.CullAABBsScalar(want, planes, boxes)
		if !slices.Equal(got[:gotN], want[:wantN]) {
			t.Fatalf("CullAABBs, n = %d: %v, scalar %v", n, got[:gotN], want[:wantN])
		}

		a, b := randMat4s(r, n), randMat4s(r, n)
		gotM, wantM := make([]vec.Mat4, n), make([]vec.Mat4, n)
		vec.MulMat4Batch(gotM, a, b)
		vec.MulMat4BatchScalar(wantM, a, b)
		for i := range gotM {
			if !sameMat4(gotM[i], wantM[i]) {
				t.Fatalf("MulMat4Batch, n = %d: element %d differs from scalar", n, i)
			}
		}

		a, b = randAffines(r, n), randAffines(r, n)
		vec.BuildJointPalette(gotM, a, b)
		vec.BuildJointPaletteScalar(wantM, a, b)
		for i := range gotM {
			if !sameMat4(gotM[i], wantM[i]) {
				t.Fatalf("BuildJointPalette, n = %d: element %d differs from scalar", n, i)
			}
		}

		ta, tb := randTransforms(r, n), randTransforms(r, n)
		for _, alpha := range []float32{0, 0.4, 1} {
			gotT, wantT := newTransforms(n), newTransforms(n)
			vec.LerpTransforms(gotT, ta, tb, alpha)
			vec.LerpTransformsScalar(wantT, ta, tb, alpha)
			for i := range n {
				if !sameTransform(getTransform(gotT, i), getTransform(wantT, i)) {
					t.Fatalf("LerpTransforms, t = %v, n = %d: transform %d differs from scalar", alpha, n, i)
				}
			}
		}

		src := randFloats(r, n, 1)
		gotF := randFloats(r, n, 1)
		wantF := slices.Clone(gotF)
		vec.MixInto(gotF, src, 0.8)
		vec.MixIntoScalar(wantF, src, 0.8)
		if !sameSlice(gotF, wantF) {
			t.Fatalf("MixInto, n = %d: differs from scalar", n)
		}
	}
}

// TestKernelsDoNotAllocate is the allocation gate for the package: no kernel
// allocates, under either name, at any batch size.
func TestKernelsDoNotAllocate(t *testing.T) {
	const n = 257
	r := newRand(61)
	planes := []vec.Plane{{X: 1, D: 3}, {X: -1, D: 3}, {Y: 1, D: 3}, {Y: -1, D: 3}, {Z: -1, D: 3}}
	boxes := randAABBs(r, n, 6)
	visible := make([]uint32, n)
	spheres, mask := testSpheres(n), make([]byte, (n+7)/8)
	ma, mb, mdst := randAffines(r, n), randAffines(r, n), make([]vec.Mat4, n)
	ta, tb, tdst := randTransforms(r, n), randTransforms(r, n), newTransforms(n)
	src, dst := randFloats(r, n, 1), make([]float32, n)
	empty := vec.Transforms{}

	var sink int
	kernels := []struct {
		name string
		run  func()
	}{
		{"Blend", func() { vec.Blend(dst, src, dst, .8, .2) }},
		{"BlendScalar", func() { vec.BlendScalar(dst, src, dst, .8, .2) }},
		{"SphereMask", func() { vec.SphereMask(mask, planes, spheres) }},
		{"SphereMaskScalar", func() { vec.SphereMaskScalar(mask, planes, spheres) }},
		{"CullAABBs", func() { sink += vec.CullAABBs(visible, planes, boxes) }},
		{"CullAABBsScalar", func() { sink += vec.CullAABBsScalar(visible, planes, boxes) }},
		{"CullAABBsScalar, empty", func() { sink += vec.CullAABBsScalar(nil, planes, vec.AABBs{}) }},
		{"MulMat4Batch", func() { vec.MulMat4Batch(mdst, ma, mb) }},
		{"MulMat4BatchScalar", func() { vec.MulMat4BatchScalar(mdst, ma, mb) }},
		{"MulMat4BatchScalar, in place", func() { vec.MulMat4BatchScalar(mdst, mdst, mb) }},
		{"BuildJointPalette", func() { vec.BuildJointPalette(mdst, ma, mb) }},
		{"BuildJointPaletteScalar", func() { vec.BuildJointPaletteScalar(mdst, ma, mb) }},
		{"LerpTransforms", func() { vec.LerpTransforms(tdst, ta, tb, 0.5) }},
		{"LerpTransformsScalar", func() { vec.LerpTransformsScalar(tdst, ta, tb, 0.5) }},
		{"LerpTransformsScalar, t = 1", func() { vec.LerpTransformsScalar(tdst, ta, tb, 1) }},
		{"LerpTransformsScalar, empty", func() { vec.LerpTransformsScalar(empty, empty, empty, 0.5) }},
		{"MixInto", func() { vec.MixInto(dst, src, 0.5) }},
		{"MixIntoScalar", func() { vec.MixIntoScalar(dst, src, 0.5) }},
	}
	for _, k := range kernels {
		if allocs := testing.AllocsPerRun(100, k.run); allocs != 0 {
			t.Errorf("%s allocated %v times per run, want 0", k.name, allocs)
		}
	}
	_ = sink
}
