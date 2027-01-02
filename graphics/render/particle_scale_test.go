package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"os"
	"testing"
)

func TestReducedParticles(t *testing.T) {
	s := newLightStage(t, false)
	s.add(-2, 2, 0, 4, 6)
	p := s.p
	p.Billboards = []gfx.Billboard{{Look: 1, HalfSize: mgl32.Vec2{3, 3}, Color: mgl32.Vec4{1, 0, 0, 1}}}
	p.Looks = make([]gfx.ParticleLook, 1)
	for _, scale := range []gfx.ParticleResolution{gfx.ParticleHalf, gfx.ParticleQuarter} {
		for _, blend := range []gfx.ParticleBlend{gfx.ParticleAlpha, gfx.ParticlePremultiplied, gfx.ParticleAdditive} {
			p.Looks[0] = gfx.ParticleLook{Resolution: scale, Blend: blend}
			if err := s.r.PrewarmParticleLooks(p.Looks...); err != nil {
				t.Fatal(err)
			}
			at := s.draw(t)
			if s.r.views[0].sprites[scale-1].color == 0 {
				t.Fatal("no reduced target")
			}
			left, right := at(31, 32), at(33, 32)
			if left[0] > 30 || right[0] < 110 {
				t.Fatal("depth edge", scale, blend, left, right)
			}
		}
	}
}

func TestReducedGPUEmitters(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	s := newStage(t, 93, 95, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true, DisableRayTracing: true})
	s.p.Looks = []gfx.ParticleLook{{Resolution: gfx.ParticleAdaptive}, {Resolution: gfx.ParticleFull}, {Resolution: gfx.ParticleHalf}}
	s.p.GPUEmitters = []gfx.GPUEmitter{{Count: 64, Seed: 17, Look: 1, Burst: true, Lifetime: 60, Origin: mgl32.Vec3{0, 0, -3}, Color: mgl32.Vec4{1, 0, 0, 1}, Start: mgl32.Vec2{1, 1}, End: mgl32.Vec2{1, 1}}}
	for _, index := range []uint32{1, 2, 3} {
		s.p.GPUEmitters[0].Look = index
		s.p.Frame++
		if err := s.r.PrewarmParticleLooks(s.p.Looks...); err != nil {
			t.Fatal(err)
		}
		image := s.draw()
		if c := image.NRGBAAt(46, 47); c.R < 110 || c.G > 20 {
			t.Fatal(index, c)
		}
	}
	for _, v := range s.r.views[0].sprites {
		if v.color == 0 {
			t.Fatal("missing reduced target")
		}
	}
}
