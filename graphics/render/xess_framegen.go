//go:build trogon_framegen && !nullbackend

package render

import (
	"fmt"

	"github.com/trogonengine/gpu/xefg"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// PrepareXeSSFrameGeneration reserves the next DX12 window for Intel XeSS-FG.
// Pass the absolute directory containing the Intel XeSS-FG and XeLL DLLs.
// Call session.Cancel after window creation, even on failure.
func PrepareXeSSFrameGeneration(dir string) (*xefg.Session, error) { return xefg.Prepare(dir) }

type xeGeneration struct {
	transparent         gfx.TextureID
	session             *xefg.Session
	images              [3]gfx.TextureID
	format              gfx.TextureFormat
	width, height, w, h uint32
	steady              steadyOrigin
}

// SetXeSSFrameGeneration tags one DX12 surface view per submitted frame.
// Surround simulation with session.BeginFrame and session.EndSimulation.
// On a failed draw, call session.Abort. A nil session stops tagging.
func (r *Renderer) SetXeSSFrameGeneration(session *xefg.Session) error {
	if err := r.optionAllowed("XeSS Frame Generation"); err != nil {
		return err
	}
	if session != nil {
		if r.Caps().Backend != gfx.BackendDX12 || r.aa != AATemporal || r.fsr() || r.adapter.Upscale != nil || r.adapter.Generate != nil {
			return gfx.ErrUnsupported
		}
		for i, format := range []gfx.TextureFormat{gfx.FormatR32Float, gfx.FormatRG16Float} {
			if _, err := r.cache.Get(fullscreenKey(fidelityShader, uint32(i+1), format)); err != nil {
				return err
			}
		}
	}
	if r.frameGeneration != nil {
		r.frameGeneration.release(r)
		r.frameGeneration = nil
	}
	if session != nil {
		r.frameGeneration = &xeGeneration{session: session}
	}
	r.generationLost = false
	r.invalidate()
	return nil
}

func (x *xeGeneration) release(r *Renderer) {
	r.Defer(x.transparent.Resource())
	x.transparent = 0
	for i, id := range x.images {
		r.Defer(id.Resource())
		x.images[i] = 0
	}
}

func (x *xeGeneration) allocate(r *Renderer, t *viewTargets) error {
	x.release(r)
	x.width, x.height, x.w, x.h, x.format = t.nativeW, t.nativeH, t.w, t.h, t.outFormat
	for i, format := range []gfx.TextureFormat{t.outFormat, gfx.FormatR32Float, gfx.FormatRG16Float} {
		w, h := t.w, t.h
		if i == 0 {
			w, h = t.nativeW, t.nativeH
		}
		id, err := r.dev.CreateTexture(&gfx.TextureDesc{Label: "xefg.input", Width: w, Height: h, Format: format, Usage: gfx.TextureCopySrc | gfx.TextureRenderTarget, Tag: gfx.MemRenderTarget})
		if err != nil {
			x.release(r)
			return err
		}
		x.images[i] = id
	}
	return nil
}

func (x *xeGeneration) encode(r *Renderer, ctx *gfx.PassContext, t *viewTargets, group gfx.BindGroupID, pipe gfx.PipelineID, style gfx.BindGroupID) error {
	if r.aa != AATemporal || !t.taa.encoded || r.adapter.Upscale != nil || r.adapter.Generate != nil || ctx.View.Proj[11] != -1 || ctx.View.Proj[10] != 0 {
		return fmt.Errorf("render: XeSS-FG requires temporal AA with reverse-Z perspective: %w", gfx.ErrUnsupported)
	}
	resized := x.images[0] == 0 || x.width != t.nativeW || x.height != t.nativeH || x.w != t.w || x.h != t.h || x.format != t.outFormat
	if resized {
		if err := x.allocate(r, t); err != nil {
			return err
		}
	}
	dst := &t.taa.frames[t.taa.write]
	if r.showsHUD(t) {
		if x.transparent == 0 {
			id, err := r.dev.CreateTexture(&gfx.TextureDesc{Label: "xefg.empty", Width: 1, Height: 1, Format: gfx.FormatRGBA8Unorm, Usage: gfx.TextureSampled | gfx.TextureCopyDst})
			if err != nil {
				return err
			}
			if err = r.dev.WriteTexture(id, 0, 0, []byte{0, 0, 0, 0}); err != nil {
				r.Defer(id.Resource())
				return err
			}
			x.transparent = id
		}
		// HUD coordinates stay live in the frame uniform. A white default
		// would draw an opaque rectangle into the supposedly HUD-free image.
		b := r.postBindings(t, x.transparent)
		b.Hdr = dst.color
		if r.frame.TemporalWeight == 0 {
			b.Hdr = t.edges.color
		}
		id, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "xefg.hudless", Layout: r.lay.postPass, Entries: b.entries()})
		if err != nil {
			return err
		}
		r.Defer(id.Resource())
		group = id
	}
	r.drawPresent(ctx, t, pipe, style, x.images[0], group)
	d := r.adapterFrame(ctx, t, dst)
	input := dst.input
	if t.taa.layers.count != 0 {
		// The temporal pass reads the motion of opaque surfaces alone.
		if err := r.framePair(t, dst, &t.taa.frames[1-t.taa.write]); err != nil {
			return err
		}
		input = dst.pair
	}
	convert := fidelityProvider{r: r, linear: true}
	for i := 1; i <= 2; i++ {
		if err := convert.draw(ctx.Cmds, d, uint32(i), x.images[i], input); err != nil {
			return err
		}
	}
	proj := ctx.View.Proj
	proj[10], proj[14] = -1.000001, -proj[14]*1.000001
	in := xefg.Inputs{Width: x.width, Height: x.height, RenderWidth: x.w, RenderHeight: x.h}
	view, moved := x.steady.view(ctx.View, d.Reset || resized)
	in.View, in.Projection = view, proj
	in.JitterX = -d.Jitter[0] * float32(x.w) * .5
	in.JitterY = d.Jitter[1] * float32(x.h) * .5
	in.ScaleX, in.ScaleY = float32(x.w), float32(x.h)
	in.ElapsedMS = ctx.Packet.Elapsed * 1000
	if in.ElapsedMS <= 0 {
		in.ElapsedMS = 1000.0 / 60
	}
	if d.Reset || resized || moved {
		in.Reset = 1
	}
	ctx.Cmds.Native(gfx.NativeCompute{Backend: gfx.BackendDX12, Storage: x.images[:], Record: func(_, dev, cmd uintptr, images []uintptr) error {
		in.HUDLess, in.Depth, in.Motion = images[0], images[1], images[2]
		if r.generationLost {
			return nil
		}
		err := x.session.Tag(dev, cmd, in)
		// BeforePresent disables generation for an untagged real frame.
		if err != nil && r.declineGeneration(err) {
			return nil
		}
		return err
	}})
	return nil
}
