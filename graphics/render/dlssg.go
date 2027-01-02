//go:build trogon_framegen && !nullbackend

package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/gpu/temporalsr"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// PrepareDLSSG registers NGX extension requirements during Vulkan initialization.
func PrepareDLSSG(path string) (func(), error) { return temporalsr.PrepareDLSSG(path) }

// SetDLSSFrameGeneration enables DLSS SR and one generated image per pair.
// Read it through InterpolateView before drawing the HUD.
func (r *Renderer) SetDLSSFrameGeneration(path string) error {
	return r.setNativeScaler(path, "dlssg", "NVIDIA DLSS Frame Generation", gfx.BackendVulkan, 0x10de)
}

type generationLibrary interface {
	Generate(*temporalsr.FrameGeneration) error
	Close() error
}

type dlssGenerator struct{ generationLibrary }

func openDLSSG(path string, instance uintptr) (midpointBridge, error) {
	lib, err := temporalsr.Open(path, "dlssg", instance)
	if err != nil {
		return nil, err
	}
	return dlssGenerator{lib}, nil
}

func (g dlssGenerator) release(v *fidelityView) error {
	if v.genState == 0 {
		return nil
	}
	f := temporalsr.FrameGeneration{State: v.genState}
	err := g.Generate(&f)
	v.genState = f.State
	return err
}

func (v *fidelityView) generation() temporalsr.FrameGeneration {
	f := &v.f
	proj := mgl32.Mat4(v.projection)
	vp := proj.Mul4(v.view)
	clip := mgl32.Ident4()
	if f.Reset == 0 && f.Index > 1 {
		// Each view is relative to its own frame's floating origin.
		o, p := v.origin, v.prevOrigin
		shift := mgl32.Translate3D(float32(o[0]-p[0]), float32(o[1]-p[1]), float32(o[2]-p[2]))
		clip = mgl32.Mat4(v.prev).Mul4(shift).Mul4(vp.Inv())
	}
	v.prev, v.prevOrigin = vp, v.origin
	g := temporalsr.FrameGeneration{
		State: v.genState, GPU: f.GPU, Device: f.Device, Index: f.Index,
		Width: f.OutWidth, Height: f.OutHeight, RenderWidth: f.Width, RenderHeight: f.Height,
		Count: 1, Step: 1, Reset: f.Reset, JitterX: f.JitterX, JitterY: f.JitterY,
		NearZ: f.NearZ, FarZ: f.FarZ, FOV: f.FOV, Aspect: float32(f.OutWidth) / float32(f.OutHeight),
		ViewToClip: proj, ClipToView: proj.Inv(), ClipToPrev: clip, PrevToClip: clip.Inv(),
		Eye: f.Eye, Up: f.Up, Right: f.Right, Forward: f.Forward,
	}
	if v.hdr {
		g.HDR = 1
	}
	return g
}

func (g dlssGenerator) record(r *Renderer, v *fidelityView, c *gfx.CommandList) {
	// Record every real frame including resets. Only expose a midpoint for a
	// continuous pair. A second storage pass orders reads after the SR write.
	c.Native(gfx.NativeCompute{Backend: gfx.BackendVulkan, Storage: []gfx.TextureID{v.images[3], v.images[1], v.images[2], v.images[4]},
		Record: func(_, _, cmd uintptr, images []uintptr) error {
			if r.generationLost {
				return nil
			} // another view in this submission
			f := v.generation()
			f.Command = uint64(cmd)
			f.Images = [5]uint64{uint64(images[0]), uint64(images[1]), uint64(images[2]), uint64(images[0]), uint64(images[3])}
			err := g.Generate(&f)
			v.genState = f.State
			// The preceding SR dispatch is complete. Retain the native
			// generation context until normal fence-safe view retirement.
			if err != nil && r.declineGeneration(err) {
				return nil
			}
			v.failed = err != nil
			return err
		},
	})
}
