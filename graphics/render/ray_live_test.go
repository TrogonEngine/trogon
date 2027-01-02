package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// A traced mirror shows a screen behind the camera. It follows the pixels
// that a program writes and the picture of another camera, in the same frame.
func TestRayLiveTextures(t *testing.T) {
	rayLiveTextures(t, func() *stage { return causticStage(t, 96, 96, Config{}) })
}

func rayLiveTextures(t *testing.T, open func() *stage) {
	white, black := mgl32.Vec4{1, 1, 1, 1}, mgl32.Vec4{0, 0, 0, 1}
	red, green := mgl32.Vec3{1, 0, 0}, mgl32.Vec3{0, 1, 0}
	mirror := func() *stage {
		s := open()
		s.p.Sun = gfx.DirectionalLight{}
		s.p.Views[0].View = mgl32.Ident4()
		s.p.Views[0].Proj = gfx.PerspectiveReverseZ(.85, 1, .1)
		s.put(shapes.CubeMesh(), gfx.MaterialParams{BaseColor: white, Metallic: 1, Roughness: .04}, mgl32.Vec3{0, 0, -4}, mgl32.Vec3{3, 3, .1})
		return s
	}
	glow := func(s *stage, c mgl32.Vec3, picture gfx.TextureID) gfx.MaterialID {
		id, err := s.r.CreateMaterial(&gfx.MaterialDesc{DoubleSided: true, Params: gfx.MaterialParams{BaseColor: black, Roughness: 1, Emissive: c}, Textures: gfx.MaterialTextures{Emissive: picture}})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	screen := func(s *stage, picture gfx.TextureID) {
		quad := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 2, 1, 0, 3, 2}}
		for _, q := range [][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
			quad.Vertices = append(quad.Vertices, 3*q[0], 3*q[1], 2, 0, 0, -1, (q[0]+1)*.5, (1-q[1])*.5, 1, 0, 0, 1)
		}
		s.p.Instances = append(s.p.Instances, gfx.Instance{Mesh: s.mesh(quad), Material: glow(s, mgl32.Vec3{1, 1, 1}, picture), Color: white, Transform: mgl32.Ident4()})
	}
	check := func(s *stage, what string, want mgl32.Vec3) {
		t.Helper()
		s.p.Frame++
		s.finish()
		if c := s.hdr()[48*96+48]; c.Dot(want) < .3 || c.Dot(mgl32.Vec3{1, 1, 1}.Sub(want)) > .05 {
			t.Errorf("%s, hardware rays %v: the mirror shows %v, want %v", what, s.r.HardwareRayQueriesActive(), c, want)
		}
	}

	s := mirror()
	film, err := s.r.CreateDynamicTexture("film", 16, 16)
	if err != nil {
		t.Fatal(err)
	}
	screen(s, film)
	for _, c := range []mgl32.Vec3{red, green, red} {
		pix := make([]byte, 0, 16*16*4)
		for range 16 * 16 {
			pix = append(pix, byte(255*c[0]), byte(255*c[1]), 0, 255)
		}
		if err := s.r.WriteDynamicTexture(film, pix); err != nil {
			t.Fatal(err)
		}
		check(s, "written picture", c)
	}

	s = mirror()
	camera, err := s.r.CreateViewTexture("camera", 64, 64)
	if err != nil {
		t.Fatal(err)
	}
	screen(s, camera)
	wall := len(s.p.Instances)
	s.p.Instances = append(s.p.Instances, gfx.Instance{Mesh: s.mesh(shapes.CubeMesh()), Color: white, Transform: mgl32.Translate3D(100, 0, -4).Mul4(mgl32.Scale3D(5, 5, .1))})
	s.p.Views = append(s.p.Views, gfx.View{Target: gfx.TargetTexture, Texture: camera, View: mgl32.Translate3D(-100, 0, 0), Proj: gfx.PerspectiveReverseZ(.85, 1, .1)})
	paints := map[mgl32.Vec3]gfx.MaterialID{red: glow(s, red, 0), green: glow(s, green, 0)}
	for _, c := range []mgl32.Vec3{red, green, red} {
		s.p.Instances[wall].Material = paints[c]
		check(s, "camera picture", c)
	}
}
