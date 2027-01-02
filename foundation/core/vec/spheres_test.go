package vec_test

import (
	"bytes"
	"math"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/vec"
)

var planes5 = []vec.Plane{{X: 2, D: 4}, {X: -1, D: 2}, {Y: .5, D: 1}, {Y: -.3, Z: .2, D: 2}, {Z: -1, D: 3}}

func testSpheres(n int) vec.Spheres {
	r := newRand(88)
	s := vec.Spheres{X: randFloats(r, n, 6), Y: randFloats(r, n, 6), Z: randFloats(r, n, 6), Radius: randFloats(r, n, 1)}
	for i, x := range s.Radius {
		s.Radius[i] = x * x
	}
	return s
}

func TestSphereMask(t *testing.T) {
	t.Logf("AVX2 enabled = %v", vec.AVX2())
	for _, n := range batchLengths {
		s := testSpheres(n)
		m := (n + 7) / 8
		for _, planes := range [][]vec.Plane{nil, planes5} {
			got := bytes.Repeat([]byte{99}, m+1)
			want := slices.Clone(got)
			vec.SphereMask(got, planes, s)
			vec.SphereMaskScalar(want, planes, s)
			if !bytes.Equal(got, want) || got[m] != 99 {
				t.Fatalf("n=%d: mask %x, want %x", n, got, want)
			}
			if n%8 != 0 && got[m-1]>>(n%8) != 0 {
				t.Fatal("dirty tail bits")
			}
		}
	}
	var z [9]float32
	s := vec.Spheres{X: []float32{-1, -2, 0, 1, -.125, float32(math.NaN()), -1.01, -1, -1.01}, Y: z[:], Z: z[:], Radius: []float32{1, 1, 0, 0, 0, 1, 1, 1, 1}}
	var bits [2]byte
	vec.SphereMask(bits[:], []vec.Plane{{X: 2}}, s)
	if bits != [2]byte{0b10101101, 0} {
		t.Fatalf("touching, outside, NaN: %08b", bits)
	}
	if testing.AllocsPerRun(30, func() { vec.SphereMask(bits[:], planes5, s) }) != 0 {
		t.Fatal("allocated")
	}
}

func TestSphereMaskRejectsBadLengths(t *testing.T) {
	for _, bad := range []string{"out", "radius"} {
		t.Run(bad, func(t *testing.T) {
			s := testSpheres(9)
			out := []byte{42, 43}
			if bad == "out" {
				out = out[:1]
			} else {
				s.Radius = s.Radius[:8]
			}
			defer func() {
				if recover() == nil || out[0] != 42 {
					t.Fatal("expected panic before first write")
				}
			}()
			vec.SphereMask(out, planes5, s)
		})
	}
}

func TestVectorAliases(t *testing.T) {
	r := newRand(65)
	for _, n := range batchLengths {
		a, b := randMat4s(r, n), randMat4s(r, n)
		want := make([]vec.Mat4, n)
		vec.MulMat4BatchScalar(want, a, b)
		x, y := slices.Clone(a), slices.Clone(b)
		vec.MulMat4Batch(x, x, b)
		vec.MulMat4Batch(y, a, y)
		if !slices.Equal(x, want) || !slices.Equal(y, want) {
			t.Fatal("in-place matrix product", n)
		}
		u := randFloats(r, n+1, 5)[1:]
		v := slices.Clone(u)
		vec.MixInto(u, u, .17)
		vec.MixIntoScalar(v, v, .17)
		if !sameSlice(u, v) {
			t.Fatal("in-place audio", n)
		}
	}
}

func BenchmarkVectorDispatch(b *testing.B) {
	const n = 4096
	s := testSpheres(n)
	out := make([]byte, n/8)
	r := newRand(89)
	boxes := randAABBs(r, n, 6)
	indices := make([]uint32, n)
	a, c, dst := randMat4s(r, n), randMat4s(r, n), make([]vec.Mat4, n)
	for _, test := range []struct {
		name string
		run  func()
	}{
		{"spheres", func() { vec.SphereMask(out, planes5, s) }},
		{"boxes", func() { vec.CullAABBs(indices, planes5, boxes) }},
		{"matrices", func() { vec.MulMat4Batch(dst, a, c) }},
		{"audio", func() { vec.MixInto(s.X, s.Y, 0) }},
		{"blend", func() { vec.Blend(s.Z, s.X, s.Y, .25, .75) }},
		{"palette", func() { vec.BuildJointPalette(dst, a, c) }},
	} {
		b.Run(test.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				test.run()
			}
		})
	}
}
