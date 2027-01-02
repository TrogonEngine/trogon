package scene3d

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestAttributeMorphGPULayout(t *testing.T) {
	root, err := DecodeGLB(morphAttributesSample(t, func(d *gltf.Document, p *gltf.Primitive) { d.Materials[*p.Material].NormalTexture = nil }))
	if err != nil {
		t.Fatal(err)
	}
	s := New().Scene()
	s.Add(root)
	var g *Geometry
	s.renderItems(func(d drawItem, pose *Geometry) {
		if pose != nil {
			t.Fatal("unexpected CPU fallback")
		}
		g = d.geometry
	})
	if &g.morphs[0].Vertices[0] != &g.morphs[1].Vertices[0] {
		t.Fatal("dense targets must share vertex IDs")
	}
	d := g.deformation(4)
	if d == nil || d.width != 4 || d.height != 3 || d.targets[0] != [2]int32{0, 24} || d.targets[1] != [2]int32{6, 24} {
		t.Fatalf("bad UV/RGBA layout: %+v", d)
	}
	if g.deformation(3) != nil {
		t.Fatal("oversized texture")
	}
	var p []byte
	d.uploadRows(g, make([]byte, 4*16), func(_ int, data []byte) { p = append(p, data...) })
	at := func(i, j int) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(p[16*i+4*j:])) }
	if at(0, 0) != -1 || at(1, 2) != -1 || at(3, 0) != .75 || at(3, 3) != 0 || at(11, 3) != -1 {
		t.Fatal("packed UV/RGBA did not match source")
	}
	g.morphBasis = &tangentMapping{set: 1}
	if g.deformation(4096) != nil {
		t.Fatal("generated tangents require CPU update")
	}
	g.attributes[0].uv[1] = nil
	if g.deformation(4096) == nil {
		t.Fatal("unrelated UV caused CPU fallback")
	}
}

func TestSparseDeformationUploadRows(t *testing.T) {
	// Gaps span several windows and the last row contains padding.
	g := &Geometry{vertices: make([]float32, stride*17), morphs: []gfx.MorphTarget{
		{Vertices: []uint32{0, 16}, Position: [][3]float32{{1, 2, 3}, {4, 5, 6}}},
		{Vertices: []uint32{0}, Normal: [][3]float32{{7, 8, 9}}},
	}}
	d := g.deformation(7)
	if d == nil || d.height != 5 {
		t.Fatal("layout", d)
	}
	scratch := make([]byte, 2*d.width*16)
	for i := range scratch {
		scratch[i] = 0xff
	}
	expected := map[int][3]float32{0: {1, 2, 3}, 16: {4, 5, 6}, 17: {7, 8, 9}}
	next := 0
	d.uploadRows(g, scratch, func(row int, data []byte) {
		if row != next || len(data) != min(2, d.height-row)*d.width*16 || &data[0] != &scratch[0] {
			t.Fatalf("window at row %d with %d bytes", row, len(data))
		}
		next += len(data) / (d.width * 16)
		for i := range len(data) / 16 {
			at := row*d.width + i
			v := expected[at]
			for j, x := range [4]float32{v[0], v[1], v[2], 0} {
				if got := binary.LittleEndian.Uint32(data[16*i+4*j:]); got != math.Float32bits(x) {
					t.Fatalf("texel %d channel %d got %g want %g", at, j, math.Float32frombits(got), x)
				}
			}
		}
	})
	if next != d.height {
		t.Fatal("missing trailing rows")
	}
}

