package assets

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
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
	case TexETC2RGB8:
		return gfx.FormatETC2RGB8Unorm
	case TexETC2RGB8SRGB:
		return gfx.FormatETC2RGB8UnormSRGB
	case TexETC2RGBA8:
		return gfx.FormatETC2RGBA8Unorm
	case TexETC2RGBA8SRGB:
		return gfx.FormatETC2RGBA8UnormSRGB
	case TexEACR11:
		return gfx.FormatEACR11Unorm
	case TexEACRG11:
		return gfx.FormatEACRG11Unorm
	case TexASTC4x4:
		return gfx.FormatASTC4x4Unorm
	case TexASTC4x4SRGB:
		return gfx.FormatASTC4x4UnormSRGB
	case TexASTC6x6:
		return gfx.FormatASTC6x6Unorm
	case TexASTC6x6SRGB:
		return gfx.FormatASTC6x6UnormSRGB
	case TexASTC8x8:
		return gfx.FormatASTC8x8Unorm
	case TexASTC8x8SRGB:
		return gfx.FormatASTC8x8UnormSRGB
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
// targets included: [StandardLayout] becomes gfx.MeshPosNormalUVTangent
// and position plus normal becomes gfx.MeshPosNormal, both without
// reordering. [StandardLayout] with [AttrUV1] or [AttrColor] becomes
// gfx.MeshPosNormalUVTangentUV1Color: a missing second UV set repeats the
// first and a missing colour is opaque white. Other layouts are an
// [ErrUnsupported] error. Indices widen to 32 bits; submeshes are ranges
// of the same index buffer.
func (m *Mesh) MeshData() (gfx.MeshData, error) {
	var f gfx.MeshFormat
	switch {
	case m.Layout == AttrPosition|AttrNormal:
		f = gfx.MeshPosNormal
	case m.Layout == StandardLayout:
		f = gfx.MeshPosNormalUVTangent
	case m.Layout.Has(StandardLayout) && m.Layout&^(StandardLayout|AttrUV1|AttrColor) == 0:
		f = gfx.MeshPosNormalUVTangentUV1Color
	default:
		return gfx.MeshData{}, fmt.Errorf("assets: mesh %q: vertex layout %#x has no renderer format: %w", m.Name, uint16(m.Layout), ErrUnsupported)
	}
	le := binary.LittleEndian
	per, stride := f.Floats(), int(m.Layout.Stride()/4)
	n := len(m.Vertices) / 4 / stride
	d := gfx.MeshData{Label: m.Name, Format: f, Vertices: make([]float32, n*per), Indices: meshIndices(m.Indices, m.IndexFormat)}
	switch {
	case per == stride && nativeBlocks():
		// The baked vertices are the renderer's, in the same order.
		copy(blockBytes(d.Vertices), m.Vertices)
	case per == stride:
		for i := range d.Vertices {
			d.Vertices[i] = math.Float32frombits(le.Uint32(m.Vertices[4*i:]))
		}
	default:
		// The standard attributes lead; UV1 and colour follow them in
		// both, where present.
		uv1, hasUV1 := m.Layout.Offset(AttrUV1)
		col, hasCol := m.Layout.Offset(AttrColor)
		f32 := func(b []byte, off uint32) float32 { return math.Float32frombits(le.Uint32(b[off:])) }
		for v := range n {
			src, dst := m.Vertices[4*v*stride:][:4*stride], d.Vertices[v*per:][:per]
			for k := range gfx.MeshFullVertexFloats {
				dst[k] = f32(src, uint32(4*k))
			}
			dst[12], dst[13] = dst[6], dst[7]
			if hasUV1 {
				dst[12], dst[13] = f32(src, uv1), f32(src, uv1+4)
			}
			dst[14], dst[15], dst[16], dst[17] = 1, 1, 1, 1
			if hasCol {
				for k := range 4 {
					dst[14+k] = f32(src, col+uint32(4*k))
				}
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
	d.Baked = m.Baked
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
		Surface:     m.Surface,
		Wind:        m.Wind,
		Label:       m.Name,
		Shader:      m.Shader,
		DoubleSided: m.DoubleSided,
		Params: gfx.MaterialParams{
			Optics:      m.Optics,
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
			Thickness:   m.Thickness,
			Absorption:  m.Absorption,
			Wetness:     m.Wetness,
			Anisotropy:  m.Anisotropy,
			Sheen:       m.Sheen,
			Subsurface:  m.Subsurface,
		},
	}
	if d.Shader == ShaderPBR {
		d.Shader = ""
		if slices.Contains(m.Features, FeatureUnlit) {
			d.Features = []string{FeatureUnlit}
		}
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
	// The slots are in the order of gfx.TextureSet's bits.
	for s, t := range m.Textures {
		if t.TexCoord == 1 && !t.Texture.IsZero() {
			d.Textures.UV1 |= gfx.TexBaseColor << s
		}
	}
	return d
}
