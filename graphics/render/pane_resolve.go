package render

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

// Bounded per-instance depth layers for intersecting mesh sheets. A layer
// stores the front visible surface of one instance, including its opacity.
const paneShader = "trogon.panes"
const maxPaneImages = 6

type paneImages struct {
	colors, depths gfx.TextureID
	group          gfx.BindGroupID
	capacity       uint32
	pending        bool
}

func (s *paneImages) release(r *Renderer) {
	r.Defer(s.group.Resource())
	r.Defer(s.colors.Resource())
	r.Defer(s.depths.Resource())
	*s = paneImages{}
}

func (s *paneImages) ensure(r *Renderer, t *viewTargets, n uint32) error {
	if s.capacity >= n {
		return nil
	}
	s.release(r)
	ready := false
	defer func() {
		if !ready {
			s.release(r)
		}
	}()
	desc := gfx.TextureDesc{Label: "panes.color", Width: t.bw, Height: t.bh, Layers: max(n, 2), Dimension: gfx.TextureDim2DArray, Format: hdrFormat, Usage: gfx.TextureRenderTarget | gfx.TextureSampled, Tag: gfx.MemRenderTarget}
	var err error
	if s.colors, err = r.dev.CreateTexture(&desc); err != nil {
		return err
	}
	desc.Label, desc.Format = "panes.depth", gfx.DepthFormatDefault
	if s.depths, err = r.dev.CreateTexture(&desc); err != nil {
		return err
	}
	b := panePassBindings{PaneColors: s.colors, PaneDepths: s.depths, PaneSolid: t.depth}
	if s.group, err = r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "panes.resolve", Layout: r.lay.panePass, Entries: b.entries()}); err != nil {
		return err
	}
	s.capacity, ready = desc.Layers, true
	return nil
}

func (r *Renderer) selectPanes(t *viewTargets, p *gfx.FramePacket) {
	t.panes.pending = false
	f := &r.frame
	if (f.OpticalBlend == 0 && f.Focus[1] <= 0) || len(p.Billboards)+len(p.GPUEmitters) > 0 || len(r.blended) == 0 || !r.canAccumulate(p) {
		return
	}
	limit := uint32(maxPaneImages)
	if r.cfg.DeepTransparency {
		limit = 12
	}
	limit = min(limit, uint32(r.limits.MaxTextureArrayLayers))
	var n uint32
	for _, b := range r.blended {
		if r.resident.indirect(b) || b.cameraSlot&cameraLODFlag != 0 || b.count > limit-n {
			return
		}
		n += b.count
	}
	if n > 0 && (n > 1 || f.Focus[1] > 0) {
		f.OpticalBlend = n + 1
	}
}

func (r *Renderer) drawPanes(ctx *gfx.PassContext) error {
	t, c := r.cur, ctx.Cmds
	s := &t.panes
	if err := s.ensure(r, t, r.frame.OpticalBlend-1); err != nil {
		return err
	}
	var j uint32
	for _, b := range r.blended {
		mat, msh, valid := r.batchObjects(b)
		if !valid {
			return gfx.ErrInvalidHandle
		}
		k := r.materialShape(msh, mat.lit, b)
		k.Blend, k.Depth, k.SampleCount = gfx.BlendOpaque, gfx.ReverseZDepth(true), 0
		pipe, ready, failed := r.readyFor(r.dispersed(k, mat, b.mirrored), b.mirrored)
		if failed {
			return errBuiltinFailed
		}
		if !ready {
			r.stats.SkippedDraws++
			return nil
		}
		for i := range b.count {
			c.BeginPass(gfx.RenderPassDesc{Label: "panes.capture", Width: t.w, Height: t.h, Color: gfx.ColorAttachment{Target: s.colors, Layer: j, Load: gfx.LoadClear},
				HasDepth: true, Depth: gfx.DepthAttachment{Target: s.depths, Layer: j, Load: gfx.LoadClear, Clear: gfx.DepthClearReverseZ}})
			c.SetPipeline(pipe)
			c.SetBindGroup(0, ctx.FrameGroup)
			c.SetBindGroup(1, r.groupFor(t, mat, t.transparentGroup))
			c.SetBindGroup(2, mat.group)
			one := b
			one.first, one.count = b.first+i, 1
			r.materialRate(c, mat, true)
			r.drawBatch(one, msh, drawDirect)
			r.materialRate(c, mat, false)
			c.EndPass()
			j++
		}
	}
	if r.frame.Focus[1] > 0 {
		// Resolve after the opaque lens pass to avoid blurring twice.
		s.pending = true
		return nil
	}
	return r.resolvePanes(ctx, false)
}

func (r *Renderer) resolvePanes(ctx *gfx.PassContext, afterLens bool) error {
	t, c := r.cur, ctx.Cmds
	k := fullscreenKey(paneShader, 0, hdrFormat)
	k.Blend = gfx.BlendAlpha
	desc := r.colorPass(ctx, "panes.resolve")
	if afterLens {
		desc.Width, desc.Height = t.w, t.h
		desc.Color = gfx.ColorAttachment{Target: t.hdr, Load: gfx.LoadKeep}
	} else {
		k = r.sceneKey(k, false)
	}
	pipe, ok, failed := r.ready(k)
	if failed {
		return errBuiltinFailed
	}
	if !ok {
		return nil
	}
	c.BeginPass(desc)
	c.SetPipeline(pipe)
	c.SetBindGroup(0, ctx.FrameGroup)
	c.SetBindGroup(1, t.panes.group)
	c.Draw(3, 1, 0, 0)
	c.EndPass()
	t.panes.pending = false
	ctx.ColorLoad = gfx.LoadKeep
	return nil
}
