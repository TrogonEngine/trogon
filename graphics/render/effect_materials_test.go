package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"os"
	"testing"
)

func particlePanels() *gfx.MeshData {
	mesh := &gfx.MeshData{}
	for _, x := range []float32{-1.2, 1.2} {
		base := uint32(len(mesh.Vertices) / 6)
		for _, v := range [4]mgl32.Vec2{{-1, -1}, {1, -1}, {-1, 1}, {1, 1}} {
			mesh.Vertices = append(mesh.Vertices, x+v[0], v[1], 0, 0, 0, 1)
		}
		mesh.Submeshes = append(mesh.Submeshes, gfx.IndexRange{First: uint32(len(mesh.Indices)), Count: 6})
		mesh.Indices = append(mesh.Indices, base+2, base, base+1, base+2, base+1, base+3)
	}
	return mesh
}

func TestVulkanEmitterMaterials(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	for _, optical := range []bool{false, true} {
		s, _ := newParityStage(t, 96, 64, Config{NoBackgroundPrewarm: true, DisableRayTracing: true, AntiAliasing: AAOff, OrderIndependentTransparency: optical})
		opaque := s.unlit(mgl32.Vec4{1, 0, 0, 1})
		blend, err := s.r.CreateMaterial(&gfx.MaterialDesc{Alpha: gfx.AlphaBlend, Features: []string{"UNLIT"}, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 1, 0, .7}, Roughness: 1}})
		if err != nil {
			t.Fatal(err)
		}
		e := gfx.GPUEmitter{Mesh: s.mesh(particlePanels()), Count: 1, Lifetime: 60, Burst: true, Origin: mgl32.Vec3{0, 0, -3}, Color: mgl32.Vec4{1, 1, 1, 1}, Start: mgl32.Vec2{.6, .6}, End: mgl32.Vec2{.6, .6}}
		for i := range 2 {
			e.Submaterials[i], e.Submaterials[1-i] = opaque, blend
			s.p.GPUEmitters = []gfx.GPUEmitter{e}
			s.p.Frame++
			img := s.draw()
			red, green := img.NRGBAAt(34+28*i, 32), img.NRGBAAt(62-28*i, 32)
			t.Log("optical", optical, "panels", red, green)
			if red.R < 120 || red.G > 50 || green.G < 110 || green.R > 50 {
				t.Fatal("incorrect submesh material")
			}
		}
	}
}
