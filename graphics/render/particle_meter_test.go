package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"os"
	"testing"
)

func TestVulkanParticleOverdraw(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	s := newStage(t, 96, 96, Config{NoBackgroundPrewarm: true, DisableRayTracing: true, AntiAliasing: AAOff, MeasureParticleOverdraw: true})
	p := s.p
	p.GPUEmitters = []gfx.GPUEmitter{{Count: 6, Seed: 19, Burst: true, Lifetime: 60, Origin: mgl32.Vec3{0, 0, -4}, Color: mgl32.Vec4{1, 1, 1, .5}, Start: mgl32.Vec2{.9, .9}, End: mgl32.Vec2{.9, .9}}}
	read := func() ParticleOverdraw {
		t.Helper()
		p.Frame++
		s.draw()
		v, err := s.r.ReadParticleOverdraw(0)
		if err != nil || len(v.Counts) != 96*96 {
			t.Fatal(err, v.Width, v.Height)
		}
		t.Logf("fragments %d pixels %d peak %d", v.Fragments, v.Covered, v.Peak)
		return v
	}
	full := read()
	stats, err := s.r.ReadEffectStats(0)
	if err != nil || len(stats) != 1 {
		t.Fatal(err, stats)
	}
	t.Log("projected", stats[0].PixelArea)
	if full.Peak != 6 || full.Fragments != uint64(6*full.Covered) || full.Fragments >= uint64(stats[0].PixelArea) || full.Saturated != 0 {
		t.Fatal("missing mask")
	}
	p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Transform: mgl32.Translate3D(-1, 0, -2).Mul4(mgl32.Scale3D(1, 1, .1)), Color: mgl32.Vec4{1, 1, 1, 1}}}
	half := read()
	if half.Peak != 6 || abs32(float32(half.Fragments)/float32(full.Fragments)-.5) > .02 || half.Counts[48*96+44] != 0 || half.Counts[48*96+52] != 6 {
		t.Fatal("depth not applied")
	}
	p.GPUEmitters[0].Color[3] = 0
	if read().Fragments != 0 {
		t.Fatal("zero opacity included")
	}
}
