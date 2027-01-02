package bake

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// MaterialSchemaVersion is the schema_version of .material files this
// package reads and writes.
const MaterialSchemaVersion = 1

// MaterialFile is the authored JSON form of a material (a .material file).
// Textures are referenced by GUID, never by path (rule K6). Fields left
// out take glTF's defaults (see [assets.DefaultMaterial]).
//
//	{
//	  "schema_version": 1,
//	  "shader": "pbr",
//	  "base_color": [1, 1, 1, 1],
//	  "metallic": 0,
//	  "roughness": 0.5,
//	  "textures": {
//	    "base_color": {"texture": "<guid>", "sampler": {"wrap_u": "clamp"}}
//	  }
//	}
type MaterialFile struct {
	Optics            gfx.MaterialOptics `json:"optics,omitempty"`
	Surface           *gfx.SurfaceGraph  `json:"surface,omitempty"`
	Graph             *MaterialGraph     `json:"graph,omitempty"`
	SchemaVersion     int                `json:"schema_version"`
	Name              string             `json:"name,omitempty"`
	Shader            string             `json:"shader,omitempty"`
	Features          []string           `json:"features,omitempty"` // extra feature keys
	BaseColor         *[4]float32        `json:"base_color,omitempty"`
	Metallic          *float32           `json:"metallic,omitempty"`
	Roughness         *float32           `json:"roughness,omitempty"`
	Emissive          *[3]float32        `json:"emissive,omitempty"`
	NormalScale       *float32           `json:"normal_scale,omitempty"`
	OcclusionStrength *float32           `json:"occlusion_strength,omitempty"`
	AlphaMode         string             `json:"alpha_mode,omitempty"` // opaque, mask, blend
	AlphaCutoff       *float32           `json:"alpha_cutoff,omitempty"`
	Scatter           *[3]float32        `json:"scatter,omitempty"`
	Clearcoat         *float32           `json:"clearcoat,omitempty"`
	GlassIOR          *float32           `json:"glass_ior,omitempty"`
	Thickness         *float32           `json:"thickness,omitempty"`
	Absorption        *[3]float32        `json:"absorption,omitempty"`
	Wetness           *float32           `json:"wetness,omitempty"`
	Anisotropy        *float32           `json:"anisotropy,omitempty"`
	Sheen             *float32           `json:"sheen,omitempty"`
	Subsurface        *[3]float32        `json:"subsurface,omitempty"`

	DoubleSided bool                       `json:"double_sided,omitempty"`
	Textures    map[string]MaterialTexture `json:"textures,omitempty"` // by slot name
	Wind        gfx.WindBend               `json:"wind,omitzero"`
}

// MaterialTexture binds a texture in a [MaterialFile].
type MaterialTexture struct {
	Texture  assets.GUID     `json:"texture"`
	TexCoord uint8           `json:"texcoord,omitempty"`
	Sampler  MaterialSampler `json:"sampler,omitzero"`
}

// MaterialSampler is a sampler in a [MaterialFile]: filters "linear" (the
// default) or "nearest", wraps "repeat" (the default), "clamp" or
// "mirror".
type MaterialSampler struct {
	Mag   string `json:"mag,omitempty"`
	Min   string `json:"min,omitempty"`
	Mip   string `json:"mip,omitempty"`
	WrapU string `json:"wrap_u,omitempty"`
	WrapV string `json:"wrap_v,omitempty"`
}

func parseFilter(s string) (assets.Filter, error) {
	switch s {
	case "", "linear":
		return assets.FilterLinear, nil
	case "nearest":
		return assets.FilterNearest, nil
	}
	return 0, fmt.Errorf("filter %q", s)
}

func parseWrap(s string) (assets.Wrap, error) {
	switch s {
	case "", "repeat":
		return assets.WrapRepeat, nil
	case "clamp":
		return assets.WrapClamp, nil
	case "mirror":
		return assets.WrapMirror, nil
	}
	return 0, fmt.Errorf("wrap %q", s)
}

