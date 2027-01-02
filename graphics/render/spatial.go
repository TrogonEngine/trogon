package render

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

// Spatial AA needs the finished scene on both sides of an edge. The
// intermediate holds display-linear colour and perceptual luma, before HUD.
type edgeTargets struct {
	low        gfx.TextureID
	upscale    gfx.BindGroupID
	color      gfx.TextureID
	plain, hud gfx.BindGroupID
}

func (e *edgeTargets) release(r *Renderer) {
	r.Defer(e.upscale.Resource())
	r.Defer(e.low.Resource())
	r.Defer(e.hud.Resource())
	r.Defer(e.plain.Resource())
	r.Defer(e.color.Resource())
	*e = edgeTargets{}
}

func (r *Renderer) edgeInputKey() gfx.PipelineKey {
	return r.edgeInputFor(r.aa)
}

func (r *Renderer) edgeInputFor(aa AntiAliasing) gfx.PipelineKey {
	f := uint32(4) // EDGE_INPUT
	if r.fsr() || r.fidelity != nil || r.adapter.SceneLinear {
		f |= 32 // FSR_INPUT
	}
	if aa == AAFXAA {
		f |= 2 // before a style (camera_style.go)
	}
	return r.scenePostKey(f, hdrFormat)
}

func (r *Renderer) edgeGroup(t *viewTargets) (gfx.BindGroupID, error) {
	e := &t.edges
	if e.color == 0 {
		id, err := r.dev.CreateTexture(&gfx.TextureDesc{Label: "aa.scene", Width: t.nativeBW, Height: t.nativeBH, Format: hdrFormat, Usage: gfx.TextureRenderTarget | gfx.TextureSampled, Tag: gfx.MemRenderTarget})
		if err != nil {
			return 0, err
		}
		e.color = id
	}
	group, prompt := &e.plain, r.shared.white
	if r.showsHUD(t) {
		group, prompt = &e.hud, r.hud.texture
	}
	if *group == 0 {
		b := r.postBindings(t, prompt)
		b.Hdr = e.color
		id, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "aa.resolve", Layout: r.lay.postPass, Entries: b.entries()})
		if err != nil {
			return 0, err
		}
		*group = id
	}
	return *group, nil
}
