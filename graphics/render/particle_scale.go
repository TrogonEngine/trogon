package render

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

const particleResolveShader = "trogon.particle.resolve"

type spriteTarget struct {
	color gfx.TextureID
	group gfx.BindGroupID
}

func (t *spriteTarget) release(r *Renderer) {
	r.Defer(t.group.Resource())
	r.Defer(t.color.Resource())
	*t = spriteTarget{}
}

func (t *spriteTarget) prepare(r *Renderer, div uint32) error {
	v := r.cur
	if t.color == 0 {
		id, err := r.dev.CreateTexture(&gfx.TextureDesc{Label: "particles.low", Width: (v.bw + div - 1) / div, Height: (v.bh + div - 1) / div, Format: hdrFormat, Usage: gfx.TextureRenderTarget | gfx.TextureSampled, Tag: gfx.MemRenderTarget})
		if err != nil {
			return err
		}
		t.color = id
	}
	if t.group == 0 {
		inputs := airFilterPassBindings{RawAir: t.color, RawDepth: v.depth, PriorAir: v.softDist, PriorDepth: v.depth}
		id, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "particles.resolve", Layout: r.lay.airFilterPass, Entries: inputs.entries()})
		if err != nil {
			return err
		}
		t.group = id
	}
	return nil
}

func reducedKeys(key gfx.PipelineKey, scale gfx.ParticleResolution) (gfx.PipelineKey, gfx.PipelineKey) {
	key.Depth = gfx.DepthState{}
	key.Blend = gfx.BlendPremultiplied
	key.Features |= 16
	resolve := fullscreenKey(particleResolveShader, 0, hdrFormat)
	resolve.Blend = gfx.BlendPremultiplied
	if scale == gfx.ParticleQuarter {
		key.Features |= 32
		resolve.Features = 1
	}
	return key, resolve
}

// A batch is one consecutive span of the sorted sprite stream. Never
// reorder transparent draws to gather matching resolutions.
type spriteBatch struct {
	r       *Renderer
	ctx     *gfx.PassContext
	open    bool
	scale   gfx.ParticleResolution
	target  *spriteTarget
	resolve gfx.PipelineID
}

func (b *spriteBatch) begin(key gfx.PipelineKey, scale gfx.ParticleResolution) (gfx.PipelineKey, error) {
	r, ctx := b.r, b.ctx
	var pipe gfx.PipelineID
	if (scale == gfx.ParticleHalf || scale == gfx.ParticleQuarter) && r.cur.softOK && !r.msaa() && r.frame.OpticalBlend == 0 {
		low, resolve := reducedKeys(key, scale)
		var ok, failed bool
		pipe, ok, failed = r.ready(resolve)
		if failed {
			return key, errBuiltinFailed
		}
		if ok {
			key = low
		} else {
			scale = gfx.ParticleFull
		}
	} else {
		scale = gfx.ParticleFull
	}
	if b.open && b.scale == scale {
		return key, nil
	}
	b.end()
	c := ctx.Cmds
	b.scale = scale
	if scale == gfx.ParticleFull {
		c.BeginPass(r.viewPass(ctx))
		ctx.ColorLoad, ctx.DepthLoad = gfx.LoadKeep, gfx.LoadKeep
	} else {
		div := uint32(1) << scale
		t := &r.cur.sprites[scale-1]
		if err := t.prepare(r, div); err != nil {
			return key, err
		}
		b.resolve, b.target = pipe, t
		c.BeginPass(gfx.RenderPassDesc{Label: "reduced particles", Width: (ctx.Width + div - 1) / div, Height: (ctx.Height + div - 1) / div, Color: gfx.ColorAttachment{Target: t.color, Load: gfx.LoadClear}})
	}
	c.SetBindGroup(0, ctx.FrameGroup)
	c.SetBindGroup(1, r.blendedGroup(r.cur, r.cur.litGroup))
	c.SetBindGroup(3, r.looks.sceneGroup(r.cur))
	b.open = true
	return key, nil
}

func (b *spriteBatch) end() {
	if !b.open {
		return
	}
	b.open = false
	ctx := b.ctx
	c := ctx.Cmds
	c.EndPass()
	if b.scale == gfx.ParticleFull {
		return
	}
	c.BeginPass(gfx.RenderPassDesc{Label: "depth aware particle resolve", Width: ctx.Width, Height: ctx.Height, Color: gfx.ColorAttachment{Target: ctx.Color, Load: ctx.ColorLoad, Clear: ctx.ClearColor}})
	c.SetPipeline(b.resolve)
	c.SetBindGroup(0, ctx.FrameGroup)
	c.SetBindGroup(1, b.target.group)
	c.Draw(3, 1, 0, 0)
	c.EndPass()
	ctx.ColorLoad = gfx.LoadKeep
}
