package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"slices"
)

// Estimate overdraw in screen areas, without a synchronous GPU readback.
// GPU emitters use their origin and largest half extents. Simulation and
// visibility continue to run at their normal rate.
func (l *particleLooks) coverage(p *gfx.FramePacket) {
	l.cost = l.cost[:0]
	if !slices.ContainsFunc(p.Looks, func(v gfx.ParticleLook) bool {
		return v.Resolution == gfx.ParticleAdaptive || v.Lighting == gfx.ParticleAdaptiveLights
	}) {
		return
	}
	for i := range p.Views {
		v := &p.Views[i]
		matrix := v.Proj.Mul4(v.View)
		start := len(l.cost)
		l.cost = slices.Grow(l.cost, len(p.Looks))[:start+len(p.Looks)]
		clear(l.cost[start:])
		add := func(index uint32, center mgl32.Vec3, half mgl32.Vec2, count uint32) {
			if index == 0 || int(index) > len(p.Looks) {
				return
			}
			pos := matrix.Mul4x1(center.Vec4(1))
			if !(pos[3] > 0) {
				return
			}
			x, y := pos[0]/pos[3], pos[1]/pos[3]
			w, h := abs32(v.Proj[0])*half[0]/pos[3], abs32(v.Proj[5])*half[1]/pos[3]
			w = max(0, min(1, x+w)-max(-1, x-w))
			h = max(0, min(1, y+h)-max(-1, y-h))
			l.cost[start+int(index)-1] += w * h * .25 * float32(count)
		}
		for j := range p.Billboards {
			q := &p.Billboards[j]
			if q.GaussianDepth <= 0 && q.PackedCloud == 0 {
				add(q.Look, q.Position, q.HalfSize, 1)
			}
		}
		for j := range p.GPUEmitters {
			e := &p.GPUEmitters[j]
			if e.Mesh != 0 || e.Ribbon {
				continue
			}
			add(e.Look, e.Origin, mgl32.Vec2{max(e.Start[0], e.End[0]), max(e.Start[1], e.End[1])}, e.Count)
			if h := e.Impact; h.Limit > 0 {
				add(h.Look, e.Origin, mgl32.Vec2{max(h.Start[0], h.End[0]), max(h.Start[1], h.End[1])}, min(e.Count, h.Limit))
			}
		}
	}
}

func (l *particleLooks) quality(p *gfx.FramePacket, view int, index uint32) gfx.ParticleLook {
	look := lookOf(p, &gfx.Billboard{Look: index})
	if len(l.cost) == 0 || index == 0 || int(index) > len(p.Looks) {
		return look
	}
	cost := l.cost[view*len(p.Looks)+int(index)-1]
	if look.Resolution == gfx.ParticleAdaptive {
		look.Resolution = gfx.ParticleFull
		if cost >= 1 {
			look.Resolution = gfx.ParticleHalf
		}
		if cost >= 4 {
			look.Resolution = gfx.ParticleQuarter
		}
	}
	if look.Lighting == gfx.ParticleAdaptiveLights {
		look.Lighting = gfx.ParticleAllLights
		if cost >= .5 {
			look.Lighting = gfx.ParticleDirectional
		}
		if cost >= 2 {
			look.Lighting = gfx.ParticleAmbient
		}
	}
	return look
}
