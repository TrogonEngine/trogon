package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// normalWall lights a wall of side 2 that faces +Z and returns a function
// that draws it with a material. Its UV is its place in the world.
func normalWall(t *testing.T, sun mgl32.Vec3) (*stage, func(*gfx.SurfaceGraph, gfx.TextureID) int) {
	s := newStage(t, 32, 32, Config{NoBackgroundPrewarm: true, DisableRayTracing: true, AntiAliasing: AAOff})
	s.p.Sun = gfx.DirectionalLight{Direction: sun.Normalize(), Color: mgl32.Vec3{1, 1, 1}}
	s.p.Environment.Intensity = .0001
	wall := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 1, 2, 0, 2, 3}}
	for _, q := range [][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
		// V runs up, so the bitangent of glTF, against V, points down.
		wall.Vertices = append(wall.Vertices, q[0], q[1], 0, 0, 0, 1, q[0], q[1], 1, 0, 0, -1)
	}
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(wall), Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Translate3D(0, 0, -2)}}
	return s, func(g *gfx.SurfaceGraph, normal gfx.TextureID) int {
		t.Helper()
		mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{Surface: g, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{.5, .5, .5, 1}, Roughness: 1}, Textures: gfx.MaterialTextures{Normal: normal}})
		if err != nil {
			t.Fatal(err)
		}
		s.p.Instances[0].Material = mat
		s.p.Frame++
		return int(s.draw().NRGBAAt(16, 16).R)
	}
}

// A normal map looks the same in a format without Z, with and without a
// quality preset, and through each projection.
func TestTwoChannelNormals(t *testing.T) {
	for _, preset := range []string{"", "Default"} {
		s, look := normalWall(t, mgl32.Vec3{1, 0, -1})
		if preset != "" {
			if err := s.r.SetPreset(preset); err != nil {
				t.Fatal(err)
			}
		}
		upload := func(f gfx.TextureFormat, b []byte) gfx.TextureID {
			id, err := s.r.UploadTexture(&gfx.TextureData{Width: 4, Height: 4, Format: f, Mips: [][]byte{b}})
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		var rgba []byte
		for range 16 {
			rgba = append(rgba, 166, 128, 249, 255)
		}
		full := upload(gfx.FormatRGBA8Unorm, rgba)
		// Blocks of one value: BC4 repeats its ends, EAC has a multiplier of 0.
		maps := map[string]gfx.TextureID{
			"BC5": upload(gfx.FormatBC5RGUnorm, []byte{166, 166, 0, 0, 0, 0, 0, 0, 128, 128, 0, 0, 0, 0, 0, 0}),
			"EAC": upload(gfx.FormatEACRG11Unorm, []byte{166, 0, 0, 0, 0, 0, 0, 0, 128, 0, 0, 0, 0, 0, 0, 0}),
		}
		for name, g := range map[string]*gfx.SurfaceGraph{"no graph": nil, "plain": {}, "stochastic": {Stochastic: true}, "triplanar": {Triplanar: true}, "detail": {Detail: .3}, "triplanar detail": {Triplanar: true, Detail: .3}} {
			want := look(g, full)
			for format, id := range maps {
				if got := look(g, id); want < 50 || got < want-3 || got > want+3 {
					t.Errorf("preset %q, %s: %s gives %d, RGBA8 %d", preset, name, format, got, want)
				}
			}
		}
	}
}

// The same texels at the same places lean the same way through UVs and
// through the projection, on a wall and on a floor.
func TestTriplanarNormalGreen(t *testing.T) {
	s, look := normalWall(t, mgl32.Vec3{0, -1, -1})
	id, err := s.r.UploadTexture(&gfx.TextureData{Width: 1, Height: 1, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{{128, 180, 244, 255}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, side := range []string{"front", "side", "floor"} {
		// V follows +y on walls and +z on floors. Turn the wall and its UVs
		// so that they agree with the projection.
		at := mgl32.Translate3D(0, 0, -2)
		switch side {
		case "side":
			at = at.Mul4(mgl32.HomogRotate3DY(mgl32.DegToRad(90)))
			s.p.Sun.Direction = mgl32.Vec3{-1, -1, 0}.Normalize()
			s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{2, 0, -2}, mgl32.Vec3{0, 0, -2}, mgl32.Vec3{0, 1, 0})
		case "floor":
			at = at.Mul4(mgl32.HomogRotate3DX(mgl32.DegToRad(-90))).Mul4(mgl32.HomogRotate3DZ(mgl32.DegToRad(180)))
			s.p.Sun.Direction = mgl32.Vec3{0, -1, -1}.Normalize()
			s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 2, -2}, mgl32.Vec3{0, 0, -2}, mgl32.Vec3{0, 0, -1})
		}
		s.p.Instances[0].Transform = at
		uv, tri, flat := look(&gfx.SurfaceGraph{}, id), look(&gfx.SurfaceGraph{Triplanar: true}, id), look(&gfx.SurfaceGraph{}, 0)
		if d := tri - uv; uv > flat-20 || d < -3 || d > 3 {
			t.Errorf("%s: UV %d, triplanar %d, flat %d", side, uv, tri, flat)
		}
	}
}
