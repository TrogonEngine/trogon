package render

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

const effectShader = "trogon.effects"

// The previous raw signal must survive the last frame of an effect. Switch
// sides only after a successful submit, together with the colour history.
type effectHistory struct {
	raw     [2]gfx.TextureID
	resolve [2]gfx.BindGroupID
	guide   gfx.TextureID
}

func (e *effectHistory) release(r *Renderer) {
	for _, bg := range e.resolve {
		r.Defer(bg.Resource())
	}
	for _, id := range e.raw {
		r.Defer(id.Resource())
	}
	r.Defer(e.guide.Resource())
}

func (r *Renderer) drawEffectGuides(ctx *gfx.PassContext, t *viewTargets) (bool, error) {
	e, i := &t.taa.effects, t.taa.write
	g := &t.plumes
	runs := r.motion.particles.effects
	for j := range e.raw {
		if err := r.layerSurface(&e.raw[j], "effects.raw", t.bw, t.bh); err != nil {
			return false, err
		}
	}
	if err := r.layerSurface(&e.guide, "effects.resolved", t.bw, t.bh); err != nil {
		return false, err
	}
	if e.resolve[i] == 0 {
		b := temporalPassBindings{TaaScene: e.raw[i], TaaPrevious: e.raw[1-i], TaaDepth: t.depth, TaaMotion: r.shared.white}
		id, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "effects.resolve", Layout: r.lay.temporalPass, Entries: b.entries()})
		if err != nil {
			return false, err
		}
		e.resolve[i] = id
	}
	c := ctx.Cmds
	desc := gfx.RenderPassDesc{Label: "effects.raw", Width: t.w, Height: t.h, Color: gfx.ColorAttachment{Target: e.raw[i], Load: gfx.LoadClear}}
	// Slabs sample the opaque depth. Replay far to near, independently
	// of the particle pass which depth-tests against that same texture.
	if g.slabCount != 0 || len(runs) == 0 {
		var pipe gfx.PipelineID
		if g.slabCount != 0 {
			k := plumeKey()
			k.Features = 1
			var err error
			pipe, err = r.cache.Get(k)
			if err != nil {
				return false, err
			}
		}
		c.BeginPass(desc)
		if g.slabCount != 0 {
			c.SetPipeline(pipe)
			c.SetBindGroup(0, ctx.FrameGroup)
			c.SetBindGroup(1, t.litGroup)
			c.SetBindGroup(2, g.group)
			for slot := g.slabCount - 1; slot >= 0; slot-- {
				c.SetVertexBuffer(0, g.slabs, uint64(slot)*32)
				c.Draw(6, 1, 0, 0)
			}
		}
		c.EndPass()
		desc.Color.Load = gfx.LoadKeep
	}
	if len(runs) > 0 {
		desc.HasDepth = true
		desc.Depth = gfx.DepthAttachment{Target: t.depth, Load: gfx.LoadKeep}
		c.BeginPass(desc)
		for i, run := range runs {
			if i == 0 || run.shader != runs[i-1].shader {
				k := motionKeyOf(run.shader)
				k.Features |= 4
				k.Blend = gfx.BlendPremultiplied
				pipe, err := r.cache.Get(k)
				if err != nil {
					c.EndPass()
					return false, err
				}
				c.SetPipeline(pipe)
				c.SetBindGroup(0, ctx.FrameGroup)
				c.SetBindGroup(1, t.litGroup)
				c.SetBindGroup(3, r.looks.sceneGroup(t))
			}
			c.SetBindGroup(2, run.group)
			c.SetVertexBuffer(0, r.motion.buf, uint64(run.first)*motionStride)
			c.Draw(6, run.count, 0, 0)
		}
		c.EndPass()
	}
	pipe, err := r.cache.Get(fullscreenKey(effectShader, 0, hdrFormat))
	if err != nil {
		return false, err
	}
	drawLayer(ctx, "effects.resolve", e.guide, pipe, e.resolve[i], t.w, t.h)
	return true, nil
}
