package render

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"uuid"
)

func TestMorphAttributePixels(t *testing.T) {
	s := newStage(t, 64, 64, Config{AntiAliasing: AAOff})
	white := mgl32.Vec4{1, 1, 1, 1}
	m := twoSquares(s, white, white)
	// Move both squares up, reverse the selected texels on both UV sets,
	// and offset the skin equally down. A sparse negative weight then
	// brings only the left square's color back into range.
	m.Morphs = make([]gfx.MorphTarget, 2)
	m.MorphAttributes = make([]gfx.MorphAttributes, 2)
	for i := range 8 {
		m.Skin = append(m.Skin, gfx.Influence{Weights: [4]float32{1}})
		mt, a := &m.Morphs[0], &m.MorphAttributes[0]
		mt.Vertices = append(mt.Vertices, uint32(i))
		mt.Position = append(mt.Position, [3]float32{0, 2, 0})
		a.UV[0] = append(a.UV[0], [2]float32{.5, 0})
		a.UV[1] = append(a.UV[1], [2]float32{-.5, 0})
		a.Color = append(a.Color, [4]float32{.25, .25, 0, -1})
		if i < 4 {
			m.Morphs[1].Vertices = append(m.Morphs[1].Vertices, uint32(i))
			m.MorphAttributes[1].Color = append(m.MorphAttributes[1].Color, [4]float32{.75, .75, 0, -1})
		}
	}
	pal, joints := s.p.AddPalette(1)
	joints[0] = mgl32.Translate3D(0, -2, 0)
	id := uuid.New()
	in := gfx.Instance{Entity: id, Mesh: s.mesh(m), Color: white, Transform: mgl32.Translate3D(0, 0, -4), Palette: pal, Morphs: s.p.AddMorphs([]float32{1, -1})}
	tex := uvTexture(t, s, 255, 255)
	for _, c := range []struct {
		uv   gfx.TextureSet
		want mgl32.Vec3
	}{{0, mgl32.Vec3{.05, .4, .1}}, {gfx.TexBaseColor, mgl32.Vec3{.4, .05, .1}}} {
		mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{Label: "attribute morph", Features: []string{"UNLIT"}, Alpha: gfx.AlphaMask,
			Params:   gfx.MaterialParams{BaseColor: white, Roughness: 1, AlphaCutoff: .5},
			Textures: gfx.MaterialTextures{BaseColor: tex, UV1: c.uv}})
		if err != nil {
			t.Fatal(err)
		}
		in.Material = mat
		s.p.Instances = []gfx.Instance{in}
		img := s.draw()
		wantPixel(t, "blended UV/color", img, 16, 32, c.want)
		wantPixel(t, "cutout", img, 48, 32, mgl32.Vec3{})
		ids, err := s.r.ReadIDs(s.p)
		if err != nil {
			t.Fatal(err)
		}
		if ids.At(16, 32) != id || ids.At(48, 32) != (uuid.UUID{}) {
			t.Fatal("picking ignored morphed alpha")
		}
	}
}

func TestMorphAttributeLayout(t *testing.T) {
	m := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangentUV1Color,
		Morphs:          []gfx.MorphTarget{{Vertices: []uint32{1, 31, 33}, Position: [][3]float32{{}, {}, {2, 0, 0}}, Normal: [][3]float32{{}, {}, {0, 1, 0}}, Tangent: [][3]float32{{}, {}, {0, 0, 3}}}},
		MorphAttributes: []gfx.MorphAttributes{{UV: [2][][2]float32{{{}, {}, {.125, -1.25}}, nil}}}}
	targets, words, err := packMorphs(m, 36)
	if err != nil {
		t.Fatal(err)
	}
	target := targets[0]
	if target.stride != 11 || target.reach < 2 || target.address&attributeAddress == 0 {
		t.Fatal(target)
	}
	record := make([]byte, gpuMorphActiveSize)
	updateRecord16(record, -.5, 0, 0, target.address)
	var tangent mgl32.Vec3
	var v rtVertex
	if got := v.morphSurface(32, words, record, &tangent); got != v {
		t.Fatalf("sparse gap moved: %v", got)
	}
	got := v.morphSurface(33, words, record, &tangent)
	if got.pos[0] != -1 || got.normal[1] != -1 || tangent[2] != -1.5 {
		t.Fatal(got, tangent)
	}
	_, offset := attributeOffset(words, target.address, 33)
	if math.Float32frombits(words[offset+10]) != -1.25 {
		t.Fatal("UV wrapped or clamped")
	}
	bad := func() {
		t.Helper()
		if _, _, err := packMorphs(m, 36); err == nil {
			t.Fatal("invalid morph accepted")
		}
	}
	a := &m.MorphAttributes[0]
	a.UV[0][0][0] = float32(math.Inf(1))
	bad()
	a.UV[0] = nil
	a.Color = make([][4]float32, 2)
	bad()
	a.Color = append(a.Color, [4]float32{float32(math.NaN())})
	bad()
	a.Color[2] = [4]float32{}
	m.Format = gfx.MeshPosNormalUVTangent
	bad()
	m.MorphAttributes = append(m.MorphAttributes, gfx.MorphAttributes{})
	bad()
}

