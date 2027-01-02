package render

import (
	"image"
	"image/color"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/resources/virtualtexture"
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

// Check visibility and colour together. A virtual material cannot use its
// alpha threshold to store the atlas tile size.
func TestVirtualMaskedGraph(t *testing.T) {
	s := newStage(t, 48, 48, Config{AntiAliasing: AAOff, VirtualTextures: true, NoBackgroundPrewarm: true})
	pixels := make([]byte, 32*32*4)
	for i := range 1024 {
		pixels[i*4] = 255
		pixels[i*4+3] = 100
		if i%32 >= 16 {
			pixels[i*4+3] = 200
		}
	}
	c, err := virtualtexture.FromTexture(&gfx.TextureData{Width: 32, Height: 32, Format: gfx.FormatRGBA8UnormSRGB, Mips: [][]byte{pixels}}, 16, 2)
	if err != nil {
		t.Fatal(err)
	}
	white := mgl32.Vec4{1, 1, 1, 1}
	d := defaultMaterialDesc()
	d.Params.BaseColor = white
	d.Params.AlphaCutoff = .65
	d.Alpha = gfx.AlphaMask
	d.Surface = &gfx.SurfaceGraph{Detail: .2}
	d.Params.Emissive = mgl32.Vec3{1, 0, 0}
	b, err := c.BindPBR(s.r, d)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 4, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	mesh := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 1, 2, 0, 2, 3}}
	for _, q := range [][2]float32{{0, 0}, {0, 1}, {1, 1}, {1, 0}} {
		mesh.Vertices = append(mesh.Vertices, q[0], 1, q[1], 0, 1, 0, q[0], q[1], 1, 0, 0, 1)
	}
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(mesh), Transform: mgl32.Translate3D(-2, -1, -2).Mul4(mgl32.Scale3D(4, 1, 4)), Color: white, Material: b.Material()}}
	im := s.draw()
	left, right := im.NRGBAAt(12, 24), im.NRGBAAt(36, 24)
	t.Log("cutout", left, right)
	if int(right.R) < int(left.R)+70 {
		t.Fatal("wrong cutoff or UV")
	}
	if s.r.dev.Caps().Backend.DesktopCompute() {
		s.p.Frame++
		frame, err := s.r.TraceReference(t.Context(), s.p, ReferenceSettings{Centred: true, Samples: 1, Bounces: 1})
		if err != nil {
			t.Fatal(err)
		}
		a, b := frame.Pixels[24*48+12], frame.Pixels[24*48+36]
		t.Log("ray cutout", a.Object, b.Object)
		if a.Object != 0 || b.Object != 1 {
			t.Fatal("ray coverage must follow the pinned root cutout")
		}
	}
}