func TestDeformationBounds(t *testing.T) {
	g := Box(1, 2, 3)
	n := len(g.vertices) / stride
	g.influences = make([]gfx.Influence, n)
	g.morphs = []gfx.MorphTarget{{Vertices: []uint32{0, 3, 6}, Position: [][3]float32{{1, 0, -3}, {0, -4, 1}, {3, 0, 2}}}}
	for i := range n {
		w := float32(i%5) / 4
		g.influences[i] = gfx.Influence{Joints: [4]uint16{0, 1}, Weights: [4]float32{w, 1 - w}}
	}
	d := g.deformation(4096)
	if d == nil {
		t.Fatal("missing layout")
	}
	posed := Mesh(g, Paint(0xffffff))
	sk := &skin{mesh: Group("root"), joints: []*Object{Group("a"), Group("b")}, inverse: []Mat4{mgl32.Ident4(), mgl32.Ident4()}}
	sk.joints[0].Position = Vec3{4, -1, 2}
	sk.joints[1].Position = Vec3{-1, 1, 0}
	sk.joints[1].Scale = Vec3{2, .5, -1}
	model := mgl32.HomogRotate3DY(.7).Mul4(mgl32.Scale3D(-1, 2, 1))
	for _, useSkin := range []bool{false, true} {
		var palette []Mat4
		if useSkin {
			posed.skin = sk
			palette = make([]Mat4, 2)
			sk.fill(palette)
		}
		for _, w := range []float32{-1.5, 0, .5, 2, float32(math.NaN())} {
			posed.Weights = []float32{w}
			lo, hi := d.bounds(g, model, posed.Weights, palette)
			actual := posed.posed()
			for _, id := range g.indices {
				p := model.Mul4x1(actual.point(id).Vec4(1))
				for axis := range 3 {
					if !finite(lo[axis]) || !finite(hi[axis]) || p[axis] < lo[axis]-1e-5 || p[axis] > hi[axis]+1e-5 {
						t.Fatalf("skin %v weight %v: %v outside %v to %v", useSkin, w, p, lo, hi)
					}
				}
			}
		}
	}
}

func TestPrimitiveMorphUploads(t *testing.T) {
	for _, mode := range []Primitive{PointList, LineList, LineStrip, LineLoop} {
		g, err := NewPrimitive(mode, []Vec3{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}}, nil, []uint32{2, 0, 1, 0})
		if err != nil {
			t.Fatal(err)
		}
		g.morphs = []gfx.MorphTarget{{Vertices: []uint32{0, 1, 2}, Position: [][3]float32{{.25, 0, 0}, {0, 1, 0}, {0, 0, -.5}}}}
		g.colors = make([][4]float32, 3)
		g.uv1 = make([]Vec2, 3)
		g.attributes = []attributeMorph{{color: [][4]float32{{1, 0, 0, 1}, {0, 1, 0, .5}, {0, 0, 1, 1}}, uv: [2][][2]float32{{{1, 1}, {.5, -1}, {.5, 0}}, {{0, -1}, {.25, 0}, {1, -2}}}}}
		obj := Mesh(g, Paint(0xffffff))
		obj.Weights = []float32{.5}
		s := New().Scene()
		s.Add(obj)
		expected, _, width := obj.posed().drawBuffers()
		var draws int
		s.renderItems(func(d drawItem, cpu *Geometry) {
			draws++
			if cpu != nil {
				t.Fatal("unexpected CPU fallback", mode)
			}
			targets, attr := d.geometry.uploadTargets()
			base, _, _ := d.geometry.drawBuffers()
			if len(targets[0].Vertices)*width != len(base) {
				t.Fatal("corner count", mode)
			}
			for i, id := range targets[0].Vertices {
				v, z := base[i*width:], expected[i*width:]
				if int(id) != i || Vec3(v[:3]).Add(Vec3(targets[0].Position[i]).Mul(.5)) != Vec3(z[:3]) {
					t.Fatal("position", mode, i)
				}
				if mode != PointList && Vec3(v[3:6]).Add(Vec3(targets[0].Normal[i]).Mul(.5)) != Vec3(z[3:6]) {
					t.Fatal("line direction", mode, i)
				}
				for set, offset := range []int{6, 12} {
					if Vec2(v[offset:offset+2]).Add(Vec2(attr[0].uv[set][i]).Mul(.5)) != Vec2(z[offset:offset+2]) {
						t.Fatal("UV", mode, i)
					}
				}
				if Color(attr[0].color[i]).Mul(.5) != Color(z[14:18]) {
					t.Fatal("tint", mode, i)
				}
			}
		})
		if draws != 1 || len(s.poses) != 0 {
			t.Fatal("missing draw or stale CPU pose")
		}
		g.influences = make([]gfx.Influence, 3)
		if !g.expandTargets() {
			t.Fatal("skin should reuse GPU shape data")
		}
		g.influences = nil
		g.indices = make([]uint32, maxDeformTexels/8+4)
		if g.expandTargets() {
			t.Fatal("large expansion needs bounded fallback")
		}
	}
}
