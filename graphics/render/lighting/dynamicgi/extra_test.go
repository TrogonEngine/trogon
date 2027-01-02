package dynamicgi

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// extraSheet is a triangle in the layout with every attribute. All its
// corners have the same UVs and colour.
func extraSheet(uv, uv1 mgl32.Vec2, color mgl32.Vec4) *gfx.MeshData {
	m := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangentUV1Color, Indices: []uint32{0, 1, 2}}
	for _, p := range [3]mgl32.Vec2{{-9, -9}, {9, -9}, {0, 9}} {
		m.Vertices = append(m.Vertices, p[0], p[1], 0, 0, 0, 1, uv[0], uv[1], 1, 0, 0, 1, uv1[0], uv1[1], color[0], color[1], color[2], color[3])
	}
	return m
}

func extraHit(t *testing.T, m *gfx.MeshData, d *gfx.MaterialDesc, maps map[gfx.TextureID]*gfx.TextureData) surfaceHit {
	t.Helper()
	s := sceneForTest(t, 1)
	p := &gfx.FramePacket{Instances: []gfx.Instance{{Mesh: 1, Material: 1, Transform: mgl32.Ident4(), Color: mgl32.Vec4{1, 1, 1, 1}}}}
	src := Sources{Meshes: map[gfx.MeshID]*gfx.MeshData{1: m}, Materials: map[gfx.MaterialID]*gfx.MaterialDesc{1: d}, Textures: maps}
	if _, err := s.Update(p, src, 1); err != nil {
		t.Fatal(err)
	}
	return s.world.closest(mgl32.Vec3{0, 0, 1}, mgl32.Vec3{0, 0, -1}, 0, 10, -1, false)
}

// The vertex colour multiplies the base colour and its alpha.
func TestExtraLayoutColor(t *testing.T) {
	m := extraSheet(mgl32.Vec2{}, mgl32.Vec2{}, mgl32.Vec4{.8, .5, 3, .5})
	d := &gfx.MaterialDesc{Alpha: gfx.AlphaBlend, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{.5, 1, .25, .5}}}
	h := extraHit(t, m, d, nil)
	if h.index < 0 || h.albedo.Sub(mgl32.Vec3{.4, .5, .25}).Len() > 1e-5 || mgl32.Abs(h.alpha-.25) > 1e-5 {
		t.Errorf("albedo %v alpha %v", h.albedo, h.alpha)
	}
}

// Each map samples the UV set that the material names for it.
func TestExtraLayoutSecondUV(t *testing.T) {
	// Red on the left, green on the right.
	image := &gfx.TextureData{Width: 2, Height: 1, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{{255, 0, 0, 255, 0, 255, 0, 255}}}
	m := extraSheet(mgl32.Vec2{.25, .5}, mgl32.Vec2{.75, .5}, mgl32.Vec4{1, 1, 1, 1})
	red, green := mgl32.Vec3{1, 0, 0}, mgl32.Vec3{0, 1, 0}
	for _, c := range []struct {
		uv1            gfx.TextureSet
		base, emission mgl32.Vec3
	}{{0, red, red}, {gfx.TexBaseColor, green, red}, {gfx.TexEmissive, red, green}, {gfx.TexBaseColor | gfx.TexEmissive, green, green}} {
		d := &gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Emissive: mgl32.Vec3{1, 1, 1}}}
		d.Textures.BaseColor, d.Textures.Emissive, d.Textures.UV1 = 1, 1, c.uv1
		if h := extraHit(t, m, d, map[gfx.TextureID]*gfx.TextureData{1: image}); h.albedo != c.base || h.emission != c.emission {
			t.Errorf("second set for %b: base %v emission %v", c.uv1, h.albedo, h.emission)
		}
	}
}

// Leaves flutter by UV.y in every layout that has UVs.
func TestExtraLayoutWindTip(t *testing.T) {
	m := extraSheet(mgl32.Vec2{0, .75}, mgl32.Vec2{}, mgl32.Vec4{1, 1, 1, 1})
	if tip := windTip(m, 2); tip != .75 {
		t.Errorf("tip %v", tip)
	}
}

// Meshes with a second UV set and vertex colours give the GI textures
// their first UV set, as standard meshes do.
func TestExtraLayoutUVs(t *testing.T) {
	m := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangentUV1Color, Indices: []uint32{0, 1, 2}}
	for v := range 3 {
		m.Vertices = append(m.Vertices, float32(v), 0, 0, 0, 0, 1, float32(v)/4, .5, 1, 0, 0, 1, 9, 9, 1, 1, 1, 1)
	}
	var tab textureTable
	off, err := tab.addUVs(m, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	for v := range 3 {
		if u, w := math.Float32frombits(tab[off+uint32(2*v)]), math.Float32frombits(tab[off+uint32(2*v)+1]); u != float32(v)/4 || w != .5 {
			t.Errorf("vertex %d: UV %v %v", v, u, w)
		}
	}
}
