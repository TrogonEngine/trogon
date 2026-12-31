package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"testing"
)

func TestParticleCoverage(t *testing.T) {
	var l particleLooks
	v := gfx.View{Proj: mgl32.Ident4(), View: mgl32.Ident4()}
	far := v
	far.View = mgl32.Translate3D(10, 0, 0)
	p := gfx.FramePacket{Views: []gfx.View{v, far}, Looks: []gfx.ParticleLook{{Resolution: gfx.ParticleAdaptive, Lighting: gfx.ParticleAdaptiveLights}, {Resolution: gfx.ParticleFull, Lighting: gfx.ParticleAdaptiveLights}}}
	p.Billboards = []gfx.Billboard{{Look: 1, HalfSize: mgl32.Vec2{1, .75}}}
	p.GPUEmitters = []gfx.GPUEmitter{{Look: 2, Count: 10, Start: mgl32.Vec2{1, 1}}}
	l.coverage(&p)
	if a, b := l.quality(&p, 0, 1), l.quality(&p, 0, 2); a.Resolution != gfx.ParticleFull || a.Lighting != gfx.ParticleDirectional || b.Lighting != gfx.ParticleAmbient || b.Resolution != gfx.ParticleFull {
		t.Fatal(a, b)
	}
	p.GPUEmitters[0].Look = 1
	l.coverage(&p)
	if l.quality(&p, 0, 1).Resolution != gfx.ParticleQuarter || l.quality(&p, 1, 1).Resolution != gfx.ParticleFull || p.Looks[0].Resolution != gfx.ParticleAdaptive {
		t.Fatal(l.cost)
	}
}