// Material converts the file to a baked material, with its feature keys
// derived and merged.
func (f *MaterialFile) Material() (*assets.Material, error) {
	if f.SchemaVersion != MaterialSchemaVersion {
		return nil, fmt.Errorf("%w: material schema_version %d (this binary reads %d)", assets.ErrVersion, f.SchemaVersion, MaterialSchemaVersion)
	}
	m := assets.DefaultMaterial()
	m.Name = f.Name
	if f.Surface != nil {
		s := *f.Surface
		if len(s.Nodes)+len(s.Outputs) > 0 && f.Graph != nil {
			return nil, fmt.Errorf("provide only one surface graph")
		}
		m.Surface = &s
	}
	if f.Shader != "" {
		m.Shader = f.Shader
	}
	set := func(dst *float32, v *float32) {
		if v != nil {
			*dst = *v
		}
	}
	if f.BaseColor != nil {
		m.BaseColor = *f.BaseColor
	}
	if f.Emissive != nil {
		m.Emissive = *f.Emissive
	}
	set(&m.Metallic, f.Metallic)
	set(&m.Roughness, f.Roughness)
	set(&m.NormalScale, f.NormalScale)
	set(&m.OcclusionStrength, f.OcclusionStrength)
	set(&m.AlphaCutoff, f.AlphaCutoff)
	if f.Scatter != nil {
		m.Scatter = *f.Scatter
	}
	m.Optics = f.Optics
	set(&m.Clearcoat, f.Clearcoat)
	set(&m.GlassIOR, f.GlassIOR)
	set(&m.Thickness, f.Thickness)
	if f.Absorption != nil {
		m.Absorption = *f.Absorption
	}
	set(&m.Wetness, f.Wetness)
	set(&m.Anisotropy, f.Anisotropy)
	set(&m.Sheen, f.Sheen)
	if f.Subsurface != nil {
		m.Subsurface = *f.Subsurface
	}

	m.DoubleSided = f.DoubleSided
	m.Wind = f.Wind
	switch f.AlphaMode {
	case "", "opaque":
		m.AlphaMode = assets.AlphaOpaque
	case "mask":
		m.AlphaMode = assets.AlphaMask
	case "blend":
		m.AlphaMode = assets.AlphaBlend
	default:
		return nil, fmt.Errorf("%w: alpha_mode %q", assets.ErrUnsupported, f.AlphaMode)
	}
	if f.Graph != nil {
		if err := f.Graph.apply(&m); err != nil {
			return nil, err
		}
	}
	for name, t := range f.Textures {
		slot := assets.NumTextureSlots
		for s := range assets.NumTextureSlots {
			if s.String() == name {
				slot = s
			}
		}
		if slot == assets.NumTextureSlots {
			return nil, fmt.Errorf("%w: texture slot %q", assets.ErrUnsupported, name)
		}
		var sm assets.Sampler
		var errs [5]error
		sm.Mag, errs[0] = parseFilter(t.Sampler.Mag)
		sm.Min, errs[1] = parseFilter(t.Sampler.Min)
		sm.Mip, errs[2] = parseFilter(t.Sampler.Mip)
		sm.WrapU, errs[3] = parseWrap(t.Sampler.WrapU)
		sm.WrapV, errs[4] = parseWrap(t.Sampler.WrapV)
		for _, err := range errs {
			if err != nil {
				return nil, fmt.Errorf("%w: slot %s: %v", assets.ErrUnsupported, name, err)
			}
		}
		m.Textures[slot] = assets.TextureRef{Texture: t.Texture, TexCoord: t.TexCoord, Sampler: sm}
	}
	m.Features = append(m.DerivedFeatures(), f.Features...)
	slices.Sort(m.Features)
	m.Features = slices.Compact(m.Features)
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// MaterialImporter imports .material JSON files as [assets.Material].
type MaterialImporter struct{}

// Name implements [Importer].
func (MaterialImporter) Name() string { return "material" }

// Version implements [Importer].
func (MaterialImporter) Version() int { return 2 }

// Extensions implements [Importer].
func (MaterialImporter) Extensions() []string { return []string{".material"} }

// Import implements [Importer].
func (MaterialImporter) Import(ctx context.Context, in *ImportContext) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var f MaterialFile
	// encoding/json/v2 rejects duplicate keys, which catches a badly
	// resolved merge (§7); unknown keys are typos.
	if err := json.Unmarshal(in.Source, &f, json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("%w: %s: %v", assets.ErrCorrupt, in.Path, err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m, err := f.Material()
	if err != nil {
		return err
	}
	in.Emit("", m)
	return nil
}
