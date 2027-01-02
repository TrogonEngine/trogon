package scene3d

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"
)

func TestCompileSubdivision(t *testing.T) {
	faces := [][]uint32{{0, 1, 4, 3}, {1, 2, 5, 4}}
	opt := SubdivisionOptions{Creases: map[[2]uint32]float32{{4, 1}: 10}}
	surface, err := CompileSubdivision(t.Context(), 6, faces, 2, opt)
	if err != nil {
		t.Fatal(err)
	}
	// Callers can reuse the source memory even while evaluation runs.
	faces[0][0] = 99
	clear(opt.Creases)
	controls := []Vec3{{0, 0, 0}, {1, 0, 1}, {2, 0, 0}, {0, 1, 0}, {1, 1, 1}, {2, 1, 0}}
	uv := []Vec2{{0, 0}, {.5, 0}, {1, 0}, {0, 1}, {.5, 1}, {1, 1}}
	colors := []Color{{1, 0, 0, 1}, {0, 1, 0, .5}, {0, 0, 1, 1}, {1, 0, 0, 1}, {0, 1, 0, .5}, {0, 0, 1, 1}}
	first, err := surface.Geometry(controls, uv, colors)
	if err != nil || first.Triangles() != 64 || len(first.colors) != 50 {
		t.Fatal(err)
	}
	seam := 0
	for i, c := range first.colors {
		v := first.vertices[i*stride:]
		if v[0] == 1 {
			seam++
			if v[2] != 1 || v[6] != .5 || c != ([4]float32{0, 1, 0, .5}) {
				t.Fatal("wrong crease attributes", c, v[:8])
			}
		}
	}
	if seam != 10 {
		t.Fatal("crease normals not split", seam)
	}
	original := slices.Clone(first.vertices)
	controls[0][2] = 2
	other, err := surface.Geometry(controls, nil, nil)
	if err != nil || !slices.Equal(original, first.vertices) || other.point(0) == first.point(0) || !slices.Equal(first.indices, other.indices) {
		t.Fatal("reusing a plan mutated an earlier result", err)
	}
	for _, test := range []struct {
		xyz []Vec3
		uv  []Vec2
		c   []Color
	}{
		{controls[:5], nil, nil}, {controls, uv[:1], nil}, {controls, nil, colors[:2]},
	} {
		if _, err := surface.Geometry(test.xyz, test.uv, test.c); err == nil {
			t.Fatal("mismatched controls accepted")
		}
	}
}

func TestCompileSubdivisionLimits(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := CompileSubdivision(ctx, 3, [][]uint32{{0, 1, 2}}, 1, SubdivisionOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored cancellation", err)
	}
	faces := make([][]uint32, 1000)
	for i := range faces {
		faces[i] = []uint32{0, 1, 2, 3}
	}
	if _, err := CompileSubdivision(t.Context(), 4, faces, 5, SubdivisionOptions{}); err == nil || err.Error() != "subdivision triangle budget exceeded" {
		t.Fatal("expansion limit", err)
	}
	for _, test := range []struct {
		face []uint32
		opts SubdivisionOptions
	}{
		{[]uint32{0, 1, 2, 3}, SubdivisionOptions{Scheme: "loop"}},
		{[]uint32{0, 1, 2, 3}, SubdivisionOptions{Corners: map[uint32]float32{0: float32(math.NaN())}}},
		{[]uint32{0, 1, 2}, SubdivisionOptions{Creases: map[[2]uint32]float32{{1, 0}: 1, {0, 1}: 2}}},
		{[]uint32{0, 1, 0, 2}, SubdivisionOptions{}},
		{[]uint32{0, 1, 4}, SubdivisionOptions{}},
	} {
		if _, err := CompileSubdivision(t.Context(), 4, [][]uint32{test.face}, 1, test.opts); err == nil {
			t.Fatal("invalid topology accepted", test)
		}
	}
}
