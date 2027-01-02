package scene3d

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func riggedPrimitive(t *testing.T, mode Primitive, indices []uint32) *Object {
	t.Helper()
	g, err := NewPrimitive(mode, []Vec3{{0, 1, 0}, {1, 0, 0}, {-1, 0, .2}}, nil, indices)
	if err != nil {
		t.Fatal(err)
	}
	g.morphs = []gfx.MorphTarget{{Vertices: []uint32{0, 1, 2}, Position: [][3]float32{{.25, 0, 0}, {0, 1, 0}, {0, 0, -.5}}}}
	g.influences = []gfx.Influence{
		{Joints: [4]uint16{1}, Weights: [4]float32{1}},
		{Joints: [4]uint16{0, 1}, Weights: [4]float32{.25, .75}},
		{Joints: [4]uint16{1, 0}, Weights: [4]float32{.125, .875}},
	}
	obj := Mesh(g, Paint(0xffffff))
	obj.Weights = []float32{-.75}
	obj.skin = &skin{mesh: Group("root"), joints: []*Object{Group("a"), Group("b")}, inverse: []Mat4{mgl32.Ident4(), mgl32.Translate3D(.1, 0, .3)}}
	obj.skin.joints[0].Position = Vec3{.2, 1, -.5}
	obj.skin.joints[0].Scale = Vec3{-2, .5, .8}
	obj.skin.joints[1].Rotation = mgl32.QuatRotate(.73, Vec3{0, 1, 0})
	return obj
}

// Reconstruct both endpoints from the actual upload. The second endpoint
// has its own blend and must not inherit the first endpoint's transform.
func TestPrimitiveSkinUploads(t *testing.T) {
	for _, mode := range []Primitive{PointList, LineList, LineStrip, LineLoop} {
		t.Run(mode.String(), func(t *testing.T) {
			obj := riggedPrimitive(t, mode, []uint32{2, 0, 1, 0})
			g := obj.Geometry
			expected, _, width := obj.posed().drawBuffers()
			base, _, _ := g.drawBuffers()
			skin, packed := g.uploadSkin(false), g.uploadSkin(true)
			targets, _ := g.uploadTargets()
			if len(packed)*width != len(expected) || len(skin) != len(packed) || len(base) != len(expected) {
				t.Fatal("inconsistent corner counts")
			}
			palette := make([]Mat4, 2)
			obj.skin.fill(palette)
			for i, f := range packed {
				check := func(corner, shift int, xyz []float32, delta Vec3, weights [4]float32) {
					t.Helper()
					p := Vec3(xyz).Add(delta.Mul(obj.Weights[0])).Vec4(1)
					var actual Vec3
					for k, w := range weights {
						id := (f.Joints[k] >> shift) & 127
						if id != skin[corner].Joints[k] || w != skin[corner].Weights[k] {
							t.Fatalf("corner %d influence %d", corner, k)
						}
						actual = actual.Add(palette[id].Mul4x1(p).Vec3().Mul(w))
					}
					want := Vec3(expected[corner*width : corner*width+3])
					if actual.Sub(want).Len() > 1e-5 {
						t.Fatalf("corner %d at %v, want %v", corner, actual, want)
					}
				}
				v := base[i*width:]
				check(i, 0, v[:3], targets[0].Position[i], f.Weights)
				if mode == PointList {
					if f != skin[i] || len(targets[0].Normal) > 0 {
						t.Fatal("point encoded as line")
					}
					continue
				}
				if f.Joints[0]>>14 != uint16(1+2*(i&1)) {
					t.Fatal("wrong side", i)
				}
				check(i^1, 7, v[3:6], targets[0].Normal[i], [4]float32(v[8:12]))
			}
		})
	}
}

func TestPrimitiveSkinChunkBoundary(t *testing.T) {
	indices := make([]uint32, primitivesPerUpload+1)
	for i := range indices {
		indices[i] = uint32(i % 3)
	}
	obj := riggedPrimitive(t, LineLoop, indices)
	s := New().Scene()
	s.Add(obj)
	var draws, lines int
	s.renderItems(func(d drawItem, pose *Geometry) {
		g := d.geometry
		if pose != nil || !g.pairedSkin() || len(g.morphs) != 1 || g.primitive != LineStrip {
			t.Fatal("lost GPU skin or morph at split")
		}
		if draws == 1 {
			a, b := g.endpoints(0)
			if a != indices[len(indices)-1] || b != indices[0] || g.Lines() != 1 {
				t.Fatal("loop did not close across upload boundary")
			}
			if got := g.uploadSkin(false); got[0] != obj.Geometry.influences[a] || got[1] != obj.Geometry.influences[b] {
				t.Fatal("wrong seam influences")
			}
		}
		draws++
		lines += g.Lines()
	})
	if draws != 2 || lines != len(indices) || len(s.poses) != 0 {
		t.Fatal(draws, lines, len(s.poses))
	}
}
