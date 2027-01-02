package scene3d

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

// Slots index Material.Samplers and the material's UV set mask.
const (
	MapBase = iota
	MapMetalRough
	MapNormal
	MapEmissive
	MapOcclusion
	MapClearcoat
	MapCoatRoughness
	MapCoatNormal
	MapTransmission
	MapThickness
	MapIridescence
	MapFilmThickness
	MapSheenColor
	MapSheenRoughness
	MapAnisotropy
	MapSpecular
	MapSpecularColor
	MapCount
)

// Sampler uses glTF's filtering and wrapping enums. The zero value repeats
// in both directions and lets the renderer choose its filtering defaults.
type Sampler struct {
	Mag  gltf.MagFilter
	Min  gltf.MinFilter
	S, T gltf.WrappingMode
}

// LayerMaps retain the original images for export. Only color textures
// (sheen and specular tint) are sRGB. Data textures are linear.
type LayerMaps struct {
	OcclusionMap, ClearcoatMap, CoatRoughnessMap, CoatNormalMap     *image.NRGBA
	TransmissionMap, ThicknessMap, IridescenceMap, FilmThicknessMap *image.NRGBA
	SheenColorMap, SheenRoughnessMap, AnisotropyMap                 *image.NRGBA
	SpecularMap, SpecularColorMap                                   *image.NRGBA
	// Nil means 1. Explicit zero values must survive GLB round trips.
	NormalScale, CoatNormalScale, OcclusionStrength *float32
}

func factor(f *float32) float32 {
	if f == nil {
		return 1
	}
	return *f
}

func (m *Material) mapSlots() [MapCount]**image.NRGBA {
	return [MapCount]**image.NRGBA{
		&m.BaseMap, &m.MetalRoughMap, &m.NormalMap, &m.EmissiveMap,
		&m.OcclusionMap, &m.ClearcoatMap, &m.CoatRoughnessMap, &m.CoatNormalMap,
		&m.TransmissionMap, &m.ThicknessMap, &m.IridescenceMap, &m.FilmThicknessMap,
		&m.SheenColorMap, &m.SheenRoughnessMap, &m.AnisotropyMap, &m.SpecularMap, &m.SpecularColorMap,
	}
}

func (m *Material) maps() (keys [MapCount]textureKey) {
	for i, p := range m.mapSlots() {
		if *p != nil {
			srgb := i == MapBase || i == MapEmissive || i == MapSheenColor || i == MapSpecularColor
			keys[i] = textureKey{pixels: *p, srgb: srgb, sampler: m.Samplers[i]}
		}
	}
	return
}

var layerFields = [MapCount]struct{ extension, field string }{
	MapClearcoat:      {"clearcoat", "clearcoatTexture"},
	MapCoatRoughness:  {"clearcoat", "clearcoatRoughnessTexture"},
	MapCoatNormal:     {"clearcoat", "clearcoatNormalTexture"},
	MapTransmission:   {"transmission", "transmissionTexture"},
	MapThickness:      {"volume", "thicknessTexture"},
	MapIridescence:    {"iridescence", "iridescenceTexture"},
	MapFilmThickness:  {"iridescence", "iridescenceThicknessTexture"},
	MapSheenColor:     {"sheen", "sheenColorTexture"},
	MapSheenRoughness: {"sheen", "sheenRoughnessTexture"},
	MapAnisotropy:     {"anisotropy", "anisotropyTexture"},
	MapSpecular:       {"specular", "specularTexture"},
	MapSpecularColor:  {"specular", "specularColorTexture"},
}

func (d *glbReader) readMaps(m *Material, src *gltf.Material, p *gltf.PBRMetallicRoughness) error {
	infos := [MapCount]*gltf.TextureInfo{MapBase: p.BaseColorTexture, MapMetalRough: p.MetallicRoughnessTexture, MapEmissive: src.EmissiveTexture}
	if n := src.NormalTexture; n != nil {
		if n.Index == nil {
			return errors.New("scene3d: missing normal texture index")
		}
		infos[MapNormal] = &gltf.TextureInfo{Index: *n.Index, TexCoord: n.TexCoord, Extensions: n.Extensions}
		scale := float32(n.ScaleOrDefault())
		m.NormalScale = &scale
	}
	if a := src.OcclusionTexture; a != nil {
		if a.Index == nil {
			return errors.New("scene3d: missing occlusion texture index")
		}
		infos[MapOcclusion] = &gltf.TextureInfo{Index: *a.Index, TexCoord: a.TexCoord, Extensions: a.Extensions}
		strength := float32(a.StrengthOrDefault())
		m.OcclusionStrength = &strength
	}
	for _, ext := range physicalExtensions {
		raw := src.Extensions[matExt+ext]
		if raw == nil {
			continue
		}
		var data map[string]json.RawMessage
		if err := unpack(raw, &data); err != nil {
			return err
		}
		for i, b := range layerFields {
			if b.extension != ext || data[b.field] == nil {
				continue
			}
			var n gltf.NormalTexture
			if err := json.Unmarshal(data[b.field], &n); err != nil || n.Index == nil {
				return fmt.Errorf("scene3d: invalid %s", b.field)
			}
			infos[i] = &gltf.TextureInfo{Index: *n.Index, TexCoord: n.TexCoord, Extensions: n.Extensions}
			if i == MapCoatNormal {
				scale := float32(n.ScaleOrDefault())
				m.CoatNormalScale = &scale
			}
		}
	}
	slots := m.mapSlots()
	for i, info := range infos {
		if info == nil {
			continue
		}
		if err := m.bindMapping(i, info); err != nil {
			return err
		}
		var err error
		m.Samplers[i], err = d.textureSampler(info.Index)
		if err != nil {
			return err
		}
		*slots[i], err = d.texture(info.Index)
		if err != nil {
			return err
		}
	}
	return nil
}

