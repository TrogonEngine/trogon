package render

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestLeafVeins(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	const n = 128
	s := newStage(t, n, n, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	p := s.p
	p.Views[0].Proj = gfx.PerspectiveReverseZ(1, 1, .1)
	p.Environment = gfx.Environment{NoBloom: true, NoAO: true, Intensity: .0001}
	white := mgl32.Vec4{1, 1, 1, 1}
	mesh := &gfx.MeshData{Label: "broadleaf", Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 1, 2, 0, 2, 3}}
	for _, q := range [4]mgl32.Vec2{{0, 0}, {1, 0}, {1, 1}, {0, 1}} {
		mesh.Vertices = append(mesh.Vertices, 2*q[0]-1, 2*q[1]-1, 0, 0, 0, 1, q[0], q[1], 1, 0, 0, 1)
	}
	mask := &gfx.TextureData{Width: 64, Height: 64, Format: gfx.FormatRGBA8Unorm}
	for w := 64; w >= 4; w /= 2 {
		mip := make([]byte, w*w*4)
		for i := range w * w {
			vein := byte(0)
			if i%w >= 3*w/8 && i%w < 5*w/8 {
				vein = 200
			}
			copy(mip[i*4:], []byte{255, 32, vein, 255})
		}
		mask.Mips = append(mask.Mips, mip)
	}
	tex, err := s.r.UploadTexture(mask)
	if err != nil {
		t.Fatal(err)
	}
	defer s.r.DestroyTexture(tex)
	desc := gfx.MaterialDesc{DoubleSided: true, Params: gfx.MaterialParams{BaseColor: white, LeafTransmission: mgl32.Vec3{.2, .8, .1}, Roughness: 1}, Textures: gfx.MaterialTextures{Occlusion: tex}}
	mat, err := s.r.CreateMaterial(&desc)
	if err != nil {
		t.Fatal(err)
	}
	orig := gfx.Instance{Mesh: s.mesh(mesh), Material: mat, Transform: mgl32.Ident4(), Color: white}
	bake, err := BakeImpostor([]ImpostorPart{{Material: desc, Mesh: mesh, Textures: ImpostorTextures{Occlusion: mask}}}, ImpostorConfig{Views: 5, Size: 64, Directional: true})
	if err != nil {
		t.Fatal(err)
	}
	imp, err := s.r.CreateImpostor(bake)
	if err != nil {
		t.Fatal(err)
	}
	defer s.r.DestroyImpostor(imp)
	lod := gfx.Instance{Mesh: imp.Mesh, Material: imp.Material, Color: white, Transform: mgl32.Ident4()}
	for _, d := range []float32{3, 6, 12} {
		s.look(mgl32.Vec3{0, 0, d}, mgl32.Vec3{})
		measure := func(obj gfx.Instance, angle float64) float32 {
			p.Instances = []gfx.Instance{obj}
			p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{float32(math.Sin(angle)), 0, float32(math.Cos(angle))}, Color: white.Vec3()}
			p.Frame++
			s.finish()
			pixels := s.hdr()
			mid := n*n/2 + n/2
			thin, vein := pixels[mid+int(.58*float32(n/2)*p.Views[0].Proj[0]/d)], pixels[mid]
			if thin[1] < .05 || thin[1] < 1.6*thin[0] || vein[1] > .6*thin[1] {
				t.Errorf("lost vein or pigment at %vm: %v/%v", d, thin, vein)
			}
			return vein[1] / thin[1]
		}
		a, b := measure(orig, 0), measure(lod, 0)
		c, e := measure(orig, .9), measure(lod, .9)
		t.Logf("%vm green vein / lamina normal %.4f vs %.4f oblique %.4f vs %.4f", d, a, b, c, e)
		if mgl32.Abs(a-b) > .09 || mgl32.Abs(c-e) > .09 || c >= a*.85 || e >= b*.85 {
			t.Error("lost angular response")
		}
	}
}
