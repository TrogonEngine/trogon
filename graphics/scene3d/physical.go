package scene3d

import (
	"errors"
	"math"
	"slices"

	"github.com/qmuntal/gltf"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Surface adds optional physical layers to a material. Distances are world
// units, film thickness is nanometres, anisotropy rotation is in radians.
type Surface struct {
	SpecularStrength                         *float32
	SpecularColor                            *Vec3
	FilmThicknessMin                         float32
	Clearcoat, CoatRoughness                 float32
	Transmission, IOR, Thickness, Dispersion float32
	Absorption                               Vec3
	Iridescence, FilmIOR, FilmThickness      float32
	Anisotropy, AnisotropyRotation           float32
	SheenTint                                Vec3
	SheenRoughness                           float32
}

func (m *Material) transparent() bool { return m.Blend || !m.Unlit && m.Transmission > 0 }
func (m *Material) specularTint() Vec3 {
	if m.SpecularColor != nil {
		return *m.SpecularColor
	}
	return Vec3{1, 1, 1}
}
func (m *Material) ior() float32 {
	if m.IOR == 0 {
		return 1.5
	}
	return m.IOR
}
func (m *Material) filmIOR() float32 {
	if m.FilmIOR == 0 {
		return 1.3
	}
	return m.FilmIOR
}

func (m *Material) params() gfx.MaterialParams {
	p := gfx.MaterialParams{BaseColor: m.Base, Metallic: m.Metallic, Roughness: m.Roughness, Emissive: m.Emissive, AlphaCutoff: m.AlphaCutoff, Clearcoat: m.Clearcoat, Thickness: m.Thickness, Absorption: m.Absorption, Anisotropy: m.Anisotropy}
	p.NormalScale = factor(m.NormalScale)
	p.Occlusion = factor(m.OcclusionStrength)
	if m.Transmission > 0 && !m.Unlit {
		p.GlassIOR = m.ior()
	}
	p.Optics = gfx.MaterialOptics{CoatRoughness: m.CoatRoughness, Transmission: m.Transmission, AnisotropyRotation: m.AnisotropyRotation, Film: m.Iridescence, FilmIOR: m.FilmIOR, FilmThickness: m.FilmThickness, SheenRoughness: m.SheenRoughness}
	p.Sheen = max(m.SheenTint[0], m.SheenTint[1], m.SheenTint[2])
	if p.Sheen > 0 {
		p.Optics.SheenTint = m.SheenTint.Mul(1 / p.Sheen)
	}
	if m.IOR > 0 || m.SpecularStrength != nil || m.SpecularColor != nil {
		r := (m.ior() - 1) / (m.ior() + 1)
		p.Optics.UseDielectricF0 = true
		p.Optics.DielectricF0 = m.specularTint().Mul(r * r * factor(m.SpecularStrength))
	}
	if m.Dispersion > 0 && p.GlassIOR > 1 && m.Thickness > 0 {
		p.Optics.AbbeNumber = float32(min(float64(math.MaxFloat32), 20/float64(m.Dispersion)))
	}
	return p
}

// Validate checks material factors before uploading a runtime material.
func (m *Material) Validate() error {
	if err := m.Graph.Validate(); err != nil {
		return err
	}
	if m.Graph.TextureMask() != 0 {
		var bindings atlasKey
		if err := m.graphBindings(&bindings); err != nil {
			return err
		}
	}
	if !finite(m.PointSize) || !finite(m.LineWidth) || m.PointSize < 0 || m.LineWidth < 0 || m.PointSize > 65536 || m.LineWidth > 65536 {
		return errors.New("scene3d: invalid point size or line width")
	}
	if !finite(m.Dispersion) || m.Dispersion < 0 || (m.Unlit && m.Dispersion > 0) {
		return errors.New("scene3d: invalid glass dispersion")
	}
	for _, transform := range m.Transforms {
		if transform != nil {
			for _, v := range transform.rows() {
				if !finite(v) {
					return errors.New("scene3d: invalid texture transform")
				}
			}
		}
	}
	for _, v := range []float32{factor(m.SpecularStrength), factor(m.OcclusionStrength)} {
		if !(v >= 0 && v <= 1) {
			return errors.New("scene3d: invalid map strength")
		}
	}
	for _, v := range m.specularTint() {
		if !(v >= 0 && v <= 1) {
			return errors.New("scene3d: invalid specular color")
		}
	}
	if !finite(factor(m.NormalScale)) || !finite(factor(m.CoatNormalScale)) || !(m.FilmThicknessMin >= 0 && m.FilmThicknessMin <= m.FilmThickness) {
		return errors.New("scene3d: invalid layer parameters")
	}
	p := m.params()
	if m.Metallic < 0 || m.Metallic > 1 || m.Roughness < 0 || m.Roughness > 1 || !finite(m.Roughness+m.Metallic) || m.ior() < 1 || m.ior() > 3 || m.Thickness < 0 || !p.ValidSurface() {
		return errors.New("scene3d: invalid physical material")
	}
	return nil
}

const matExt = "KHR_materials_"

var physicalExtensions = []string{"clearcoat", "transmission", "volume", "dispersion", "ior", "iridescence", "anisotropy", "sheen", "emissive_strength", "specular", "unlit"}

func physicalExtension(name string) bool {
	for _, suffix := range physicalExtensions {
		if name == matExt+suffix {
			return true
		}
	}
	return false
}

func (m *Material) readSurface(ext gltf.Extensions) error {
	for _, suffix := range physicalExtensions {
		data := ext[matExt+suffix]
		if data == nil {
			continue
		}
		var x struct {
			Dispersion                                                                                               float32
			SpecularFactor                                                                                           *float32
			SpecularColorFactor                                                                                      *Vec3
			IridescenceThicknessMinimum                                                                              float32
			ClearcoatFactor, ClearcoatRoughnessFactor, TransmissionFactor, ThicknessFactor, AttenuationDistance, Ior float32
			IridescenceFactor, IridescenceIor, IridescenceThicknessMaximum                                           float32
			AnisotropyStrength, AnisotropyRotation, SheenRoughnessFactor, EmissiveStrength                           float32
			AttenuationColor, SheenColorFactor                                                                       Vec3
		}
		x.Ior, x.IridescenceIor, x.IridescenceThicknessMaximum, x.EmissiveStrength = 1.5, 1.3, 400, 1
		x.IridescenceThicknessMinimum = 100
		x.AttenuationColor = Vec3{1, 1, 1}
		if err := unpack(data, &x); err != nil {
			return err
		}
		switch suffix {
		case "specular":
			m.SpecularStrength = x.SpecularFactor
			m.SpecularColor = x.SpecularColorFactor
		case "unlit":
			m.Unlit = true
		case "clearcoat":
			m.Clearcoat, m.CoatRoughness = x.ClearcoatFactor, x.ClearcoatRoughnessFactor
		case "transmission":
			m.Transmission = x.TransmissionFactor
		case "dispersion":
			if ext[matExt+"unlit"] != nil || ext[matExt+"pbrSpecularGlossiness"] != nil || ext[matExt+"volume"] == nil {
				return errors.New("scene3d: incompatible dispersion material")
			}
			m.Dispersion = x.Dispersion
		case "ior":
			m.IOR = x.Ior
		case "volume":
			m.Thickness = x.ThicknessFactor
			if x.AttenuationDistance > 0 {
				for i, c := range x.AttenuationColor {
					m.Absorption[i] = -float32(math.Log(float64(max(.000001, c)))) / x.AttenuationDistance
				}
			}
		case "iridescence":
			m.FilmThicknessMin = x.IridescenceThicknessMinimum
			m.Iridescence, m.FilmIOR, m.FilmThickness = x.IridescenceFactor, x.IridescenceIor, x.IridescenceThicknessMaximum
		case "anisotropy":
			m.Anisotropy, m.AnisotropyRotation = x.AnisotropyStrength, x.AnisotropyRotation
		case "sheen":
			m.SheenTint, m.SheenRoughness = x.SheenColorFactor, x.SheenRoughnessFactor
		case "emissive_strength":
			m.Emissive = m.Emissive.Mul(x.EmissiveStrength)
		}
	}
	return m.Validate()
}

func addExtension(doc *gltf.Document, key string) {
	if !slices.Contains(doc.ExtensionsUsed, key) {
		doc.ExtensionsUsed = append(doc.ExtensionsUsed, key)
	}
}
func (m *Material) writeSurface(doc *gltf.Document, mat *gltf.Material) {
	add := func(ext string, values map[string]any) {
		key := matExt + ext
		if mat.Extensions == nil {
			mat.Extensions = gltf.Extensions{}
		}
		mat.Extensions[key] = values
		addExtension(doc, key)
	}
	if m.Unlit {
		add("unlit", map[string]any{})
	}
	if m.SpecularStrength != nil || m.SpecularColor != nil {
		add("specular", map[string]any{"specularFactor": factor(m.SpecularStrength), "specularColorFactor": m.specularTint()})
	}
	if m.Clearcoat > 0 || m.CoatRoughness != 0 {
		add("clearcoat", map[string]any{"clearcoatFactor": m.Clearcoat, "clearcoatRoughnessFactor": m.CoatRoughness})
	}
	if m.Transmission > 0 {
		add("transmission", map[string]any{"transmissionFactor": m.Transmission})
	}
	if m.IOR > 0 {
		add("ior", map[string]any{"ior": m.IOR})
	}
	if m.Dispersion > 0 {
		add("dispersion", map[string]any{"dispersion": m.Dispersion})
	}
	if m.Thickness > 0 || m.Absorption != (Vec3{}) || m.Dispersion > 0 {
		var tint Vec3
		for i, c := range m.Absorption {
			tint[i] = float32(math.Exp(-float64(c)))
		}
		add("volume", map[string]any{"thicknessFactor": m.Thickness, "attenuationColor": tint, "attenuationDistance": 1})
	}
	if m.Iridescence > 0 || m.FilmThickness > 0 {
		add("iridescence", map[string]any{"iridescenceFactor": m.Iridescence, "iridescenceIor": m.filmIOR(), "iridescenceThicknessMinimum": m.FilmThicknessMin, "iridescenceThicknessMaximum": m.FilmThickness})
	}
	if m.Anisotropy != 0 {
		angle := m.AnisotropyRotation
		if m.Anisotropy < 0 {
			angle += math.Pi / 2
		}
		add("anisotropy", map[string]any{"anisotropyStrength": max(m.Anisotropy, -m.Anisotropy), "anisotropyRotation": angle})
	}
	if m.SheenTint != (Vec3{}) || m.SheenRoughness != 0 {
		add("sheen", map[string]any{"sheenColorFactor": m.SheenTint, "sheenRoughnessFactor": m.SheenRoughness})
	}
	if power := max(m.Emissive[0], m.Emissive[1], m.Emissive[2]); power > 1 {
		for i := range mat.EmissiveFactor {
			mat.EmissiveFactor[i] /= float64(power)
		}
		add("emissive_strength", map[string]any{"emissiveStrength": power})
	}
}
