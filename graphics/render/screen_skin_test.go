package render

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Moving the two ends of a horizontal line independently turns it into
// a vertical stroke. Using just the current joint for the normal would
// leave the quad edge-on. Exercise the first and last usable joint IDs.
func TestSkinnedLinePixels(t *testing.T) {
	const w, h = 129, 97
	s := newStage(t, w, h, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	white := mgl32.Vec4{1, 1, 1, 1}
	mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{ScreenSize: -7, DoubleSided: true, NoCastShadows: true, Features: []string{"UNLIT"},
		Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 0, 0, 1}, Roughness: 1}})
	if err != nil {
		t.Fatal(err)
	}
	m := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 1, 2, 0, 2, 3}, SkinLinePairs: true}
	mt := gfx.MorphTarget{}
	for i, a := range []float32{-1, 1, 1, -1} {
		var joint uint16
		if a > 0 {
			joint = 127
		}
		m.Skin = append(m.Skin, gfx.Influence{Joints: [4]uint16{joint}, Weights: [4]float32{1}})
		m.Vertices = append(m.Vertices, a, 0, 0, -a, 0, 0, 0, 0, 1, 0, 0, 0)
		mt.Vertices = append(mt.Vertices, uint32(i))
		mt.Position = append(mt.Position, [3]float32{0, .25 * a, 0})
		mt.Normal = append(mt.Normal, [3]float32{0, -.25 * a, 0})
	}
	m.Morphs = []gfx.MorphTarget{mt}
	mesh := s.mesh(m)
	pal, joints := s.p.AddPalette(128)
	for i := range joints {
		joints[i] = mgl32.Ident4()
	}
	id := uuid.New()
	s.p.Instances = []gfx.Instance{{Mesh: mesh, Material: mat, Entity: id, Palette: pal, Color: white, Transform: mgl32.Translate3D(0, 0, -3)}}
	check := func(vertical bool) {
		t.Helper()
		img := s.draw()
		ids, err := s.r.ReadIDs(s.p)
		if err != nil {
			t.Fatal(err)
		}
		for _, along := range []int{-17, 0, 17} {
			for across := -8; across <= 8; across++ {
				x, y := along, across
				if vertical {
					x, y = y, x
				}
				x += w / 2
				y += h / 2
				pixel := img.NRGBAAt(x, y)
				want := across >= -3 && across <= 3
				if (pixel.R > 120) != want || (ids.At(x, y) == id) != want {
					t.Fatalf("vertical %v, (%d,%d): got pixel %v pick %v, want coverage %v", vertical, x, y, pixel, ids.At(x, y), want)
				}
			}
		}
	}
	check(false)
	joints[0] = mgl32.Translate3D(1, -1, -.6)
	joints[127] = mgl32.Translate3D(-1, 1, .6)
	check(true)
	s.p.Instances[0].Morphs = s.p.AddMorphs([]float32{1})
	check(true)
	s.p.Instances[0].Transform = mgl32.Translate3D(0, 0, -3).Mul4(mgl32.HomogRotate3DZ(math.Pi / 2))
	check(false)
}

func TestPairedLineSkinUpload(t *testing.T) {
	skin := []gfx.Influence{
		{Joints: [4]uint16{127, 1, 94, 0}, Weights: [4]float32{.25, .25, .25, .25}},
		{Joints: [4]uint16{127, 26, 0, 81}, Weights: [4]float32{.5, .125, .25, .125}},
	}
	buf, count, err := skinVertices(make([]byte, 2*meshVertexStride), meshVertexStride, skin, true)
	if err != nil || count != 128 {
		t.Fatal(count, err)
	}
	for i := range skin {
		for j := range 4 {
			at := i*skinStride + meshVertexStride + 4*j
			w := math.Float32frombits(binary.LittleEndian.Uint32(buf[i*skinStride+32+4*j:]))
			if w != skin[i^1].Weights[j] {
				t.Fatalf("partner weight %d/%d: %g", i, j, w)
			}
			x := uint32(math.Float32frombits(binary.LittleEndian.Uint32(buf[at:])))
			if uint16(x&127) != skin[i].Joints[j] || uint16(x>>7&127) != skin[i^1].Joints[j] || j == 0 && x>>14 != uint32(1+2*i) {
				t.Fatalf("joint pair %d/%d: %#x", i, j, x)
			}
		}
	}
	skin[1].Joints[0] = 128
	if _, _, err := skinVertices(make([]byte, 2*meshVertexStride), meshVertexStride, skin, true); err == nil {
		t.Fatal("invalid partner accepted")
	}
}
