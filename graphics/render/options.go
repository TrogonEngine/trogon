package render

import (
	"fmt"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// playerOptions are a game's video settings. They narrow what the preset
// and the packet ask for and never switch anything on. The zero value
// changes nothing.
type playerOptions struct {
	noShadows, noAO, noBloom bool
	gain                     float32 // exposure factor; 0 means 1
}

// Effects returns the current limits set by SetEffects.
func (r *Renderer) Effects() (shadows, ssao, bloom bool) {
	return !r.opts.noShadows, !r.opts.noAO, !r.opts.noBloom
}

// SetEffects turns shadows, ambient occlusion or bloom off for every view,
// over the preset and the packets, between frames. Contact shadows go with
// the shadows. Ray tracing draws shadows and occlusion together, so it
// runs only with both on.
func (r *Renderer) SetEffects(shadows, ssao, bloom bool) error {
	if err := r.optionAllowed("effects"); err != nil {
		return err
	}
	o := r.opts
	o.noShadows, o.noAO, o.noBloom = !shadows, !ssao, !bloom
	r.setOptions(o)
	return nil
}

// SetExposure brightens (above zero) or darkens the image by ev stops on
// top of the packet's exposure, between frames.
func (r *Renderer) SetExposure(ev float32) error {
	if err := r.optionAllowed("exposure"); err != nil {
		return err
	}
	if !(ev >= -8 && ev <= 8) {
		return fmt.Errorf("render: exposure %g is not between -8 and 8 EV", ev)
	}
	o := r.opts
	if o.gain = float32(math.Exp2(float64(ev))); ev == 0 {
		o.gain = 0
	}
	r.setOptions(o)
	return nil
}

// SetResolutionScale changes [Config.ResolutionScale] between frames in
// sixteenths from .5 to 1, or zero for the preset. Only the scene's targets
// are made again.
func (r *Renderer) SetResolutionScale(scale float32) error {
	if err := r.optionAllowed("resolution scale"); err != nil {
		return err
	}
	if r.fsr() {
		cfg := r.cfg
		cfg.ResolutionScale = scale
		if err := cfg.validateUpscaler(); err != nil {
			return err
		}
		scale = cfg.ResolutionScale
	}
	auto := scale == 0
	if auto {
		scale = 1
	} else if !sceneFraction(scale) {
		return fmt.Errorf("render: resolution scale must be 8–16 sixteenths")
	}
	old, oldAuto, oldScale := r.sceneScale(), r.autoScale, r.cfg.ResolutionScale
	r.autoScale, r.cfg.ResolutionScale = auto, scale
	if r.sceneScale() == old {
		return nil
	}
	if r.sceneScale() != 1 {
		if err := r.scalable(); err != nil {
			r.autoScale, r.cfg.ResolutionScale = oldAuto, oldScale
			return err
		}
	}
	for i := range r.views {
		t := &r.views[i]
		if r.independentScale(i) {
			// The secondary camera keeps its own scale and history.
			if t.renderScale == 0 && t.depth != 0 {
				t.renderScale = old
			}
			continue
		}
		previous := old
		if t.renderScale != 0 {
			previous, t.renderScale = t.renderScale, 0
		}
		if previous != r.sceneScale() {
			r.rescaleTargets(t, previous)
		}
	}
	r.invalidate()
	return nil
}

func (r *Renderer) optionAllowed(what string) error {
	if r.closed {
		return gfx.ErrClosed
	}
	if r.inFrame || !r.builtins {
		return fmt.Errorf("render: %s requires built-in passes between frames", what)
	}
	return nil
}

func (r *Renderer) setOptions(o playerOptions) {
	if o != r.opts {
		r.opts = o
		r.invalidate()
	}
}

// invalidate makes the next frame draw from scratch.
func (r *Renderer) invalidate() {
	r.invalidateResident()
	r.ctx.Packet = nil
	r.drawn = false
}

// scalable reports whether every registered pass can follow a scene drawn
// below the output's size.
func (r *Renderer) scalable() error {
	if r.attachesDepth() {
		return fmt.Errorf("render: native post passes cannot attach scaled scene depth")
	}
	return nil
}

// attachesDepth reports whether a pass draws on the output together with
// the scene depth, which then needs the output's size.
func (r *Renderer) attachesDepth() bool {
	for k := range r.passes.entries {
		if e := &r.passes.entries[k]; e.order >= gfx.PassPost && !e.own {
			return true
		}
	}
	return false
}

func (r *Renderer) exposure(p *gfx.FramePacket) float32 {
	return orOne(p.Environment.Exposure) * orOne(r.opts.gain)
}

// SceneOptions are the live viewport and player controls for scene reuse.
type SceneOptions struct {
	OrderIndependentTransparency                   bool
	DeepTransparency                               bool
	ScreenBounce                                   float32
	PixelLights                                    int
	GPUInstances, AdaptiveInstances                bool
	GPUClusters, VirtualShadows, VirtualSunShadows bool
	GPUShadowCulling, GPUShadowInvalidation        bool
	RedrawOnChange                                 bool
}

// SceneOptions extracts the settings that can change between frames.
func (c Config) SceneOptions() SceneOptions {
	return SceneOptions{OrderIndependentTransparency: c.OrderIndependentTransparency, PixelLights: c.PixelLights,
		DeepTransparency: c.DeepTransparency, ScreenBounce: c.ScreenBounce,
		GPUInstances: c.GPUInstances, AdaptiveInstances: c.AdaptiveInstances,
		GPUClusters: c.GPUClusters, VirtualShadows: c.VirtualShadows, VirtualSunShadows: c.VirtualSunShadows,
		GPUShadowCulling: c.GPUShadowCulling, GPUShadowInvalidation: c.GPUShadowInvalidation,
		RedrawOnChange: c.RedrawOnChange,
	}
}

func (r *Renderer) SceneOptions() SceneOptions { return r.cfg.SceneOptions() }

// SetSceneOptions replaces only resources whose binding or usage changes.
// Existing meshes, materials and the device remain live.
func (r *Renderer) SetSceneOptions(o SceneOptions) error {
	if err := r.optionAllowed("scene settings"); err != nil {
		return err
	}
	if r.cfg.ShadowSize < 2 {
		o.VirtualShadows = false
	}
	if r.cfg.ShadowSize%2 != 0 {
		o.VirtualSunShadows = false
	}
	if o.PixelLights < 0 || o.PixelLights > MaxLights {
		return fmt.Errorf("render: invalid PixelLights %d", o.PixelLights)
	}
	if !(o.ScreenBounce >= 0 && o.ScreenBounce <= 2) {
		return fmt.Errorf("render: invalid ScreenBounce %g", o.ScreenBounce)
	}
	old := r.SceneOptions()
	if old == o {
		return nil
	}
	if old.DeepTransparency != o.DeepTransparency || old.OrderIndependentTransparency != o.OrderIndependentTransparency || old.PixelLights != o.PixelLights || old.VirtualSunShadows != o.VirtualSunShadows || old.VirtualShadows != o.VirtualShadows || old.GPUClusters != o.GPUClusters {
		for i := range r.views {
			r.freeTargets(&r.views[i], false)
		}
		r.views = r.views[:0]
		r.virtual = virtualShadow{}
	}
	if old.GPUInstances != o.GPUInstances || old.AdaptiveInstances != o.AdaptiveInstances || old.GPUShadowCulling != o.GPUShadowCulling {
		r.resident.free(r)
		r.gpuCasters.free(r)
		r.resident = residentInstances{}
		// A vertex-only buffer cannot be rebound as a storage buffer.
		r.Defer(r.instBuf.Resource())
		r.instBuf, r.instCap, r.instValid = 0, 0, 0
	} else if old.GPUShadowInvalidation != o.GPUShadowInvalidation {
		r.gpuCasters.pages.free(r)
	}
	r.cfg.GPUInstances, r.cfg.AdaptiveInstances = o.GPUInstances, o.AdaptiveInstances
	r.cfg.PixelLights = o.PixelLights
	r.cfg.DeepTransparency = o.DeepTransparency
	r.cfg.ScreenBounce = o.ScreenBounce
	r.cfg.OrderIndependentTransparency = o.OrderIndependentTransparency
	if o.OrderIndependentTransparency {
		r.cache.Request(r.sceneKey(opticalKey(), false))
	}
	r.cfg.VirtualSunShadows = o.VirtualSunShadows
	r.cfg.GPUClusters, r.cfg.VirtualShadows = o.GPUClusters, o.VirtualShadows
	r.cfg.GPUShadowCulling, r.cfg.GPUShadowInvalidation = o.GPUShadowCulling, o.GPUShadowInvalidation
	r.cfg.RedrawOnChange = o.RedrawOnChange
	if o.VirtualShadows || o.VirtualSunShadows || o.GPUShadowInvalidation {
		r.cache.Request(shadowClearKey())
	}
	if !o.RedrawOnChange {
		r.scenes = sceneState{}
	}
	r.shadowCache.invalidate()
	r.shadowCache.enabled = false
	r.invalidate()
	return nil
}
