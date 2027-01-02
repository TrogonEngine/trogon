package render

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

// ParticleOverdraw counts sprite fragments at internal resolution.
// The half-float target can sum 2,048 unit contributions exactly. Pixels
// at that limit report a lower bound and increment Saturated.
type ParticleOverdraw struct {
	Width, Height            uint32
	Counts                   []uint16
	Fragments                uint64
	Covered, Peak, Saturated uint32
}

type particleMeterPass struct{ r *Renderer }

func (particleMeterPass) Name() string     { return "particle overdraw" }
func (particleMeterPass) OwnTargets() bool { return true }

func meterKey(k gfx.PipelineKey) gfx.PipelineKey {
	if k.Shader == packedShader {
		k.Features |= 4
	} else {
		k.Features = 2
	}
	k.SampleCount, k.Blend, k.ShadingRate = 0, gfx.BlendAdditive, false
	k.Depth = gfx.ReverseZDepth(false)
	return k
}

func (p particleMeterPass) Encode(ctx *gfx.PassContext) error {
	r := p.r
	t, c := r.cur, ctx.Cmds
	if t.particleMeter == 0 {
		target, err := r.dev.CreateTexture(&gfx.TextureDesc{Label: "particles.measured", Width: t.bw, Height: t.bh, Format: hdrFormat, Usage: gfx.TextureRenderTarget | gfx.TextureCopySrc, Tag: gfx.MemRenderTarget})
		if err != nil {
			return err
		}
		t.particleMeter = target
	}
	c.BeginPass(gfx.RenderPassDesc{Label: "particle overdraw", Width: t.w, Height: t.h, Color: gfx.ColorAttachment{Target: t.particleMeter, Load: gfx.LoadClear}, HasDepth: true, Depth: gfx.DepthAttachment{Target: t.depth, Load: gfx.LoadKeep}})
	defer c.EndPass()
	c.SetBindGroup(0, ctx.FrameGroup)
	c.SetBindGroup(1, r.blendedGroup(t, t.litGroup))
	c.SetBindGroup(3, r.looks.sceneGroup(t))
	for _, run := range r.quadRuns {
		if run.view != ctx.ViewIndex {
			continue
		}
		run.key = meterKey(run.key)
		if err := r.drawQuads(ctx, &run, len(r.order)+int(run.first), run.size); err != nil {
			return err
		}
	}
	// The unmerged streams still contain each visible sprite exactly once.
	// Replaying these also includes children and excludes indexed solids.
	b := &t.effects
	for block, owner := range b.owners {
		e := &ctx.Packet.GPUEmitters[owner]
		if block >= b.primary {
			child := impactEmitter(e)
			e = &child
		}
		if e.Mesh != 0 {
			continue
		}
		look := lookOf(ctx.Packet, &gfx.Billboard{Look: e.Look})
		if look.Blend == gfx.ParticleUnseen {
			continue
		}
		pipe, ok, failed := r.ready(meterKey(r.lookKey(&look)))
		if failed {
			return errBuiltinFailed
		}
		if !ok {
			r.stats.SkippedDraws++
			continue
		}
		c.SetPipeline(pipe)
		c.SetBindGroup(2, r.looks.texture(r, &look))
		c.SetVertexBuffer(0, b.output, uint64(block)*effectBlock)
		c.DrawIndirect(b.args, uint64(block)*32)
	}
	return nil
}

// ReadParticleOverdraw synchronizes only on explicit inspection. Enable
// Config.MeasureParticleOverdraw before rendering the view.
func (r *Renderer) ReadParticleOverdraw(view int) (ParticleOverdraw, error) {
	var s ParticleOverdraw
	if r.closed {
		return s, gfx.ErrClosed
	}
	if view < 0 || view >= len(r.views) {
		return s, gfx.ErrInvalidHandle
	}
	t := &r.views[view]
	if t.particleMeter == 0 {
		return s, gfx.ErrUnsupported
	}
	raw := make([]byte, int(t.w)*int(t.h)*8)
	if err := r.dev.ReadTextureRegion(t.particleMeter, t.w, t.h, raw); err != nil {
		return s, err
	}
	s.Width, s.Height = t.w, t.h
	s.Counts = make([]uint16, len(raw)/8)
	for i := range s.Counts {
		n := uint32(halfValue(raw[i*8:]))
		if n == 0 {
			continue
		}
		s.Counts[i] = uint16(n)
		s.Covered++
		s.Peak = max(n, s.Peak)
		s.Fragments += uint64(n)
		if n >= 2048 {
			s.Saturated++
		}
	}
	return s, nil
}
