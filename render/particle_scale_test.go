package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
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
