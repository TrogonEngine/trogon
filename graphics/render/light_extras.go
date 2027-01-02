package render

import (
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Light channels, tube lights, light images and the second directional
// light need code that few scenes use. It is in one variant of the
// programs with the built-in lighting (gfx.PipelineKey.Lighting 1), built
// in the background by the first frame that needs it. Until it is ready,
// and in every other frame, the ordinary variant draws.
const (
	lightSwitch           = "TROGON_LIGHT_EXTRAS"
	lightModule moduleKey = 1 << 34
	volumesCall           = "fn in_volumes(" // of air_media.wgsl
	drySwitch             = "TROGON_DRY_SURFACE"
	dryModule   moduleKey = 1 << 35
	dryLighting uint8     = 2
)

// lightExtras is what the current frame's lights need.
type lightExtras struct {
	on    bool // the variant
	skips bool // a light with shadows leaves some instances out
	fog   bool // a light in the fog has a picture or is a tube, or there is a moon or a fog volume or painted clouds or lightning
	media bool // transparent things have air or fog volumes in front
}

// unshared returns the channels a light or an instance is not in. Every
// record and uniform holds this, so ordinary ones stay zero.
func unshared(channels uint8) uint8 {
	if channels == 0 {
		return 0
	}
	return ^channels
}

// probeWord packs an instance's room probe and the channels it is not in,
// which byte 3 keeps for the shaders and for the shadow passes.
func probeWord(probe uint32, in *gfx.Instance) uint32 {
	return probe | uint32(unshared(in.Channels))<<24
}

const channelByte = 83

func (r *Renderer) prepareLightExtras(p *gfx.FramePacket) {
	x := lightExtras{media: r.air.on || r.fogVolumes.on, on: r.fogVolumes.on || r.clouds.on || r.strikes.armed, fog: r.fogVolumes.on || r.clouds.on || r.strikes.armed}
	if r.builtins {
		split := unshared(p.Sun.Channels) != 0
		x.on = x.on || split
		x.skips = split && r.sunShadows(p)
		if moonLit(p) {
			x.on, x.fog = true, true
			x.skips = x.skips || unshared(p.Moon.Channels) != 0 && r.moonShadows(p)
		}
		for i := range p.Lights {
			l := &p.Lights[i]
			x.on = x.on || l.Type == gfx.LightTube || l.Image != 0
			x.fog = x.fog || l.Volumetric > 0 && (l.Type == gfx.LightTube || l.Image != 0 && !isArea(l))
			if unshared(l.Channels) != 0 {
				x.on = true
				x.skips = x.skips || l.Shadows
			}
		}
	}
	r.lightExtras = x
}

// lightKey picks the variant with the extra lighting in frames that need
// it, for a program that has one.
func (r *Renderer) lightKey(k gfx.PipelineKey) gfx.PipelineKey {
	if r.lightExtras.on && r.cache.hasLightExtras(k.Shader) {
		k.Lighting = 1
	}
	return k
}

func supportsDry(k gfx.PipelineKey) bool {
	return k.Shader == LitShader && k.Features == litBasic && k.Lighting == 0 && !k.ShadingRate && k.Blend == gfx.BlendOpaque
}

// dryOpaque selects one surface model for the whole opaque pass. Mixing
// the simplified and general fragment programs produced unstable pixels on
// Intel Vulkan with normal maps, cutouts and grouped draws. Check the base
// material before applying the rigid, skin or morph vertex layout.
func (r *Renderer) dryOpaque() bool {
	if !r.drySurfaces || r.lightExtras.on || r.rates.drawing || r.decals.surface.count != 0 {
		return false
	}
	// A ground patch can contain water even after rain has stopped.
	// Climate.w is time, not coverage.
	c := r.frame.Climate
	if c[0] != 0 || c[1] != 0 || c[2] != 0 || r.frame.GroundPatch[3] >= 2 {
		return false
	}
	for _, b := range r.batches {
		m, ok := r.material(b.material)
		if !ok || m.blend || b.shadowOnly {
			continue
		}
		if !supportsDry(m.lit) {
			return false
		}
	}
	// All fallback draws must agree too. A material table run can fall
	// back to individual draws, and a mirrored or animated mesh may
	// still be waiting for its own pipeline. Queue all missing layouts
	// together and stay on the general program until they are ready.
	// Mirrored and ordinary batches can alternate throughout the list.
	// Reuse each winding's most recent check without allocating a map.
	var last [2]gfx.PipelineKey
	ready := true
	for _, b := range r.batches {
		m, mesh, ok := r.batchObjects(b)
		if !ok || m.blend || b.shadowOnly {
			continue
		}
		key := r.sceneKey(r.materialShape(mesh, m.lit, b), true)
		key.Lighting = dryLighting
		winding := 0
		if b.mirrored {
			key = mirrorKey(key)
			winding = 1
		}
		if key != last[winding] {
			if selected, _ := r.readyLight(key); selected != key {
				ready = false
			}
			last[winding] = key
		}
	}
	return ready
}

// fogLightKey is the same for the programs that march through the fog.
func (r *Renderer) fogLightKey(k gfx.PipelineKey) gfx.PipelineKey {
	if r.lightExtras.fog {
		return r.lightKey(k)
	}
	return k
}

// readyLight returns the key to draw with: k itself, or the ordinary
// variant while k is being built or if it cannot be.
func (r *Renderer) readyLight(k gfx.PipelineKey) (key gfx.PipelineKey, pending bool) {
	if k.Lighting == 0 {
		return k, false
	}
	_, st := r.cache.state(k)
	if st == pipeReady {
		return k, false
	}
	if st == pipeMissing {
		r.cache.Request(k)
	}
	if st != pipeFailed {
		r.incomplete, pending = true, true
	}
	k.Lighting = 0
	return k, pending
}

func (c *pipelineCache) hasLightExtras(shader string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.programs[shader]
	return p != nil && p.lightExtras
}

func (c *pipelineCache) showsVolumes(shader string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.programs[shader]
	return p != nil && p.volumes
}
