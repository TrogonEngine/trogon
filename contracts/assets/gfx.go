package assets

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/trogonengine/core/contracts/gfx"
)

// This file converts baked assets to what the renderer consumes
// (contracts/gfx). The asset plugin owns the formats and their loading; the
// renderer owns shading and upload (§6). The conversions copy, so the
// result does not alias the asset.

// GFX returns the renderer's texel format for f, or gfx.FormatUndefined.
func (f TextureFormat) GFX() gfx.TextureFormat {
	switch f {
	case TexRGBA8:
		return gfx.FormatRGBA8Unorm
	case TexRGBA8SRGB:
		return gfx.FormatRGBA8UnormSRGB
	case TexBC1:
		return gfx.FormatBC1RGBAUnorm
	case TexBC1SRGB:
		return gfx.FormatBC1RGBAUnormSRGB
	case TexBC4:
		return gfx.FormatBC4RUnorm
	case TexBC5:
		return gfx.FormatBC5RGUnorm
	case TexBC7:
		return gfx.FormatBC7RGBAUnorm
	case TexBC7SRGB:
		return gfx.FormatBC7RGBAUnormSRGB
	}
	return gfx.FormatUndefined
}

// TextureData returns t as an upload for the renderer. The mip slices are
// shared with t, which is immutable once loaded.
func (t *Texture) TextureData() gfx.TextureData {
	return gfx.TextureData{
		Label:  t.Name,
		Width:  t.Width,
		Height: t.Height,
		Format: t.Format.GFX(),
		Mips:   t.Mips,
	}
}

// MeshData returns m as an upload for the renderer, LODs, meshlets and morph
// targets included: [StandardLayout]
// becomes gfx.MeshPosNormalUVTangent and position plus normal becomes
// gfx.MeshPosNormal, both without reordering. [StandardLayout] with
// [AttrUV1] or [AttrColor] becomes gfx.MeshPosNormalUVTangent too: the
// renderer does not draw those yet, so they are left out. Other layouts are
// an [ErrUnsupported] error. Indices widen to 32 bits; submeshes are ranges
// of the same index buffer.
func (m *Mesh) MeshData() (gfx.MeshData, error) {
	var f gfx.MeshFormat
	switch {
	case m.Layout == AttrPosition|AttrNormal:
		f = gfx.MeshPosNormal
	case m.Layout.Has(StandardLayout) && m.Layout&^(StandardLayout|AttrUV1|AttrColor) == 0:
		f = gfx.MeshPosNormalUVTangent
	default:
		return gfx.MeshData{}, fmt.Errorf("assets: mesh %q: vertex layout %#x has no renderer format: %w", m.Name, uint16(m.Layout), ErrUnsupported)
	}
	le := binary.LittleEndian
	// The renderer's attributes lead every vertex, in the same order.
	per, stride := f.Floats(), int(m.Layout.Stride()/4)
	n := len(m.Vertices) / 4 / stride
	d := gfx.MeshData{Label: m.Name, Format: f, Vertices: make([]float32, n*per), Indices: meshIndices(m.Indices, m.IndexFormat)}
	switch {
	case per == stride && nativeBlocks():
		copy(blockBytes(d.Vertices), m.Vertices)
	case per == stride:
		for i := range d.Vertices {
			d.Vertices[i] = math.Float32frombits(le.Uint32(m.Vertices[4*i:]))
		}
	default:
		for v := range n {
			src := m.Vertices[4*v*stride:]
			for k := range per {
				d.Vertices[v*per+k] = math.Float32frombits(le.Uint32(src[4*k:]))
			}
		}
	}
	if len(m.Submeshes) > 1 {
		d.Submeshes = make([]gfx.IndexRange, len(m.Submeshes))
		for i, s := range m.Submeshes {
			d.Submeshes[i] = gfx.IndexRange{First: s.FirstIndex, Count: s.IndexCount}
		}
	}
	d.Meshlets = m.Meshlets
	d.Morphs = m.gfxMorphs()
	for _, l := range m.LODs {
		idx := meshIndices(l.Indices, m.IndexFormat)
		d.LODs = append(d.LODs, gfx.MeshLOD{Indices: idx, Error: l.Error, Meshlets: l.Meshlets})
	}
	return d, nil
}

func meshIndices(src []byte, format IndexFormat) []uint32 {
	if format.Size() == 0 {
		return []uint32{}
	}
	out := make([]uint32, len(src)/format.Size())
	if format == Index32 && nativeBlocks() {
		copy(blockBytes(out), src)
	} else {
		for i := range out {
			out[i] = indexAt(src, format, i)
		}
	}
	return out
}

// MaterialDesc returns m as the renderer's material description. texture
// resolves a texture GUID to an uploaded texture; it is called for bound
// slots only and may return 0 for one not uploaded yet. [ShaderPBR] maps to
// the renderer's built-in PBR shader (""), which derives its own feature
// keys from the bound maps and alpha; another shader gets m's keys.
func (m *Material) MaterialDesc(texture func(GUID) gfx.TextureID) gfx.MaterialDesc {
	d := gfx.MaterialDesc{
		Label:       m.Name,
		Shader:      m.Shader,
		DoubleSided: m.DoubleSided,
		Params: gfx.MaterialParams{
			BaseColor:   m.BaseColor,
			Emissive:    m.Emissive,
			Metallic:    m.Metallic,
			Roughness:   m.Roughness,
			NormalScale: m.NormalScale,
			Occlusion:   m.OcclusionStrength,
			AlphaCutoff: m.AlphaCutoff,
			Scatter:     m.Scatter,
			Clearcoat:   m.Clearcoat,
			GlassIOR:    m.GlassIOR,
		},
	}
	if d.Shader == ShaderPBR {
		d.Shader = ""
	} else {
		d.Features = m.Features
	}
	if m.AlphaMode == AlphaMask {
		d.Alpha = gfx.AlphaMask
	} else if m.AlphaMode == AlphaBlend {
		d.Alpha = gfx.AlphaBlend
	}
	tex := func(s TextureSlot) gfx.TextureID {
		if g := m.Textures[s].Texture; !g.IsZero() && texture != nil {
			return texture(g)
		}
		return 0
	}
	d.Textures = gfx.MaterialTextures{
		BaseColor:         tex(SlotBaseColor),
		MetallicRoughness: tex(SlotMetallicRoughness),
		Normal:            tex(SlotNormal),
		Occlusion:         tex(SlotOcclusion),
		Emissive:          tex(SlotEmissive),
	}
	return d
}
