package bake

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/qmuntal/gltf"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

const iridescence = "KHR_materials_iridescence"

// Each linear PBR map has spare channels. Pack scalar layers with the
// original data before mip generation so they share filtering and UVs.
type layerBinding struct {
	name     string
	info     *gltf.TextureInfo
	slot     assets.TextureSlot
	src, dst int
	film     bool // a thin film's map, which a surface graph reads
}
type layerMaps []layerBinding

func (maps *layerMaps) read(m *gltf.Material) error {
	if _, unlit := m.Extensions["KHR_materials_unlit"]; unlit {
		return nil
	}
	for _, spec := range [...]struct {
		ext, field string
		slot       assets.TextureSlot
		src, dst   int
	}{
		{"KHR_materials_clearcoat", "clearcoatTexture", assets.SlotOcclusion, 0, 1},
		{"KHR_materials_clearcoat", "clearcoatRoughnessTexture", assets.SlotOcclusion, 1, 2},
		{"KHR_materials_specular", "specularTexture", assets.SlotOcclusion, 3, 3},
		{iridescence, "iridescenceTexture", assets.SlotOcclusion, 0, 1},
		{iridescence, "iridescenceThicknessTexture", assets.SlotOcclusion, 1, 2},
		{"KHR_materials_transmission", "transmissionTexture", assets.SlotMetallicRoughness, 0, 0},
		{"KHR_materials_volume", "thicknessTexture", assets.SlotMetallicRoughness, 1, 3},
	} {
		raw, ok := m.Extensions[spec.ext].(json.RawMessage)
		if !ok {
			continue
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || fields[spec.field] == nil {
			continue
		}
		var ti gltf.TextureInfo
		if json.Unmarshal(fields[spec.field], &ti) != nil {
			return corrupt("invalid %s", spec.field)
		}
		*maps = append(*maps, layerBinding{spec.field, &ti, spec.slot, spec.src, spec.dst, spec.ext == iridescence})
	}
	// The film takes the same channels as the coat and the specular weight.
	// Those are more common, so they go first.
	coated := slices.ContainsFunc(*maps, func(b layerBinding) bool { return b.slot == assets.SlotOcclusion && !b.film })
	if coated {
		*maps = slices.DeleteFunc(*maps, func(b layerBinding) bool { return b.film })
	}
	return nil
}

// bindLinear keeps the original slot's coordinates and sampler. When the
// slot is empty, the first usable layer supplies them. White fills every
// unused channel so a missing map preserves the material's scalar value.
func (im *gltfImport) bindLinear(index int, m *assets.Material, slot assets.TextureSlot, base *gltf.TextureInfo) error {
	layers := im.layers[index]
	if len(layers) == 0 {
		return im.bind(m, slot, base, texLinear)
	}
	ref, baseImage, err := im.textureRef(m, slot, base)
	if err != nil {
		return err
	}
	type channel struct{ image, src, dst int }
	var channels []channel
	var film [4]bool // by channel
	name := fmt.Sprintf("material %q", m.Name)
	for _, layer := range layers {
		if layer.slot != slot {
			continue
		}
		r, img, err := im.textureRef(m, slot, layer.info)
		if err != nil {
			return fmt.Errorf("%s: %w", layer.name, err)
		}
		if img < 0 {
			continue
		}
		if baseImage < 0 && len(channels) == 0 {
			ref = r
		}
		if r != ref {
			im.report(MaterialExtension, name, "Use the same UV set and sampler for packed maps.", "%s: %s ignored because its UV set or sampler differs from %s", name, layer.name, slot)
			continue
		}
		channels = append(channels, channel{img, layer.src, layer.dst})
		film[layer.dst] = layer.film
	}
	if len(channels) == 0 {
		if baseImage >= 0 {
			im.queueTexture(m, slot, ref, texKey{image: baseImage, class: texLinear})
		}
		return nil
	}
	if baseImage >= 0 {
		if slot == assets.SlotOcclusion {
			channels = append(channels, channel{baseImage, 0, 0})
		} else {
			channels = append(channels, channel{baseImage, 1, 1}, channel{baseImage, 2, 2})
		}
	}
	key := "layers/" + im.materialID[index] + "/" + slot.String()
	if im.listing != nil {
		im.lists(assets.KindTexture, key)
		return nil
	}
	// Decode each contributing image once. Process the original slot
	// first and keep at most one source alongside the destination.
	var rgba []byte
	var w, h int
	for len(channels) > 0 {
		if err := im.ctx.Err(); err != nil {
			return err
		}
		img := channels[len(channels)-1].image
		src, sw, sh, err := im.decodeImage(img)
		if err != nil {
			return err
		}
		if rgba == nil {
			w, h = sw, sh
			rgba = bytes.Repeat([]byte{255}, len(src))
		} else if w == 1 && h == 1 && len(src) > 4 {
			w, h = sw, sh
			rgba = bytes.Repeat(rgba, w*h)
		} else if (sw != w || sh != h) && len(src) > 4 {
			im.report(MaterialExtension, name, "Use matching image dimensions for packed layers.", "%s: image %d resampled from %dx%d to %dx%d for %s", name, img, sw, sh, w, h, slot)
		}
		left := channels[:0]
		for _, c := range channels {
			if c.image != img {
				left = append(left, c)
				continue
			}
			if sw == w && sh == h {
				for i := 0; i < len(src); i += 4 {
					rgba[i+c.dst] = src[i+c.src]
				}
			} else {
				for y := range h {
					sy := (2*y + 1) * sh / (2 * h)
					for x := range w {
						sx := (2*x + 1) * sw / (2 * w)
						rgba[4*(y*w+x)+c.dst] = src[4*(sy*sw+sx)+c.src]
					}
				}
			}
		}
		channels = left
	}
	s := TextureSettings{Compression: im.s.Compression, MaxSize: im.s.MaxTextureSize, Target: im.in.Target, ColorSpace: "linear"}
	if s.Compression == "bc1" || s.Compression == "etc2" {
		s.Compression = "auto"
	}
	texture, warnings, err := BakeTexture(key, rgba, w, h, s, im.lim)
	if err != nil {
		return err
	}
	for _, warning := range warnings {
		im.warn(name, "%s: %s", name, warning)
	}
	ref.Texture = im.in.Emit(key, texture)
	m.Textures[slot] = ref
	if film != ([4]bool{}) {
		m.Surface = filmGraph(film[1], film[2])
	} else if slot == assets.SlotOcclusion {
		m.Optics.PackedCoat = true
	} else {
		m.Optics.PackedGlass = true
	}
	return nil
}