func TestMorphAttributeMotion(t *testing.T) {
	s := newStage(t, 64, 64, Config{AntiAliasing: AATemporal, NoBackgroundPrewarm: true})
	p := s.p
	white := mgl32.Vec4{1, 1, 1, 1}
	tex := uvTexture(t, s, 255, 0)
	mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{Label: "moving mask", Alpha: gfx.AlphaMask,
		Params:   gfx.MaterialParams{BaseColor: white, Roughness: 1, AlphaCutoff: .5},
		Textures: gfx.MaterialTextures{BaseColor: tex, UV1: gfx.TexBaseColor}})
	if err != nil {
		t.Fatal(err)
	}
	p.Views[0].Lens.MotionBlur = 1
	pal, joints := p.AddPalette(1)
	joints[0] = mgl32.Ident4()
	for _, skinned := range []bool{false, true} {
		m := twoSquares(s, white, white)
		mt := gfx.MorphTarget{}
		a := gfx.MorphAttributes{}
		for i := range 8 {
			mt.Vertices = append(mt.Vertices, uint32(i))
			mt.Position = append(mt.Position, [3]float32{.25, 0, 0})
			// UV0 samples a transparent texel, UV1 an opaque one.
			a.UV[0] = append(a.UV[0], [2]float32{.5, 0})
			a.UV[1] = append(a.UV[1], [2]float32{-.5, 0})
			var c [4]float32
			if i >= 4 {
				c[3] = -1
			}
			a.Color = append(a.Color, c)
			if skinned {
				m.Skin = append(m.Skin, gfx.Influence{Weights: [4]float32{1}})
			}
		}
		m.Morphs = []gfx.MorphTarget{mt}
		m.MorphAttributes = []gfx.MorphAttributes{a}
		in := gfx.Instance{Mesh: s.mesh(m), Material: mat, MotionID: 1, Transform: mgl32.Translate3D(0, 0, -4), Color: white}
		if skinned {
			in.Palette = pal
		}
		p.Instances = []gfx.Instance{in}
		if err := s.r.PrewarmBuiltins(); err != nil {
			t.Fatal(err)
		}
		// Avoid a pipeline retry between the reference frame and the
		// velocity readback. Retrying would advance the motion history.
		material, _ := s.r.material(mat)
		for _, k := range []gfx.PipelineKey{motionKey(), material.depthKey(false), material.lit, s.r.sceneKey(material.lit, true)} {
			k.VertexLayout = 1
			shaped := s.r.morphKey(k, skinned)
			if skinned {
				k = s.r.skinKey(k)
			}
			if err := s.r.cache.Prewarm(k, shaped); err != nil {
				t.Fatal(err)
			}
		}
		p.Frame++
		s.draw()
		p.Frame++
		p.Instances[0].Morphs = p.AddMorphs([]float32{1})
		img := s.draw()
		velocity := make([]byte, 64*64*8)
		if err := s.r.dev.ReadTextureRegion(s.r.views[0].taa.velocity, 64, 64, velocity); err != nil {
			t.Fatal(err)
		}
		x := func(col int) uint16 { return binary.LittleEndian.Uint16(velocity[(32*64+col)*8:]) }
		// The opaque square moved right two pixels, -1/16 in stable NDC.
		if x(18) < 0xabff || x(18) > 0xac01 || x(50) != 0 {
			t.Logf("texel %v velocity %x motion active %d", img.At(18, 32), velocity[(32*64+18)*8:][:8], s.r.frame.MotionActive)
			t.Fatalf("skinned %v: expected velocity on left square only, got %04x %04x", skinned, x(18), x(50))
		}
	}
}
