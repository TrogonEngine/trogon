package vec_test

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/vec"
)

func TestSphereFrustum(t *testing.T) {
	for _, n := range []int{0, 1, 7, 8, 9, 15, 16, 17, 31, 63, 64, 65, 4095} {
		for k := 0; k <= 6; k++ {
			p := append(slices.Clone(planes5), vec.Plane{Y: 1, D: 2})[:k]
			wantPlanes := slices.Clone(p)
			f := vec.PrepareSphereFrustum(p)
			clear(p)
			s := testSpheres(n + 1)
			s.X, s.Y, s.Z, s.Radius = s.X[1:], s.X[:n], s.Z[1:], s.Radius[1:]
			if n >= 8 {
				s.X[0], s.X[1], s.X[2] = float32(math.NaN()), math.SmallestNonzeroFloat32, float32(math.Copysign(0, -1))
				s.X[3], s.Radius[3] = -2, 0
			}
			got := bytes.Repeat([]byte{73}, (n+7)/8+2)
			want := slices.Clone(got)
			f.Mask(got[1:], s)
			vec.SphereMaskScalar(want[1:], wantPlanes, s)
			if !bytes.Equal(got, want) {
				t.Fatalf("%d spheres, %d planes: got %x, want %x", n, k, got, want)
			}
		}
	}
}

func TestSphereFrustumLengths(t *testing.T) {
	for _, test := range []string{"planes", "input", "output"} {
		t.Run(test, func(t *testing.T) {
			var dst = [2]byte{1, 2}
			defer func() {
				if recover() == nil || dst != [2]byte{1, 2} {
					t.Fatal("expected panic before output")
				}
			}()
			if test == "planes" {
				vec.PrepareSphereFrustum(make([]vec.Plane, 7))
			}
			s := testSpheres(9)
			f := vec.PrepareSphereFrustum(planes5)
			if test == "input" {
				s.Y = s.Y[:8]
				f.Mask(dst[:], s)
				return
			}
			f.Mask(dst[:1], s)
		})
	}
}

func BenchmarkSphereFrustum(b *testing.B) {
	f := vec.PrepareSphereFrustum(planes5)
	for _, n := range []int{12, 64, 256, 4096} {
		s := testSpheres(n)
		dst := make([]byte, (n+7)/8)
		b.Run(fmt.Sprintf("current/%d", n), func(b *testing.B) {
			for b.Loop() {
				vec.SphereMask(dst, planes5, s)
			}
		})
		b.Run(fmt.Sprintf("prepared/%d", n), func(b *testing.B) {
			for b.Loop() {
				f.Mask(dst, s)
			}
		})
	}
}
