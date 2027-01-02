package render

import (
	"fmt"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// TemporalDispatch borrows GPU resources for the duration of Encode.
// Scene is pre-HUD display-linear RGB unless SceneLinear is set. HDR and reverse-Z are internal
// resolution, Previous is the last full-resolution temporal result.
// Motion holds previous minus current stable NDC, or zero handle when
// camera reprojection alone suffices. Jitter is current and previous NDC.
type TemporalDispatch struct {
	WorkingSpace                                RGBSpace
	View                                        int
	Frame                                       uint64
	InputWidth, InputHeight, Width, Height      uint32
	HDR, Scene, Depth, Motion, Previous, Output gfx.TextureID
	// Effects holds stable NDC motion (previous minus current), effective
	// coverage and history confidence at input resolution when requested.
	Effects gfx.TextureID
	// Specular holds reflected motion (stable NDC), secondary hit
	// distance in scene units and correspondence validity. Zero handle
	// when the view did not trace glossy rays.
	Specular gfx.TextureID
	// SceneLinear requests ungraded, unexposed RGB through Scene,
	// Previous and Output. Exposure is the camera multiplier applied
	// after reconstruction. AutoExposure, if present, stores EV in R.
	SceneLinear            bool
	Exposure, PreExposure  float32
	AutoExposure           gfx.TextureID
	Jitter                 mgl32.Vec4
	Reprojection           mgl32.Mat4
	Reset                  bool
	OutputFormat           gfx.TextureFormat
	FrameGroup, InputGroup gfx.BindGroupID
}

// TemporalAdapter connects device-specific GPU programs. Upscale writes
// RGBA16F in the requested colour space with sqrt(reverse-Z) in alpha.
// Generate always reads display-linear input and writes
// the midpoint in OutputFormat, sRGB in RGBA8, scRGB in RGBA16F or PQ in
// RGB10A2. Callbacks append complete passes,
// never submit. The application owns provider pipelines and bindings.
type TemporalAdapter struct {
	Name              string
	Backend           gfx.Backend
	VendorID          uint32 // optional PCI vendor filter
	Features          gfx.Features
	EffectGuides      bool
	SpecularGuides    bool
	SceneLinear       bool
	Upscale, Generate func(*gfx.CommandList, TemporalDispatch) error
}

// SetTemporalAdapter installs optional dispatches. A nil adapter restores
// the standard path. A cut is required on every change of history producer.
func (r *Renderer) SetTemporalAdapter(a *TemporalAdapter) error {
	if err := r.optionAllowed("temporal adapter"); err != nil {
		return err
	}
	var next TemporalAdapter
	if a != nil {
		caps := r.Caps()
		physical := caps.DeviceType == gfx.DeviceIntegratedGPU || caps.DeviceType == gfx.DeviceDiscreteGPU
		matches := a.Backend == caps.Backend && (a.VendorID == 0 || a.VendorID == caps.VendorID)
		if a.Name == "" || a.Upscale == nil && (a.Generate == nil || a.SceneLinear) || !physical ||
			!matches || !caps.Features.Has(a.Features) || !r.temporal() || r.fsr() {
			return fmt.Errorf("render: temporal adapter %q requires compatible GPU and temporal AA: %w", a.Name, gfx.ErrUnsupported)
		}
		if r.frameGeneration != nil {
			return fmt.Errorf("render: detach XeSS Frame Generation before temporal adapter %q: %w", a.Name, gfx.ErrUnsupported)
		}
		next = *a
	}
	if r.fidelity != nil {
		if r.last != 0 {
			if err := r.dev.Wait(r.last); err != nil {
				return err
			}
		}
		old := r.fidelity
		r.fidelity = nil
		r.adapter = TemporalAdapter{}
		for i := range r.views {
			r.views[i].taa.release(r)
			r.views[i].edges.release(r)
		}
		if err := old.close(); err != nil {
			return err
		}
	}
	if r.adapter.SceneLinear != next.SceneLinear || r.adapter.SpecularGuides != next.SpecularGuides || r.adapter.EffectGuides != next.EffectGuides {
		for i := range r.views {
			r.views[i].taa.release(r)
		}
	}
	r.adapter = next
	r.generationLost = false
	for i := range r.views {
		h := &r.views[i].taa
		h.last = temporalCamera{}
		h.generatedFrame = 0
	}
	r.invalidate()
	return nil
}

func (r *Renderer) adapterFrame(ctx *gfx.PassContext, t *viewTargets, dst *temporalFrame) TemporalDispatch {
	h := &t.taa
	a := TemporalDispatch{
		WorkingSpace: r.cfg.WorkingSpace,
		View:         ctx.ViewIndex, Frame: h.next.frame,
		InputWidth: t.w, InputHeight: t.h, Width: t.nativeW, Height: t.nativeH,
		HDR: t.hdr, Scene: t.edges.color, Depth: t.depth,
		Effects:  h.effects.guide,
		Previous: h.frames[1-h.write].color, Output: dst.color, OutputFormat: hdrFormat,
		Jitter: r.frame.TemporalJitter, Reprojection: r.frame.TemporalClip,
		Reset: r.frame.TemporalWeight == 0, FrameGroup: t.frameGroup, InputGroup: dst.input,
	}
	if r.fidelity != nil {
		a.Scene = r.fidelity.views[ctx.ViewIndex].images[0]
	}
	if r.adapter.SceneLinear {
		a.SceneLinear = true
		a.Scene = dst.sources.TaaScene
		a.Output, a.Previous = h.linear.result[h.write], h.linear.result[1-h.write]
		a.Exposure, a.PreExposure = r.frame.Env[1], 1
		if r.frame.Lens[3] > .5 && t.lens.measured {
			a.AutoExposure = t.lens.exposure
		}
	}
	if r.frame.MotionActive != 0 {
		a.Motion = h.velocity
	}
	if r.adapter.SpecularGuides && t.rtOn && !t.path.alone && h.reflection.offset != 0 {
		a.Specular = h.reflection.guide
	}
	return a
}

func encodeAdapter(c *gfx.CommandList, fn func(*gfx.CommandList, TemporalDispatch) error, d TemporalDispatch) error {
	// Work on a copy of the slice headers. Failed callbacks must not leave
	// a half-recorded pass or rotate history to an unwritten texture.
	next := *c
	if err := fn(&next, d); err != nil {
		return err
	}
	if len(next.Cmds) <= len(c.Cmds) || next.Cmds[len(next.Cmds)-1].Op != gfx.OpEndPass {
		return fmt.Errorf("render: adapter must encode a complete GPU pass")
	}
	// The borrowed output is a render attachment, never a storage texture.
	for _, cmd := range next.Cmds[len(c.Cmds):] {
		if cmd.Op != gfx.OpBeginPass || int(cmd.Index) < len(c.Passes) || int(cmd.Index) >= len(next.Passes) {
			continue
		}
		pass := next.Passes[cmd.Index]
		if pass.Color.Target != d.Output && pass.Color.Resolve != d.Output {
			continue
		}
		if pass.Width != d.Width || pass.Height != d.Height {
			return fmt.Errorf("render: adapter output must cover %dx%d", d.Width, d.Height)
		}
		*c = next
		return nil
	}
	return fmt.Errorf("render: adapter did not write the requested output")
}

const fidelityShader = "trogon.fsr3"
