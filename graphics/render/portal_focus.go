package render

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

// The virtual camera's axial distance already includes the stretch
// from the eye to the opening. Store it separately from the plane
// depth used for occlusion, reprojection and transparency.
func (l *lensTargets) portalInput(r *Renderer) gfx.TextureID {
	if l.portalOn {
		return l.portalDepth
	}
	return r.shared.white
}

func (r *Renderer) portalFocus(ctx *gfx.PassContext, t *viewTargets) error {
	if len(r.portals.of(ctx.ViewIndex)) == 0 {
		return nil
	}
	l := &t.lens
	if l.portalDepth == 0 {
		var err error
		l.portalDepth, err = r.dev.CreateTexture(&gfx.TextureDesc{Label: "portal.focus", Width: t.bw, Height: t.bh,
			Format: gfx.FormatRG16Float, Usage: gfx.TextureRenderTarget | gfx.TextureSampled | gfx.TextureCopySrc, Tag: gfx.MemRenderTarget})
		if err != nil {
			return err
		}
	}
	key := motionKey()
	key.Shader, key.ColorFormat = portalFocusShader, gfx.FormatRG16Float
	c := ctx.Cmds
	c.BeginPass(gfx.RenderPassDesc{Label: "portal.focus", Width: t.w, Height: t.h,
		Color:    gfx.ColorAttachment{Target: l.portalDepth, Load: gfx.LoadClear},
		HasDepth: true, Depth: gfx.DepthAttachment{Target: t.depth, Load: gfx.LoadKeep}})
	err := r.encodePortals(ctx, key)
	c.EndPass()
	l.portalOn = err == nil
	return err
}
