//go:build !js || scene3d_webgpu

package scene3d

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

type nativeMaterial struct {
	handle gfx.MaterialID
	maps   [5]textureKey
}

// Ordinary textures retain the renderer's shared trilinear sampler.
// Layers and independently sampled core images share a single atlas in
// the occlusion binding. Material edits reuse the same immutable images.
func (r *Renderer) nativeSurface(m *Material) (nativeMaterial, gfx.MaterialDesc, error) {
	var out nativeMaterial
	d := gfx.MaterialDesc{ScreenSize: m.screenSize, Surface: m.Graph, Params: m.params(), DoubleSided: m.DoubleSided}
	src := m.maps()
	if factor(m.NormalScale) == 0 {
		src[MapNormal] = textureKey{}
	}
	if factor(m.OcclusionStrength) == 0 {
		src[MapOcclusion] = textureKey{}
	}
	if m.View != nil {
		src[MapBase] = textureKey{}
	}
	if m.Unlit {
		d.Features = []string{"UNLIT"}
		d.Params = gfx.MaterialParams{BaseColor: m.Base, AlphaCutoff: m.AlphaCutoff}
		clear(src[1:])
	}
	var atlas atlasKey
	var mask uint32
	for i, key := range src {
		if key.pixels == nil {
			continue
		}
		key.transform = m.Transforms[i]
		if i <= MapOcclusion && key.sampler.mode() == 0 && key.transform == nil {
			out.maps[i] = key
		} else {
			atlas[i] = key
			mask |= 1 << i
		}
	}
	for i, flag := range []gfx.TextureSet{gfx.TexBaseColor, gfx.TexMetallicRoughness, gfx.TexNormal, gfx.TexEmissive, gfx.TexOcclusion} {
		if m.secondary&(1<<i) != 0 && src[i].pixels != nil {
			d.Textures.UV1 |= flag
		}
	}
	sampled := m.Graph.TextureMask()
	if sampled != 0 {
		if err := m.graphBindings(&atlas); err != nil {
			return out, d, err
		}
	}
	if mask|sampled != 0 {
		if out.maps[MapOcclusion].pixels != nil {
			atlas[MapOcclusion] = out.maps[MapOcclusion]
			mask |= 1 << MapOcclusion
		}
		key, err := r.atlases.get(atlas, atlasKey.build)
		if err != nil {
			return out, d, err
		}
		out.maps[MapOcclusion] = key
		d.LayerAtlas = &gfx.LayerAtlas{Sampled: sampled, Maps: mask, UV1: uint32(m.secondary) & mask, CoatNormalScale: factor(m.CoatNormalScale), FilmMinimum: m.FilmThicknessMin}
		if m.Unlit {
			d.LayerAtlas.FilmMinimum = 0
		}
	}
	return out, d, nil
}

// Upload all levels together so the hardware can minify ordinary maps.
// The atlas carries independent mip chains in its single level.
func (k textureKey) mipmaps() [][]byte {
	w, h := k.pixels.Rect.Dx(), k.pixels.Rect.Dy()
	levels := [][]byte{k.bytes()}
	if !k.atlas {
		for w != 1 || h != 1 {
			nw, nh := max(1, w/2), max(1, h/2)
			next := make([]byte, 4*nw*nh)
			reduceMap(next, levels[len(levels)-1], w, h, k.srgb)
			levels = append(levels, next)
			w, h = nw, nh
		}
	}
	return levels
}
