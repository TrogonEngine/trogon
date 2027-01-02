package vec_test

import (
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/vec"
)

// refCull is the straightforward culling reference: box by box, plane by
// plane, picking the corner furthest along the plane's normal.
func refCull(planes []vec.Plane, b vec.AABBs) []uint32 {
	visible := []uint32{}
	for i := range b.Len() {
		outside := false
		for _, p := range planes {
			x, y, z := b.MaxX[i], b.MaxY[i], b.MaxZ[i]
			if p.X < 0 {
				x = b.MinX[i]
			}
			if p.Y < 0 {
				y = b.MinY[i]
			}
			if p.Z < 0 {
				z = b.MinZ[i]
			}
			if mul(p.X, x)+mul(p.Y, y)+mul(p.Z, z)+p.D < 0 {
				outside = true
			}
		}
		if !outside {
			visible = append(visible, uint32(i))
		}
	}
	return visible
}

// cull runs the kernel into a fresh output slice and returns the visible
// indices.
func cull(planes []vec.Plane, b vec.AABBs) []uint32 {
	visible := make([]uint32, b.Len())
	n := vec.CullAABBsScalar(visible, planes, b)
	return visible[:n]
}

// cubePlanes bounds the cube -1..1 on every axis, normals pointing inwards.
var cubePlanes = []vec.Plane{
	{X: 1, D: 1}, {X: -1, D: 1},
	{Y: 1, D: 1}, {Y: -1, D: 1},
	{Z: 1, D: 1}, {Z: -1, D: 1},
}

func TestCullAABBsCases(t *testing.T) {
	type box struct{ minX, minY, minZ, maxX, maxY, maxZ float32 }
	tests := []struct {
		name   string
		planes []vec.Plane
		box    box
		want   bool // visible
	}{
		{"inside", cubePlanes, box{-0.5, -0.5, -0.5, 0.5, 0.5, 0.5}, true},
		{"straddles +x", cubePlanes, box{0.5, -0.5, -0.5, 1.5, 0.5, 0.5}, true},
		{"outside +x", cubePlanes, box{2, -0.5, -0.5, 3, 0.5, 0.5}, false},
		{"outside -x", cubePlanes, box{-3, -0.5, -0.5, -2, 0.5, 0.5}, false},
		{"touches +x from outside", cubePlanes, box{1, -0.5, -0.5, 2, 0.5, 0.5}, true},
		{"just past +x", cubePlanes, box{1.0000001, -0.5, -0.5, 2, 0.5, 0.5}, false},
		{"outside +y", cubePlanes, box{-0.5, 2, -0.5, 0.5, 3, 0.5}, false},
		{"outside -y", cubePlanes, box{-0.5, -3, -0.5, 0.5, -2, 0.5}, false},
		{"outside +z", cubePlanes, box{-0.5, -0.5, 2, 0.5, 0.5, 3}, false},
		{"outside -z", cubePlanes, box{-0.5, -0.5, -3, 0.5, 0.5, -2}, false},
		{"encloses the cube", cubePlanes, box{-10, -10, -10, 10, 10, 10}, true},
		{"point at the origin", cubePlanes, box{0, 0, 0, 0, 0, 0}, true},
		{"point outside", cubePlanes, box{0, 5, 0, 0, 5, 0}, false},
		{"no planes", nil, box{100, 100, 100, 101, 101, 101}, true},

		// One slanted plane, x + y >= 0, with a normal that is not unit
		// length: only the sign of the distance matters.
		{"slanted: behind", []vec.Plane{{X: 2, Y: 2}}, box{-2, -2, 0, -1, -1, 0}, false},
		{"slanted: far corner in front", []vec.Plane{{X: 2, Y: 2}}, box{-2, 0.5, 0, -1, 3, 0}, true},
		{"slanted: far corner behind", []vec.Plane{{X: 2, Y: 2}}, box{-3, 1, 0, -2, 1.5, 0}, false},
		{"slanted: far corner on the plane", []vec.Plane{{X: 2, Y: 2}}, box{-3, 1, 0, -2, 2, 0}, true},

		// Conservative: outside the cube's corner region but not entirely
		// outside any single plane.
		{"two planes, straddles both", []vec.Plane{{X: -1, Y: -1, D: 1}, {X: 1, D: 1}}, box{-1.5, 0, 0, 3, 1, 0}, true},

		{"NaN box", cubePlanes, box{nan, nan, nan, nan, nan, nan}, true},
		// 0*NaN is NaN, so a NaN on one axis reaches every plane's distance
		// and the box passes even where another axis is clearly outside.
		{"NaN on one axis, outside on another", cubePlanes, box{nan, 2, 0, nan, 3, 0}, true},
		// A NaN that the deciding plane does not read changes nothing.
		{"NaN minimum, maximum outside -x", cubePlanes, box{nan, 0, 0, -5, 0, 0}, false},
		{"infinite box", cubePlanes, box{negInf, negInf, negInf, posInf, posInf, posInf}, true},
		{"box at +Inf", cubePlanes, box{posInf, 0, 0, posInf, 0, 0}, false},
		{"NaN plane", []vec.Plane{{X: nan, Y: nan, Z: nan, D: nan}}, box{5, 5, 5, 6, 6, 6}, true},
		{"plane at -Inf", []vec.Plane{{X: 1, D: negInf}}, box{0, 0, 0, 1, 1, 1}, false},
		{"plane at +Inf", []vec.Plane{{X: 1, D: posInf}}, box{-9, 0, 0, -8, 1, 1}, true},
	}

	// Each case alone, then all cases sharing one set of planes in one batch
	// so that neighbours cannot influence each other.
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newAABBs(1)
			setBox(b, 0, tt.box.minX, tt.box.minY, tt.box.minZ, tt.box.maxX, tt.box.maxY, tt.box.maxZ)
			got := cull(tt.planes, b)
			if visible := len(got) == 1; visible != tt.want {
				t.Fatalf("visible = %v, want %v", visible, tt.want)
			}
			if tt.want && got[0] != 0 {
				t.Fatalf("visible index = %d, want 0", got[0])
			}
		})
	}

	b := newAABBs(0)
	var want []uint32
	for _, tt := range tests {
		if len(tt.planes) != len(cubePlanes) {
			continue
		}
		i := b.Len()
		b = appendBox(b, tt.box.minX, tt.box.minY, tt.box.minZ, tt.box.maxX, tt.box.maxY, tt.box.maxZ)
		if tt.want {
			want = append(want, uint32(i))
		}
	}
	if got := cull(cubePlanes, b); !slices.Equal(got, want) {
		t.Fatalf("batch of the cube cases: visible = %v, want %v", got, want)
	}
}