func (d *glbReader) textureSampler(index int) (Sampler, error) {
	t, err := lookup(d.Textures, index)
	if err != nil || t.Sampler == nil {
		return Sampler{}, err
	}
	s, err := lookup(d.Samplers, *t.Sampler)
	if err != nil {
		return Sampler{}, err
	}
	return Sampler{s.MagFilter, s.MinFilter, s.WrapS, s.WrapT}, nil
}

type textureRef struct {
	source  int
	sampler Sampler
}

type textureWriter struct {
	images   map[*image.NRGBA]int
	textures map[textureRef]int
	samplers map[Sampler]int
}

func (w *textureWriter) add(doc *gltf.Document, k textureKey) (int, error) {
	if w.images == nil {
		w.images = map[*image.NRGBA]int{}
		w.textures = map[textureRef]int{}
		w.samplers = map[Sampler]int{}
	}
	src, ok := w.images[k.pixels]
	if !ok {
		var buf bytes.Buffer
		if err := png.Encode(&buf, k.pixels); err != nil {
			return 0, err
		}
		var err error
		src, err = modeler.WriteImage(doc, "", "image/png", &buf)
		if err != nil {
			return 0, err
		}
		b := doc.Buffers[0]
		for len(b.Data)%4 != 0 {
			b.Data = append(b.Data, 0)
			b.ByteLength++
		}
		w.images[k.pixels] = src
	}
	ref := textureRef{src, k.sampler}
	if id, ok := w.textures[ref]; ok {
		return id, nil
	}
	tex := &gltf.Texture{Source: gltf.Index(src)}
	if s := k.sampler; s != (Sampler{}) {
		id, ok := w.samplers[s]
		if !ok {
			id = len(doc.Samplers)
			doc.Samplers = append(doc.Samplers, &gltf.Sampler{MagFilter: s.Mag, MinFilter: s.Min, WrapS: s.S, WrapT: s.T})
			w.samplers[s] = id
		}
		tex.Sampler = gltf.Index(id)
	}
	id := len(doc.Textures)
	w.textures[ref] = id
	doc.Textures = append(doc.Textures, tex)
	return id, nil
}

func (m *Material) writeMaps(doc *gltf.Document, mat *gltf.Material, w *textureWriter) error {
	for i, k := range m.maps() {
		if k.pixels == nil {
			continue
		}
		id, err := w.add(doc, k)
		if err != nil {
			return err
		}
		info := &gltf.TextureInfo{Index: id, TexCoord: m.UVSet(i)}
		if transform := m.Transforms[i]; transform != nil {
			info.Extensions = gltf.Extensions{transformExtension: transform}
			addExtension(doc, transformExtension)
		}
		normal := func(scale *float32) *gltf.NormalTexture {
			v := float64(factor(scale))
			return &gltf.NormalTexture{Index: gltf.Index(id), TexCoord: info.TexCoord, Extensions: info.Extensions, Scale: &v}
		}
		switch i {
		case MapBase:
			mat.PBRMetallicRoughness.BaseColorTexture = info
		case MapMetalRough:
			mat.PBRMetallicRoughness.MetallicRoughnessTexture = info
		case MapNormal:
			mat.NormalTexture = normal(m.NormalScale)
		case MapEmissive:
			mat.EmissiveTexture = info
		case MapOcclusion:
			strength := float64(factor(m.OcclusionStrength))
			mat.OcclusionTexture = &gltf.OcclusionTexture{Index: gltf.Index(id), TexCoord: info.TexCoord, Extensions: info.Extensions, Strength: &strength}
		default:
			b := layerFields[i]
			ext := matExt + b.extension
			data, ok := mat.Extensions[ext].(map[string]any)
			if !ok {
				if mat.Extensions == nil {
					mat.Extensions = gltf.Extensions{}
				}
				data = map[string]any{}
				mat.Extensions[ext] = data
				addExtension(doc, ext)
			}
			if i == MapCoatNormal {
				data[b.field] = normal(m.CoatNormalScale)
			} else {
				data[b.field] = info
			}
		}
	}
	return nil
}
