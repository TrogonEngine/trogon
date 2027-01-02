package scene3d

import (
	"context"
	"errors"
	"image"
	"math"
)

// Conjugate a scale/rotation/translation by the vertical UV flip.
// Applying the same conversion again recovers the original transform.
func flipTextureTransform(t TextureTransform) TextureTransform {
	s, c := math.Sincos(float64(t.Rotation))
	t.Offset = Vec2{t.Offset[0] - float32(s)*t.Scale[1], 1 - t.Offset[1] - float32(c)*t.Scale[1]}
	t.Rotation = -t.Rotation
	return t
}

type textureSource struct {
	img       *image.NRGBA
	channel   int
	scale     Vec4
	transform TextureTransform
	sampler   Sampler
	set       int
}

func (t textureSource) apply(m *Material, slot int) {
	m.Samplers[slot] = t.sampler
	m.Transforms[slot] = nil
	if t.transform != (TextureTransform{Scale: Vec2{1, 1}}) {
		m.Transforms[slot] = &t.transform
	}
	_ = m.SetUVSet(slot, t.set)
}

func (t textureSource) sameUV(other textureSource) bool {
	return t.transform == other.transform && t.set == other.set && t.sampler == other.sampler
}

// Independent opacity, roughness and metal images must be packed to the
// engine's base RGBA and metallic-roughness channels.
func packChannels(ctx context.Context, pixels *int, m *Material, slot int, sources [4]textureSource) (*image.NRGBA, error) {
	w, h := 0, 0
	var first textureSource
	for _, s := range sources {
		if s.img == nil {
			continue
		}
		if first.img != nil && !s.sameUV(first) {
			return nil, errors.New("texture channels need matching UV mappings")
		}
		first = s
		w = max(w, s.img.Rect.Dx())
		h = max(h, s.img.Rect.Dy())
	}
	if w*h > 16777216-*pixels {
		return nil, errors.New("packed texture budget exceeded")
	}
	*pixels += w * h
	first.apply(m, slot)
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for x := range w {
			for c, src := range sources {
				val := byte(255)
				if im := src.img; im != nil {
					channel := src.channel
					if slot == MapBase && c < 3 {
						channel = c
					}
					val = mapChannel(im, x*im.Rect.Dx()/w, y*im.Rect.Dy()/h, channel)
				}
				img.Pix[y*img.Stride+x*4+c] = val
			}
		}
	}
	return img, nil
}

const mapLuminance = 4

func mapChannel(im *image.NRGBA, x, y, channel int) byte {
	p := im.Pix[y*im.Stride+x*4:]
	if channel == mapLuminance {
		return byte((54*int(p[0]) + 183*int(p[1]) + 19*int(p[2]) + 128) >> 8)
	}
	return p[channel]
}

// Base color and alpha share one UV mapping. Roughness and metallic
// share another. Reuse a source image when its channels already match.
func combineMaterialTextures(ctx context.Context, pixels *int, m *Material, base, opacity, rough, metal textureSource) error {
	if base.img != nil {
		m.BaseMap = base.img
		base.apply(m, MapBase)
	}
	if opacity.img != nil && !(opacity.img == base.img && opacity.channel == 3 && opacity.sameUV(base)) {
		rgb, alpha := base, opacity
		var err error
		m.BaseMap, err = packChannels(ctx, pixels, m, MapBase, [4]textureSource{rgb, rgb, rgb, alpha})
		if err != nil {
			return err
		}
	}
	if rough.img != nil || metal.img != nil {
		if rough.img != nil && rough.img == metal.img && rough.channel == 1 && metal.channel == 2 && rough.sameUV(metal) {
			m.MetalRoughMap = rough.img
			rough.apply(m, MapMetalRough)
		} else {
			var err error
			m.MetalRoughMap, err = packChannels(ctx, pixels, m, MapMetalRough, [4]textureSource{{}, rough, metal, {}})
			if err != nil {
				return err
			}
		}
	}
	return nil
}
