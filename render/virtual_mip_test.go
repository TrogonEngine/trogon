package render

import (
	"image"
	"image/color"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/virtualtexture"
)

func TestVirtualRoad(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	s := newStage(t, 128, 128, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	if err := s.r.RegisterVirtualTextures(); err != nil {
		t.Fatal(err)
	}
	cache, err := virtualtexture.New(virtualtexture.Config{Tile: 16, Pages: 8, Side: 10, Read: func(p virtualtexture.Page, dst *image.NRGBA) error {
		colors := [4]color.NRGBA{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}}
		for i := 0; i < len(dst.Pix); i += 4 {
			c := colors[p.Mip]
			dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = c.R, c.G, c.B, c.A
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	b, err := cache.Bind(s.r)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	st, err := cache.UpdatePyramid([]image.Rectangle{image.Rect(0, 0, 128, 128)}, 0, 100)
	if err != nil || st.Resident != 85 {
		t.Fatal(st, err)
	}
	if err = b.Sync(); err != nil {
		t.Fatal(err)
	}
	m := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 1, 2, 0, 2, 3}}
	for _, q := range [][2]float32{{0, 0}, {0, 1}, {1, 1}, {1, 0}} {
		m.Vertices = append(m.Vertices, 4*q[0]-2, 0, 20*q[1]-21, 0, 1, 0, q[0], q[1], 1, 0, 0, 1)
	}
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(m), Material: b.Material(), Transform: mgl32.Ident4(), Color: mgl32.Vec4{1, 1, 1, 1}}}
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 1, 0}, mgl32.Vec3{0, 1, -1}, mgl32.Vec3{0, 1, 0})
	s.p.Views[0].Proj = gfx.PerspectiveReverseZ(1, 1, .1)
	img := s.draw()
	near, mid, far := img.NRGBAAt(64, 122), img.NRGBAAt(64, 80), img.NRGBAAt(64, 71)
	blend := img.NRGBAAt(64, 84)
	t.Logf("near %v transition %v middle %v far %v", near, blend, mid, far)
	if blend.R < 50 || blend.G < 50 || blend.B > 30 {
		t.Error("expected a trilinear transition between resident tiles")
	}
	if !(near.R > 100 && near.G < 30 && mid.G > 100 && mid.R < 30 && far.B > 100 && far.R < 30) {
		t.Error("road failed to select mips across one surface")
	}
}
