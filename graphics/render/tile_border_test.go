package render

import (
	"image"
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/resources/virtualtexture"
)

func virtualPlane(width, offset float32) *gfx.MeshData {
	m := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 1, 2, 0, 2, 3}}
	for _, q := range [][2]float32{{0, 0}, {1, 0}, {1, 1}, {0, 1}} {
		m.Vertices = append(m.Vertices, 6*q[0]-3, 6*q[1]-3, -3, 0, 0, 1, offset+width*q[0], q[1]/8, 1, 0, 0, 1)
	}
	return m
}

func TestVulkanTileBorder(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	s := newStage(t, 128, 128, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	if err := s.r.RegisterVirtualTextures(); err != nil {
		t.Fatal(err)
	}
	cache, err := virtualtexture.New(virtualtexture.Config{Tile: 16, Pages: 8, Side: 2, Read: func(p virtualtexture.Page, dst *image.NRGBA) error {
		for i := 0; i < len(dst.Pix); i += 4 {
			clear(dst.Pix[i : i+4])
			if p.Mip == 0 {
				dst.Pix[i] = 255
			} else {
				dst.Pix[i+2] = 255
			}
			dst.Pix[i+3] = 255
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	cache.SetFiltering(true, 4)
	b, err := cache.Bind(s.r)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	s.p.Views[0].View = mgl32.Ident4()
	s.p.Views[0].Proj = gfx.PerspectiveReverseZ(math.Pi/2, 1, .1)
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(virtualPlane(4, .5-4*64.5/128)), Material: b.Material(), Transform: mgl32.Ident4(), Color: mgl32.Vec4{1, 1, 1, 1}}}
	sample := func(r image.Rectangle, budget int) (int, int) {
		st, err := cache.Update(r, 0, budget)
		if err != nil {
			t.Fatal(err)
		}
		if err = b.Sync(); err != nil {
			t.Fatal(err)
		}
		c := s.draw().NRGBAAt(64, 64)
		t.Log("loaded", st.Loaded, "fading", st.Fading, "colour", c)
		return int(c.R), int(c.B)
	}
	both := image.Rect(48, 0, 80, 16)
	left := image.Rect(48, 0, 64, 16)
	sample(left, 1)
	for range 4 {
		r, b := sample(both, 0)
		if r > 15 || b < 175 {
			t.Fatal("mixed fallback")
		}
	}
	red, blue := sample(both, 1)
	if red > 15 || blue < 175 {
		t.Fatal("mixed fallback")
	}
	for range 4 {
		r, b := sample(both, 0)
		if r <= red || b >= blue {
			t.Fatal("nonmonotonic fade")
		}
		red, blue = r, b
	}
	if red < 175 || blue > 15 {
		t.Fatal("missed detail")
	}
	r, bv := sample(image.Rect(0, 0, 48, 16), 3)
	if r > 15 || bv < 175 {
		t.Fatal("stale slot")
	}
}
