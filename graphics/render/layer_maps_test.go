package render

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// A two-texel test pattern with a distinct final mip. Cross a row of
// the underlying texture between the two samples on purpose.
func testLayerAtlas(t *testing.T, r *Renderer, role, mode int) gfx.TextureID {
	t.Helper()
	pix := make([]byte, 32*13*4)
	for i, x := range []int{65538, mode, 383, 385} {
		binary.LittleEndian.PutUint32(pix[4*(22*role+i):], uint32(x))
	}
	if mode&512 != 0 {
		for i, x := range []float32{0, 1, .25, -1, 0, 0} {
			binary.LittleEndian.PutUint32(pix[4*(22*role+16+i):], math.Float32bits(x))
		}
	}
	copy(pix[4*383:], []byte{255, 0, 0, 0, 0, 128, 255, 255, 0, 255, 0, 255})
	id, err := r.UploadTexture(&gfx.TextureData{Width: 32, Height: 13, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{pix}})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestLayerAtlasSelection(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, dev)
	d := gfx.MaterialDesc{Textures: gfx.MaterialTextures{Occlusion: testLayerAtlas(t, r, 1, 0)}, LayerAtlas: &gfx.LayerAtlas{Maps: 0x1ffff, UV1: 1 << 16}}
	id, err := r.CreateMaterial(&d)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range r.mustMaterial(id).keys() {
		if key.Shader == LitShader && key.Features&(litLayerMaps|LitNormalMap|litBasic) != (litLayerMaps|LitNormalMap) {
			t.Fatal("layer shader features", key)
		}
	}
	for _, a := range []gfx.LayerAtlas{{}, {Maps: 1 << 17}, {Maps: 1, UV1: 2}, {Maps: 1, FilmMinimum: -1}} {
		d.LayerAtlas = &a
		if _, err = r.CreateMaterial(&d); err == nil {
			t.Fatalf("invalid atlas accepted %+v", a)
		}
	}
	d.LayerAtlas = &gfx.LayerAtlas{Maps: 1}
	d.Textures.Occlusion = 0
	if _, err = r.CreateMaterial(&d); err == nil {
		t.Fatal("missing atlas accepted")
	}
}

func TestLayerAtlasPixels(t *testing.T) {
	s := newStage(t, 49, 49, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	white := mgl32.Vec3{1, 1, 1}
	s.p.Environment.Sky = weather.Sky{Zenith: white, Horizon: white, Ground: white}
	s.p.Instances = []gfx.Instance{{Transform: mgl32.Translate3D(0, 0, -3), Color: white.Vec4(1)}}
	// Constant UVs make filtering independent of the triangle or the
	// sample position. Vary the UV slope separately to force the last mip.
	for _, tc := range []struct {
		name     string
		mode     int
		u, slope float32
		second   bool
		want     mgl32.Vec3
	}{
		{"linear sRGB", 256, .5, 0, false, mgl32.Vec3{.5, .10793, .5}},
		{"nearest UV1", 16, .57, 0, true, mgl32.Vec3{0, 128.0 / 255, 1}},
		{"rotated", 512 + 16, .25, 0, false, mgl32.Vec3{0, 128.0 / 255, 1}},
		{"repeat", 0, 0, 0, false, mgl32.Vec3{.5, 64.0 / 255, .5}},
		{"clamp", 1, -.25, 0, false, mgl32.Vec3{1, 0, 0}},
		{"mirror", 2, 1.25, 0, false, mgl32.Vec3{0, 128.0 / 255, 1}},
		{"minified", 0, 0, 100, false, mgl32.Vec3{0, 1, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangentUV1Color, Indices: []uint32{0, 1, 2, 0, 2, 3}}
			for _, p := range []mgl32.Vec2{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
				u, v := tc.u+p[0]*tc.slope, float32(.25)
				if tc.second {
					u, v = v, u
				}
				q.Vertices = append(q.Vertices, p[0], p[1], 0, 0, 0, 1, u, .5, 1, 0, 0, 1, v, .5, 1, 1, 1, 1)
			}
			d := gfx.MaterialDesc{Features: []string{"UNLIT"}, Params: gfx.MaterialParams{BaseColor: white.Vec4(1)}, LayerAtlas: &gfx.LayerAtlas{Maps: 1}, Textures: gfx.MaterialTextures{Occlusion: testLayerAtlas(t, s.r, 0, tc.mode)}}
			if tc.second {
				d.LayerAtlas.UV1 = 1
				d.Textures.UV1 = gfx.TexBaseColor
			}
			id, err := s.r.CreateMaterial(&d)
			if err != nil {
				t.Fatal(err)
			}
			s.p.Instances[0].Mesh = s.mesh(q)
			s.p.Instances[0].Material = id
			wantPixel(t, tc.name, s.draw(), 24, 24, tc.want)
		})
	}
	// Tint only the specular response of a smooth dielectric in a white sky.
	s.p.Instances[0].Mesh = s.mesh(shapes.CubeMesh())
	d := gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 0, 0, 1}, Optics: gfx.MaterialOptics{UseDielectricF0: true, DielectricF0: white}}, LayerAtlas: &gfx.LayerAtlas{Maps: 1 << 16}, Textures: gfx.MaterialTextures{Occlusion: testLayerAtlas(t, s.r, 16, 17)}}
	id, err := s.r.CreateMaterial(&d)
	if err != nil {
		t.Fatal(err)
	}
	s.p.Instances[0].Material = id
	wantPixel(t, "specular tint", s.draw(), 24, 24, mgl32.Vec3{1, 0, 0})
}

// The visibility pass must sample the same alpha and UV set as the lit
// pass. An opaque placeholder in the depth pass hides the blue backing.
func TestLayerAtlasCutout(t *testing.T) {
	s := newStage(t, 49, 49, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	white := mgl32.Vec4{1, 1, 1, 1}
	d := gfx.MaterialDesc{
		Features:   []string{"UNLIT"},
		Params:     gfx.MaterialParams{BaseColor: white, AlphaCutoff: .5},
		Alpha:      gfx.AlphaMask,
		LayerAtlas: &gfx.LayerAtlas{Maps: 1, UV1: 1},
		Textures:   gfx.MaterialTextures{Occlusion: testLayerAtlas(t, s.r, 0, 16), UV1: gfx.TexBaseColor},
	}
	id, err := s.r.CreateMaterial(&d)
	if err != nil {
		t.Fatal(err)
	}
	q := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangentUV1Color, Indices: []uint32{0, 1, 2, 0, 2, 3}}
	for _, p := range []mgl32.Vec2{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
		u := (p[0] + 1) / 2
		q.Vertices = append(q.Vertices, p[0], p[1], 0, 0, 0, 1, 1-u, .5, 1, 0, 0, 1, u, .5, 1, 1, 1, 1)
	}
	mesh := s.mesh(q)
	s.p.Instances = []gfx.Instance{
		{Mesh: mesh, Material: id, Transform: mgl32.Translate3D(0, 0, -3), Color: white},
		{Mesh: mesh, Material: s.unlit(mgl32.Vec4{0, 0, 1, 1}), Transform: mgl32.Translate3D(0, 0, -4), Color: white},
	}
	img := s.draw()
	wantPixel(t, "cutout hole", img, 17, 24, mgl32.Vec3{0, 0, 1})
	wantPixel(t, "cutout solid", img, 31, 24, mgl32.Vec3{0, 128.0 / 255, 1})
}
