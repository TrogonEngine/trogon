package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Keep a bounded set of soft light-space depth layers. Reconstruct GPU
// events only when their look requests shadows, including off-screen
// particles, without reading completed camera draws.
func (r *Renderer) fillParticleShadows(p *gfx.FramePacket, f *gpuFrame) {
	f.ParticleShadowCount = [4]uint32{}
	enabled := false
	for i := range p.Looks {
		l := &p.Looks[i]
		if l.ShadowOpacity > 0 && l.Blend != gfx.ParticleAdditive && l.Blend != gfx.ParticleUnseen {
			enabled = true
			break
		}
	}
	if !enabled {
		return
	}
	add := func(q *gfx.Billboard) {
		if q.GaussianDepth > 0 || q.HalfSize[0] <= 0 || q.HalfSize[1] <= 0 || !finite(q.Position[:]...) {
			return
		}
		l := lookOf(p, q)
		alpha := min(1, l.ShadowOpacity) * q.Color[3]
		if !(alpha > 0) || l.Blend == gfx.ParticleAdditive || l.Blend == gfx.ParticleUnseen {
			return
		}
		i := f.ParticleShadowCount[0] * 2
		// The equivalent circular disc has the same area as the ellipse.
		f.ParticleShadows[i] = q.Position.Vec4(1 / max(1e-8, q.HalfSize[0]*q.HalfSize[1]))
		f.ParticleShadows[i+1] = mgl32.Vec4{min(1, alpha)}
		f.ParticleShadowCount[0]++
	}
	const limit = 64
	for i := range p.Billboards {
		add(&p.Billboards[i])
		if f.ParticleShadowCount[0] == limit {
			return
		}
	}
	a := &r.rt.shadowCards
	for i := range p.GPUEmitters {
		e := &p.GPUEmitters[i]
		l := lookOf(p, &gfx.Billboard{Look: e.Look})
		if l.ShadowOpacity <= 0 || l.Blend == gfx.ParticleAdditive || l.Blend == gfx.ParticleUnseen {
			continue
		}
		a.cards, a.tree.lo, a.tree.hi = a.cards[:0], a.tree.lo[:0], a.tree.hi[:0]
		a.emitter(r, p, e, f.CameraPos.Vec3())
		for j := range a.cards {
			add(&a.cards[j])
			if f.ParticleShadowCount[0] == limit {
				return
			}
		}
	}
}
