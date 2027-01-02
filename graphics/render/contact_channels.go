package render

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

// Only lights with restricted channels need their own blocker depth.
// Unrestricted lights reuse the camera prepass, and identical filters
// share one texture and draw.
type contactTargets struct {
	depth, bound [2]gfx.TextureID
	group        gfx.BindGroupID
}

func (s *contactTargets) release(r *Renderer) {
	r.Defer(s.group.Resource())
	for _, d := range s.depth {
		r.Defer(d.Resource())
	}
	*s = contactTargets{}
}

func (s *contactTargets) draw(r *Renderer, ctx *gfx.PassContext) (gfx.BindGroupID, error) {
	t := r.cur
	masks := [2]uint8{uint8(r.frame.LightExtra[1]), uint8(r.frame.LightExtra[2])}
	if r.frame.SunDir[3] == 0 {
		masks[0] = 0
	}
	if r.frame.MoonDir[3] == 0 {
		masks[1] = 0
	}
	if masks == [2]uint8{} {
		return t.decalGroup, nil
	}
	ids := [2]gfx.TextureID{t.depth, t.depth}
	for i, mask := range masks {
		if mask == 0 {
			continue
		}
		if i == 1 && masks[0] == mask {
			ids[1] = ids[0]
			continue
		}
		if s.depth[i] == 0 {
			d, err := r.dev.CreateTexture(&gfx.TextureDesc{Label: "contacts.blockers", Width: t.bw, Height: t.bh, Format: gfx.DepthFormatDefault, Usage: gfx.TextureRenderTarget | gfx.TextureSampled, Tag: gfx.MemRenderTarget})
			if err != nil {
				return 0, err
			}
			s.depth[i] = d
		}
		ids[i] = s.depth[i]
		if err := r.drawFilteredDepth(ctx, ids[i], "contacts.blockers", func(in *gfx.Instance) bool {
			return mask|unshared(in.Channels) != 255
		}); err != nil {
			return 0, err
		}
	}
	if s.bound != ids {
		b := decalPassBindings{DecalDepth: ids[0], ReceiverDepth: ids[1]}
		group, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "contacts.blockers", Layout: r.lay.decalPass, Entries: b.entries()})
		if err != nil {
			return 0, err
		}
		r.Defer(s.group.Resource())
		s.group, s.bound = group, ids
	}
	return s.group, nil
}
