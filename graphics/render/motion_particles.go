package render

import (
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

const particleMotionShader = "trogon.particle_motion"

func particleMotionKey() gfx.PipelineKey { return motionKeyOf(particleMotionShader) }

// motionKeyOf is the motion pipeline of a particle shader's program.
func motionKeyOf(program string) gfx.PipelineKey {
	k := fullscreenKey(program, 1, hdrFormat)
	k.Depth = gfx.ReverseZDepth(false)
	return k
}

func (r *Renderer) particleMotionProgram(disc string) *gfx.ShaderProgram {
	p := r.particleProgram(particleMotionShader, disc)
	p.Features = []string{"PARTICLE_MOTION", "WEIGHTED_MOTION", "EFFECT_GUIDE"}
	v := &p.VertexLayouts[0][0]
	v.Stride = motionStride
	v.Attributes = append(v.Attributes,
		gfx.VertexAttribute{Format: gfx.VertexFloat32x3, Offset: 100, Location: 10},
		gfx.VertexAttribute{Format: gfx.VertexFloat32x2, Offset: 112, Location: 11},
		gfx.VertexAttribute{Format: gfx.VertexFloat32x3, Offset: 120, Location: 12},
		gfx.VertexAttribute{Format: gfx.VertexFloat32x3, Offset: 132, Location: 13},
		gfx.VertexAttribute{Format: gfx.VertexFloat32x2, Offset: 144, Location: 14})
	return p
}

type particleMotionRun struct {
	before       int // index of the following mesh batch, or -1 in an unsplit stream
	shader       string
	group        gfx.BindGroupID
	first, count uint32
}
type particleHistory struct {
	last, next map[uint64]gfx.Billboard
	runs       []particleMotionRun
	effects    []particleMotionRun
	records    []particleMotionRun
	layers     [maxTemporalLayers][]particleMotionRun
}

func (h *particleHistory) finish(ok bool) {
	if ok {
		h.last, h.next = h.next, h.last
	} else {
		clear(h.last)
	}
	clear(h.next)
	h.runs = h.runs[:0]
	h.effects = h.effects[:0]
}

// Keep billboard identities independent of instance slots and per-eye
// sorting. A recycled or ambiguous ID cannot supply a prior surface.
func (s *motionStream) addParticles(r *Renderer, p *gfx.FramePacket) {
	h := &s.particles
	for i := range p.Billboards {
		q := &p.Billboards[i]
		if q.MotionID == 0 {
			continue
		}
		look := lookOf(p, q)
		if look.Blend == gfx.ParticleUnseen {
			continue
		}
		if h.next == nil {
			h.next = make(map[uint64]gfx.Billboard)
		}
		if _, duplicate := h.next[q.MotionID]; duplicate {
			h.next[q.MotionID] = gfx.Billboard{}
			continue
		}
		h.next[q.MotionID] = *q
	}
	// Mixed ordered draws need to map per-eye sorted quads back into
	// the shared packet-order motion upload.
	h.records = h.records[:0]
	if len(s.blended) > 0 && len(h.next) > 0 {
		h.records = slices.Grow(h.records, len(p.Billboards))[:len(p.Billboards)]
		clear(h.records)
	}
	for i := range p.Billboards {
		q := &p.Billboards[i]
		look := lookOf(p, q)
		// With effect guides an upscaler gets the motion of added light there.
		surface := q.MotionID != 0 && (look.Blend != gfx.ParticleAdditive || !r.adapter.EffectGuides)
		if !surface && !r.adapter.EffectGuides || look.Blend == gfx.ParticleUnseen {
			continue
		}
		old := h.last[q.MotionID]
		group := r.looks.texture(r, &look)
		shader := particleMotionShader
		if p, ok := r.particles[look.Shader]; ok {
			shader = p.motion
		}
		base := len(s.data)
		rec := particleMotionRun{before: -1, shader: shader, group: group, first: uint32(base / motionStride), count: 1}
		if r.adapter.EffectGuides {
			h.effects = appendParticleRun(h.effects, rec)
		}
		if surface {
			h.runs = appendParticleRun(h.runs, rec)
			if len(h.records) > 0 {
				h.records[i] = rec
			}
		}
		s.data = append(s.data, make([]byte, motionStride)...)
		out := s.data[base:]
		putBillboard(out, q, look.Params, r.looks.slot(q.Look), 0)
		putFloats(out[100:], old.Position[:])
		putFloats(out[112:], old.HalfSize[:])
		putFloats(out[120:], old.Right[:])
		putFloats(out[132:], old.Up[:])
		if old.GaussianDepth > 0 {
			putF32(out[144:], old.GaussianDepth)
		} else {
			putF32(out[144:], old.Spin)
		}
		if h.next[q.MotionID].MotionID != 0 && old.MotionID != 0 && old.Emitter == q.Emitter && old.Seconds <= q.Seconds && (old.GaussianDepth > 0) == (q.GaussianDepth > 0) {
			putF32(out[148:], 1)
		}
	}
}

// A packet-order motion run may cross several colour capture boundaries.
// Only combine consecutive records within the same ordered layer.
func (h *particleHistory) appendLayer(layer int, rec particleMotionRun) {
	h.layers[layer] = appendParticleRun(h.layers[layer], rec)
}

func appendParticleRun(runs []particleMotionRun, rec particleMotionRun) []particleMotionRun {
	if n := len(runs); n > 0 {
		last := &runs[n-1]
		if last.before == rec.before && last.shader == rec.shader && last.group == rec.group && last.first+last.count == rec.first {
			last.count++
			return runs
		}
	}
	return append(runs, rec)
}