func appendBox(b vec.AABBs, minX, minY, minZ, maxX, maxY, maxZ float32) vec.AABBs {
	b.MinX, b.MinY, b.MinZ = append(b.MinX, minX), append(b.MinY, minY), append(b.MinZ, minZ)
	b.MaxX, b.MaxY, b.MaxZ = append(b.MaxX, maxX), append(b.MaxY, maxY), append(b.MaxZ, maxZ)
	return b
}

// TestCullAABBsMatchesReference compares the kernel with the reference on
// random boxes at every batch length and several plane counts, including
// the five planes of a frustum with no far plane.
func TestCullAABBsMatchesReference(t *testing.T) {
	r := newRand(1)
	for _, planeCount := range []int{0, 1, 5, 6, 9} {
		for _, n := range batchLengths {
			planes := make([]vec.Plane, planeCount)
			for i := range planes {
				// Planes a few units from the origin facing roughly inwards,
				// so that a good share of the boxes fall on each side.
				planes[i] = vec.Plane{X: randFloat(r, 1), Y: randFloat(r, 1), Z: randFloat(r, 1), D: 2 + r.Float32()*4}
			}
			b := randAABBs(r, n, 8)
			got, want := cull(planes, b), refCull(planes, b)
			if !slices.Equal(got, want) {
				t.Fatalf("%d planes, %d boxes: visible = %v, want %v", planeCount, n, got, want)
			}
			if planeCount == 5 && n == 100 && (len(want) < 10 || len(want) > 90) {
				t.Fatalf("test data is one-sided: %d of %d boxes visible", len(want), n)
			}
		}
	}
}

// TestCullAABBsOutput covers the output contract: ascending indices, a
// visible slice longer than the batch, and untouched elements past the
// batch.
func TestCullAABBsOutput(t *testing.T) {
	b := newAABBs(5)
	for i := range 5 {
		x := float32(i) * 3 // boxes at x = 0, 3, 6, 9, 12
		setBox(b, i, x-0.5, -0.5, -0.5, x+0.5, 0.5, 0.5)
	}
	planes := []vec.Plane{{X: 1, D: -2}, {X: -1, D: 10}} // 2 <= x <= 10

	visible := []uint32{77, 77, 77, 77, 77, 99, 99}
	n := vec.CullAABBsScalar(visible, planes, b)
	if got, want := visible[:n], []uint32{1, 2, 3}; !slices.Equal(got, want) {
		t.Fatalf("visible = %v, want %v", got, want)
	}
	if visible[5] != 99 || visible[6] != 99 {
		t.Fatalf("elements past the batch were written: %v", visible)
	}

	// Empty batch, with and without planes and output room.
	if n := vec.CullAABBsScalar(nil, planes, vec.AABBs{}); n != 0 {
		t.Fatalf("empty batch: count = %d", n)
	}
	if n := vec.CullAABBsScalar(visible, nil, newAABBs(0)); n != 0 {
		t.Fatalf("empty batch: count = %d", n)
	}
}

func TestCullAABBsPreconditions(t *testing.T) {
	mustPanic(t, "CullAABBs", func() {
		vec.CullAABBsScalar(make([]uint32, 3), cubePlanes, newAABBs(4))
	})
	for field := range 5 {
		b := newAABBs(4)
		short := make([]float32, 3)
		switch field {
		case 0:
			b.MinY = short
		case 1:
			b.MinZ = short
		case 2:
			b.MaxX = short
		case 3:
			b.MaxY = short
		case 4:
			b.MaxZ = short
		}
		mustPanic(t, "CullAABBs", func() {
			vec.CullAABBsScalar(make([]uint32, 4), cubePlanes, b)
		})
	}
	// A longer slice is as wrong as a shorter one.
	b := newAABBs(4)
	b.MaxZ = make([]float32, 5)
	mustPanic(t, "CullAABBs", func() {
		vec.CullAABBsScalar(make([]uint32, 8), cubePlanes, b)
	})
}
