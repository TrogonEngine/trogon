package bake

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/qmuntal/gltf"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// The nodes of filmGraph that hold the film's factors.
const (
	filmStrength = 2
	filmThinnest = 5
	filmThickest = 6
)

// filmGraph varies a thin film by the green and the blue channel of the
// occlusion texture.
func filmGraph(strength, thickness bool) *gfx.SurfaceGraph {
	g := &gfx.SurfaceGraph{Nodes: []gfx.PixelNode{{Op: "mask_g"}, {Op: "parameter"}, {Op: "multiply", Inputs: []int{1, 2}},
		{Op: "mask_b"}, {Op: "parameter"}, {Op: "parameter"}, {Op: "mix", Inputs: []int{5, 6, 4}}}, Outputs: map[string]int{}}
	if strength {
		g.Outputs["film"] = 3
	}
	if thickness {
		g.Outputs["film_thickness"] = 7
	}
	return g
}

// materialExtensions keeps the constants supported by the layered lit
// shader. bindLinear packs compatible scalar maps into the linear textures.
func (im *gltfImport) materialExtensions(m *gltf.Material, out *assets.Material) error {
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
		Factor        float64          `json:"clearcoatFactor"`
		Roughness     float64          `json:"clearcoatRoughnessFactor"`
		NormalTexture *json.RawMessage `json:"clearcoatNormalTexture"`
	}
	if read("KHR_materials_clearcoat", &coat) {
		if coat.Factor < 0 || coat.Factor > 1 || coat.Roughness < 0 || coat.Roughness > 1 {
			return corrupt("invalid clearcoat factors")
		}
		out.Clearcoat = float32(coat.Factor)
		out.Optics.CoatRoughness = float32(coat.Roughness)
		if coat.NormalTexture != nil {
			im.report(MaterialExtension, name, "Use the main tangent-space normal map.", "%s: clearcoat normal texture ignored", name)
		}
	}
	var trans struct {
		Factor float64 `json:"transmissionFactor"`
	}
	ior := struct {
		IOR float64 `json:"ior"`
	}{1.5}
	hasIOR := read("KHR_materials_ior", &ior)
	spec := struct {
		Factor       float64          `json:"specularFactor"`
		Color        []float64        `json:"specularColorFactor"`
		ColorTexture *json.RawMessage `json:"specularColorTexture"`
	}{Factor: 1, Color: []float64{1, 1, 1}}
	hasSpec := read("KHR_materials_specular", &spec)
	if hasSpec || hasIOR {
		if len(spec.Color) != 3 || spec.Factor < 0 || spec.Factor > 1 || ior.IOR < 0 || (ior.IOR > 0 && ior.IOR < 1) {
			return corrupt("invalid dielectric factors")
		}
		// Dielectric reflectance at normal incidence, before metallic mixing.
		r := (ior.IOR - 1) / (ior.IOR + 1)
		out.Optics.UseDielectricF0 = true
		for i, c := range spec.Color {
			if c < 0 {
				return corrupt("invalid specularColorFactor")
			}
			// The colour may exceed 1, the reflectance may not.
			out.Optics.DielectricF0[i] = float32(min(r*r*c, 1) * spec.Factor)
		}
		if spec.ColorTexture != nil {
			im.warn(name, "%s: specular textures ignored", name)
		}
	}
	hasTrans := read("KHR_materials_transmission", &trans)
	if hasTrans && (trans.Factor < 0 || trans.Factor > 1) {
		return corrupt("invalid transmissionFactor")
	}
	if hasTrans && trans.Factor > 0 {
		if out.AlphaMode == assets.AlphaMask {
			im.report(MaterialExtension, name, "Use alpha mode BLEND or OPAQUE for transmissive materials.",
				"%s: KHR_materials_transmission ignored: glass is drawn blended, and the material is alpha-masked", name)
		} else {
			out.Optics.Transmission = float32(trans.Factor)
			out.AlphaMode = assets.AlphaBlend
			out.GlassIOR = float32(min(max(ior.IOR, 1), 3))
			if ior.IOR < 1 || ior.IOR > 3 {
				im.warn(name, "%s: KHR_materials_ior %v clamped to %v", name, ior.IOR, out.GlassIOR)
			}
		}
	}
	var anis struct {
		Strength float64          `json:"anisotropyStrength"`
		Rotation float64          `json:"anisotropyRotation"`
		Texture  *json.RawMessage `json:"anisotropyTexture"`
	}
	if read("KHR_materials_anisotropy", &anis) {
		if anis.Strength < 0 || anis.Strength > 1 {
			return corrupt("invalid anisotropyStrength")
		}
		out.Anisotropy = float32(anis.Strength)
		out.Optics.AnisotropyRotation = float32(math.Remainder(anis.Rotation, 2*math.Pi))
		if anis.Texture != nil {
			im.warn(name, "%s: anisotropy texture ignored", name)
		}
	}
	var sheen struct {
		Color            []float64        `json:"sheenColorFactor"`
		Roughness        float64          `json:"sheenRoughnessFactor"`
		Texture          *json.RawMessage `json:"sheenColorTexture"`
		RoughnessTexture *json.RawMessage `json:"sheenRoughnessTexture"`
	}
	if read("KHR_materials_sheen", &sheen) {
		if sheen.Color != nil && len(sheen.Color) != 3 || sheen.Roughness < 0 || sheen.Roughness > 1 {
			return corrupt("invalid sheen factors")
		}
		for _, v := range sheen.Color {
			if v < 0 || v > 1 {
				return corrupt("invalid sheenColorFactor")
			}
			out.Sheen = max(out.Sheen, float32(v))
		}
		out.Optics.SheenRoughness = float32(sheen.Roughness)
		if out.Sheen > 0 {
			for i, c := range sheen.Color {
				out.Optics.SheenTint[i] = float32(c) / out.Sheen
			}
		}
		if sheen.Texture != nil || sheen.RoughnessTexture != nil {
			im.warn(name, "%s: sheen textures ignored", name)
		}
	}
	volume := struct {
		Thickness float64   `json:"thicknessFactor"`
		Distance  *float64  `json:"attenuationDistance"`
		Color     []float64 `json:"attenuationColor"`
	}{Color: []float64{1, 1, 1}}
	if read("KHR_materials_volume", &volume) {
		if len(volume.Color) != 3 || volume.Thickness < 0 || volume.Distance != nil && *volume.Distance <= 0 {
			return corrupt("invalid volume factors")
		}
		out.Thickness = float32(volume.Thickness * im.s.Scale)
		out.Optics.SolidGlass = out.GlassIOR > 0 && volume.Thickness > 0
		for i, v := range volume.Color {
			if v < 0 || v > 1 {
				return corrupt("invalid attenuationColor")
			}
			if volume.Distance != nil {
				if v == 0 {
					out.Absorption[i] = 1e6
				} else {
					out.Absorption[i] = float32(min(1e6, -math.Log(v)/(*volume.Distance*im.s.Scale)))
				}
			}
		}
	}
	var dispersion struct {
		Strength float64 `json:"dispersion"`
	}
	if read("KHR_materials_dispersion", &dispersion) && dispersion.Strength != 0 {
		if dispersion.Strength < 0 {
			return corrupt("invalid glass dispersion")
		}
		if out.Optics.SolidGlass {
			// glTF stores 20/Vd. The engine uses the glass catalogue value.
			out.Optics.AbbeNumber = float32(20 / dispersion.Strength)
			if out.Optics.AbbeNumber == 0 || math.IsInf(float64(out.Optics.AbbeNumber), 0) {
				return corrupt("glass dispersion outside supported precision")
			}
		} else {
			im.warn(name, "%s: KHR_materials_dispersion needs a transmissive volume", name)
		}
	}
	film := struct {
		Factor           float64          `json:"iridescenceFactor"`
		IOR              float64          `json:"iridescenceIor"`
		Thinnest         float64          `json:"iridescenceThicknessMinimum"`
		Thickness        float64          `json:"iridescenceThicknessMaximum"`
		Texture          *json.RawMessage `json:"iridescenceTexture"`
		ThicknessTexture *json.RawMessage `json:"iridescenceThicknessTexture"`
	}{IOR: 1.3, Thinnest: 100, Thickness: 400}
	if read("KHR_materials_iridescence", &film) && film.Factor != 0 {
		if film.Factor < 0 || film.Factor > 1 || film.IOR < 1 || film.Thickness < 0 || film.Thinnest < 0 {
			return corrupt("invalid iridescence factors")
		}
		// Without a thickness texture, glTF uses the maximum everywhere.
		out.Optics.Film = float32(film.Factor)
		out.Optics.FilmIOR = float32(min(film.IOR, 3))
		out.Optics.FilmThickness = float32(min(film.Thickness, 10000))
		if film.IOR > 3 || film.Thickness > 10000 {
			im.warn(name, "%s: iridescence clamped to an IOR of %v and %v nm", name, out.Optics.FilmIOR, out.Optics.FilmThickness)
		}
		if g := out.Surface; g != nil {
			g.Nodes[filmStrength-1].Value = out.Optics.Film
			g.Nodes[filmThinnest-1].Value = float32(min(film.Thinnest, 10000))
			g.Nodes[filmThickest-1].Value = out.Optics.FilmThickness
		} else if film.Texture != nil || film.ThicknessTexture != nil {
			im.report(MaterialExtension, name, "Bake the coat and the specular weight into factors, or use the occlusion map's UV set and sampler.",
				"%s: iridescence textures ignored: the material's other maps leave them no room", name)
		}
	} else {
		out.Surface = nil // a map of a film that is off
	}
	for _, ext := range slices.Sorted(maps.Keys(m.Extensions)) {
		switch {
		case ext == "KHR_materials_anisotropy", ext == "KHR_materials_sheen", ext == "KHR_materials_volume":
		case ext == "KHR_materials_emissive_strength", ext == "KHR_materials_clearcoat", ext == "KHR_materials_transmission":
		case ext == "KHR_materials_ior", ext == "KHR_materials_specular", ext == "KHR_materials_dispersion", ext == "KHR_materials_iridescence":
		default:
			im.report(MaterialExtension, name, "Bake the effect into core material channels.", "%s: extension %s ignored", name, ext)
		}
	}
	return nil
}
