package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"math"
	"os"
	"testing"
)

func TestVulkanParticleShadowLayers(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	s := newStage(t, 96, 96, Config{NoBackgroundPrewarm: true, DisableRayTracing: true, AntiAliasing: AAOff})
	p := s.p
	p.Environment.Intensity = .001
	p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.QuadMesh()), Transform: mgl32.Translate3D(0, 0, -4).Mul4(mgl32.HomogRotate3DX(math.Pi / 2)), Color: mgl32.Vec4{1, 1, 1, 1}}}
	p.Looks = []gfx.ParticleLook{{ShadowOpacity: 1}, {ShadowOpacity: 1, Blend: gfx.ParticleAdditive}}
	card := gfx.Billboard{Position: mgl32.Vec3{2, 0, -2}, HalfSize: mgl32.Vec2{.7, .7}, Color: mgl32.Vec4{.1, .1, .1, .5}, Look: 1}
	emitter := gfx.GPUEmitter{Count: 1, Lifetime: 60, Burst: true, Origin: mgl32.Vec3{2.6, 0, -1.4}, Start: card.HalfSize, End: card.HalfSize, Color: card.Color, Look: 1}
	for _, sun := range []bool{true, false} {
		read := func(scale float32) int {
			t.Helper()
			p.Sun = gfx.DirectionalLight{}
			p.Lights = nil
			white := mgl32.Vec3{1, 1, 1}
			if sun {
				p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{-1, 0, -1}, Color: white.Mul(scale)}
			} else {
				p.Lights = []gfx.Light{{Position: mgl32.Vec3{4, 0, 0}, Range: 14, Intensity: 32 * scale, Color: white}}
			}
			p.Frame++
			return int(s.draw().NRGBAAt(48, 48).R)
		}
		p.Billboards = nil
		p.GPUEmitters = nil
		full, quarter := read(1), read(.25)
		p.Billboards = []gfx.Billboard{card}
		p.GPUEmitters = []gfx.GPUEmitter{emitter}
		smoke := read(1)
		p.Billboards[0].Look = 2
		p.GPUEmitters[0].Look = 2
		sparks := read(1)
		t.Logf("sun %t full %d quarter %d smoke %d sparks %d", sun, full, quarter, smoke, sparks)
		if full-quarter < 20 || abs32(float32(smoke-quarter)) > 5 || abs32(float32(sparks-full)) > 2 {
			t.Fatal("wrong transmittance")
		}
	}
}
