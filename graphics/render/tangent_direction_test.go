package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// uprightWall faces +Z with V down the picture. With w 1 the green of a
// normal map points up it, as in glTF, and with w -1 down.
func uprightWall(w float32) *gfx.MeshData {
	m := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 1, 2, 0, 2, 3}}
	for _, q := range [][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
		m.Vertices = append(m.Vertices, q[0], q[1], 0, 0, 0, 1, (1+q[0])/2, (1-q[1])/2, 1, 0, 0, w)
	}
	return m
}

func TestBitangentsUp(t *testing.T) {
	for _, w := range []float32{1, -1} {
		m := uprightWall(w)
		if got := bitangentsUp(m.Vertices, m.Format.Floats(), m.Indices); got != (w > 0) {
			t.Errorf("w %v: up %v", w, got)
		}
		for i := range 4 { // mirrored along U
			m.Vertices[12*i+6] *= -1
			m.Vertices[12*i+8] *= -1
			m.Vertices[12*i+11] *= -1
		}
		if got := bitangentsUp(m.Vertices, m.Format.Floats(), m.Indices); got != (w > 0) {
			t.Errorf("mirrored, w %v: up %v", w, got)
		}
	}
	if bitangentsUp(make([]float32, 36), 12, []uint32{0, 1, 2}) {
		t.Error("a mesh without texture coordinates points up")
	}
}

// From above, one sees a point below the one where the sight passes the
// surface, whatever the direction of the normal map.
func TestReliefFollowsTexture(t *testing.T) {
	const n = 65
	s := causticStage(t, n, n, Config{DisableRayTracing: true})
	upload := func(pix func(y int) [4]byte) gfx.TextureID {
		t.Helper()
		var data []byte
		for y := range 256 {
			p := pix(y)
			data = append(data, p[:]...)
		}
		id, err := s.r.UploadTexture(&gfx.TextureData{Width: 1, Height: 256, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{data}})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	ramp := upload(func(y int) [4]byte { return [4]byte{byte(y), byte(y), byte(y), 255} })
	low := upload(func(int) [4]byte { return [4]byte{0, 255, 255, 255} })
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, 0, -1}, Color: mgl32.Vec3{1, 1, 1}}
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 3, 3}, mgl32.Vec3{}, mgl32.Vec3{0, 1, 0})
	s.p.Views[0].Proj = gfx.PerspectiveReverseZ(.3, 1, .1)
	white := mgl32.Vec4{1, 1, 1, 1}
	look := func(w float32, d gfx.MaterialDesc) float32 {
		t.Helper()
		d.Params.BaseColor, d.Params.Roughness = white, 1
		d.Textures.BaseColor = ramp
		mat, err := s.r.CreateMaterial(&d)
		if err != nil {
			t.Fatal(err)
		}
		s.p.Instances = []gfx.Instance{{Mesh: s.mesh(uprightWall(w)), Material: mat, Color: white, Transform: mgl32.Ident4()}}
		return s.settle(2)[n*n/2][1]
	}
	for name, d := range map[string]gfx.MaterialDesc{
		"relief": {Surface: &gfx.SurfaceGraph{Parallax: .1}, Textures: gfx.MaterialTextures{MetallicRoughness: low}},
		"iris":   {Params: gfx.MaterialParams{Optics: gfx.MaterialOptics{IrisDepth: .3}}},
	} {
		up, down := look(1, d), look(-1, d)
		flat := look(1, gfx.MaterialDesc{})
		t.Logf("%s: %v and %v, flat %v", name, up, down, flat)
		if up < flat*1.05 || up < down*.98 || down < up*.98 {
			t.Errorf("%s: green up gives %v and green down %v; both should be brighter than %v", name, up, down, flat)
		}
	}
}

// A mirror whose normal map leans it back reflects the ceiling, or the
// floor where the mesh turns the green channel around.
func TestRayNormalsFollowTangents(t *testing.T) {
	const n = 65
	s := causticStage(t, n, n, Config{HardwareRayQueries: true})
	lean, err := s.r.UploadTexture(&gfx.TextureData{Width: 1, Height: 1, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{{128, 218, 218, 255}}})
	if err != nil {
		t.Fatal(err)
	}
	white := mgl32.Vec4{1, 1, 1, 1}
	mirror, err := s.r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: white, Metallic: 1, Roughness: .045}, Textures: gfx.MaterialTextures{Normal: lean}})
	if err != nil {
		t.Fatal(err)
	}
	glow := func(c mgl32.Vec3) gfx.MaterialParams {
		p := matte(0)
		p.Emissive = c
		return p
	}
	s.put(shapes.CubeMesh(), glow(mgl32.Vec3{1, 0, 0}), mgl32.Vec3{0, 5, -3}, mgl32.Vec3{4, .1, 4})
	s.put(shapes.CubeMesh(), glow(mgl32.Vec3{0, 0, 1}), mgl32.Vec3{0, -5, -3}, mgl32.Vec3{4, .1, 4})
	s.p.Views[0].Proj = gfx.PerspectiveReverseZ(.3, 1, .1)
	s.p.Views[0].View = mgl32.Ident4()
	for _, w := range []float32{1, -1} {
		for _, side := range []float32{1, -1} { // -1: a mirrored instance
			wall := gfx.Instance{Mesh: s.mesh(uprightWall(w)), Material: mirror, Color: white, Transform: mgl32.Translate3D(0, 0, -4).Mul4(mgl32.Scale3D(side, 1, 1))}
			s.p.Instances = append(s.p.Instances[:2], wall)
			c := s.settle(4)[n*n/2]
			t.Logf("w %v, side %v: %v", w, side, c)
			if up := c[0] > .2 && c[2] < .1; up != (w > 0) || !up && !(c[2] > .2 && c[0] < .1) {
				t.Errorf("w %v, side %v: reflected %v", w, side, c)
			}
		}
	}
}
