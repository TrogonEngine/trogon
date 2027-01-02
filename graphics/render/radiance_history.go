package render

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

// Keep unexposed reconstruction history separate from graded real frames.
// Midpoint generation and HUD compositing always see the latter.
type radianceHistory struct {
	input   gfx.TextureID
	result  [2]gfx.TextureID
	develop [2]gfx.BindGroupID
	sources [2]postPassBindings
}

func (h *radianceHistory) release(r *Renderer) {
	for _, g := range h.develop {
		r.Defer(g.Resource())
	}
	for _, tex := range h.result {
		r.Defer(tex.Resource())
	}
	r.Defer(h.input.Resource())
}

func (h *radianceHistory) grade(r *Renderer, ctx *gfx.PassContext, t *viewTargets, lens bool) error {
	i := t.taa.write
	b := r.postBindings(t, r.shared.white)
	b.Hdr = h.result[i]
	k := r.scenePostKey(4, hdrFormat)
	if lens {
		k.Features |= tonemapLens
		if t.lens.exposure != 0 {
			b.AutoExposure = t.lens.exposure
		}
		if t.look.ready {
			k = lookKey(k)
		}
	}
	pipe, err := r.cache.Get(r.fogLightKey(k))
	if err != nil {
		return err
	}
	if h.sources[i] != b {
		group, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "taa.develop", Layout: r.lay.postPass, Entries: b.entries()})
		if err != nil {
			return err
		}
		r.Defer(h.develop[i].Resource())
		h.develop[i], h.sources[i] = group, b
	}
	dst := t.taa.frames[i].color
	c := ctx.Cmds
	c.BeginPass(gfx.RenderPassDesc{Label: "taa.develop", Width: t.nativeW, Height: t.nativeH, Color: gfx.ColorAttachment{Target: t.gradeInto(dst), Load: gfx.LoadClear}})
	c.SetPipeline(pipe)
	c.SetBindGroup(0, ctx.FrameGroup)
	c.SetBindGroup(1, h.develop[i])
	t.bindSamples(c)
	c.Draw(3, 1, 0, 0)
	c.EndPass()
	return r.drawStyle(ctx, t, dst)
}
