package bake

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/qmuntal/gltf"

	"github.com/trogonengine/core/contracts/assets"
)

// materialExtensions bakes the KHR_materials_* extensions the material
// format has a place for and warns about the rest:
//
//	KHR_materials_emissive_strength  multiplies Emissive (read by material)
//	KHR_materials_clearcoat          clearcoatFactor -> Clearcoat, a smooth
//	                                 coat; its textures and roughness are
//	                                 dropped with a warning
//	KHR_materials_transmission       with KHR_materials_ior -> GlassIOR (1.5
//	                                 without it), which the renderer draws
//	                                 in the blended pass only, so an opaque
//	                                 material becomes blended. Partial or
//	                                 textured transmission bakes as full,
//	                                 with a warning; a masked material keeps
//	                                 its mask and drops it.
func (im *gltfImport) materialExtensions(m *gltf.Material, out *assets.Material) {
	name := fmt.Sprintf("material %q", m.Name)
	read := func(ext string, v any) bool {
		raw, ok := m.Extensions[ext]
		if !ok {
			return false
		}
		if b, isRaw := raw.(json.RawMessage); isRaw && json.Unmarshal(b, v) == nil {
			return true
		}
		im.warn(name, "%s: unreadable %s", name, ext)
		return false
	}
	var coat struct {
		Factor           float64          `json:"clearcoatFactor"`
		Roughness        float64          `json:"clearcoatRoughnessFactor"`
		Texture          *json.RawMessage `json:"clearcoatTexture"`
		RoughnessTexture *json.RawMessage `json:"clearcoatRoughnessTexture"`
		NormalTexture    *json.RawMessage `json:"clearcoatNormalTexture"`
	}
	if read("KHR_materials_clearcoat", &coat) {
		out.Clearcoat = float32(min(max(coat.Factor, 0), 1))
		if coat.Roughness != 0 || coat.Texture != nil || coat.RoughnessTexture != nil || coat.NormalTexture != nil {
			im.report(MaterialExtension, name, "Bake the coat's textures and roughness into core material channels.",
				"%s: KHR_materials_clearcoat baked as a smooth coat of strength %v; its roughness and textures are ignored", name, out.Clearcoat)
		}
	}
	var trans struct {
		Factor  float64          `json:"transmissionFactor"`
		Texture *json.RawMessage `json:"transmissionTexture"`
	}
	ior := struct {
		IOR float64 `json:"ior"`
	}{1.5}
	hasIOR := read("KHR_materials_ior", &ior)
	usedIOR := false
	if read("KHR_materials_transmission", &trans) && trans.Factor > 0 {
		if out.AlphaMode == assets.AlphaMask {
			im.report(MaterialExtension, name, "Use alpha mode BLEND or OPAQUE for transmissive materials.",
				"%s: KHR_materials_transmission ignored: glass is drawn blended, and the material is alpha-masked", name)
		} else {
			usedIOR = hasIOR
			out.AlphaMode = assets.AlphaBlend
			out.GlassIOR = float32(min(max(ior.IOR, 1), 3))
			if ior.IOR < 1 || ior.IOR > 3 {
				im.warn(name, "%s: KHR_materials_ior %v clamped to %v", name, ior.IOR, out.GlassIOR)
			}
			if trans.Factor < 1 || trans.Texture != nil {
				im.report(MaterialExtension, name, "Use a transmission factor of 1 without a texture, or alpha blending for partial see-through.",
					"%s: KHR_materials_transmission factor %v baked as full transmission; its texture is ignored", name, trans.Factor)
			}
		}
	}
	for _, ext := range slices.Sorted(maps.Keys(m.Extensions)) {
		switch {
		case ext == "KHR_materials_emissive_strength", ext == "KHR_materials_clearcoat", ext == "KHR_materials_transmission":
		case ext == "KHR_materials_ior" && usedIOR:
		default:
			im.report(MaterialExtension, name, "Bake the effect into core material channels.", "%s: extension %s ignored", name, ext)
		}
	}
}
