package assets

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// MaterialFormatVersion is the version of the baked material format.
const MaterialFormatVersion = 1

// ChunkMaterial holds a whole material.
var ChunkMaterial = TagOf("MATL")

// ShaderPBR is the shader name of the engine's metallic-roughness PBR
// material, the default for imported materials.
const ShaderPBR = "pbr"

// AlphaMode is how a material's alpha is used, as in glTF.
type AlphaMode uint8

// Alpha modes.
const (
	AlphaOpaque AlphaMode = iota
	AlphaMask             // alpha-tested against AlphaCutoff
	AlphaBlend            // blended, drawn in the transparent pass
	numAlphaModes
)

func (m AlphaMode) String() string {
	switch m {
	case AlphaOpaque:
		return "opaque"
	case AlphaMask:
		return "mask"
	case AlphaBlend:
		return "blend"
	}
	return fmt.Sprintf("AlphaMode(%d)", uint8(m))
}

// TextureSlot names one texture input of the PBR material.
type TextureSlot uint8

// Texture slots of the PBR material.
const (
	SlotBaseColor         TextureSlot = iota // sRGB; RGBA multiplies BaseColor
	SlotMetallicRoughness                    // linear; G roughness, B metallic (glTF)
	SlotNormal                               // linear tangent-space normal map
	SlotOcclusion                            // linear; R occlusion
	SlotEmissive                             // sRGB; RGB multiplies Emissive
	NumTextureSlots
)

func (s TextureSlot) String() string {
	switch s {
	case SlotBaseColor:
		return "base_color"
	case SlotMetallicRoughness:
		return "metallic_roughness"
	case SlotNormal:
		return "normal"
	case SlotOcclusion:
		return "occlusion"
	case SlotEmissive:
		return "emissive"
	}
	return fmt.Sprintf("TextureSlot(%d)", uint8(s))
}

// feature returns the shader feature key a bound slot switches on.
func (s TextureSlot) feature() string {
	return strings.ToUpper(s.String()) + "_MAP"
}

// Filter is a texture filter.
type Filter uint8

// Filters.
const (
	FilterLinear Filter = iota
	FilterNearest
)

// Wrap is a texture address mode.
type Wrap uint8

// Address modes.
const (
	WrapRepeat Wrap = iota
	WrapClamp
	WrapMirror
)

// Sampler is how a material samples one texture.
type Sampler struct {
	Mag, Min, Mip Filter
	WrapU, WrapV  Wrap
}

// TextureRef binds a texture to a material slot.
type TextureRef struct {
	Texture  GUID // zero: the slot is unbound
	TexCoord uint8
	Sampler  Sampler
}

// Material is a baked material asset (§6): it names a shader, its feature
// keys and its parameter values, and refers to its textures by GUID. The
// renderer owns the shading: feature keys select the pipeline variant and
// the parameters pack into the group-2 uniform block.
//
// Colours are linear. Emissive is in linear units and may exceed 1.
type Material struct {
	Optics  gfx.MaterialOptics
	Surface *gfx.SurfaceGraph
	Name    string
	Shader  string // ShaderPBR unless authored otherwise
	// Features are the shader feature keys, sorted and unique. Bake fills
	// them with [Material.DerivedFeatures] plus any authored extras.
	Features          []string
	BaseColor         [4]float32
	Metallic          float32
	Roughness         float32
	Emissive          [3]float32
	NormalScale       float32
	OcclusionStrength float32
	AlphaMode         AlphaMode
	AlphaCutoff       float32
	Scatter           [3]float32
	Clearcoat         float32 // 0 disables the smooth dielectric coating
	GlassIOR          float32 // 0 disables refraction
	Thickness         float32
	Absorption        [3]float32
	Wetness           float32
	Anisotropy        float32
	Sheen             float32
	Subsurface        [3]float32
	DoubleSided       bool
	Textures          [NumTextureSlots]TextureRef
	Wind              gfx.WindBend
}

// Kind returns [KindMaterial].
func (*Material) Kind() Kind { return KindMaterial }

// DefaultMaterial returns glTF's default material: white, metallic 1,
// roughness 1, opaque. Imported materials start from it, so a glTF material
// that leaves a factor out gets glTF's default for it.
func DefaultMaterial() Material {
	return Material{
		Shader:            ShaderPBR,
		BaseColor:         [4]float32{1, 1, 1, 1},
		Metallic:          1,
		Roughness:         1,
		NormalScale:       1,
		OcclusionStrength: 1,
		AlphaCutoff:       0.5,
	}
}

// Feature keys derived from a material's parameters.
const (
	FeatureAlphaMask   = "ALPHA_MASK"
	FeatureAlphaBlend  = "ALPHA_BLEND"
	FeatureDoubleSided = "DOUBLE_SIDED"
	FeatureUnlit       = "UNLIT"
)

// DerivedFeatures returns the feature keys that follow from m's bound
// slots and modes, sorted: "<SLOT>_MAP" for each bound texture slot (such
// as "BASE_COLOR_MAP" and "NORMAL_MAP"), ALPHA_MASK or ALPHA_BLEND, and
// DOUBLE_SIDED.
func (m *Material) DerivedFeatures() []string {
	var f []string
	for s := range NumTextureSlots {
		if !m.Textures[s].Texture.IsZero() {
			f = append(f, s.feature())
		}
	}
	switch m.AlphaMode {
	case AlphaMask:
		f = append(f, FeatureAlphaMask)
	case AlphaBlend:
		f = append(f, FeatureAlphaBlend)
	}
	if m.DoubleSided {
		f = append(f, FeatureDoubleSided)
	}
	slices.Sort(f)
	return f
}

// Validate checks the material's enums, feature list and values.
func (m *Material) Validate() error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: material %q: %s", ErrCorrupt, m.Name, fmt.Sprintf(format, args...))
	}
	if err := m.Surface.Validate(); err != nil {
		return bad("%v", err)
	}
	if m.Surface != nil && m.Shader != ShaderPBR {
		return bad("pixel graph requires PBR")
	}
	if m.Shader == "" {
		return bad("no shader")
	}
	if m.AlphaMode >= numAlphaModes {
		return bad("alpha mode %d", m.AlphaMode)
	}
	if m.Optics.Strand || m.Optics.IrisDepth != 0 {
		if m.Shader != ShaderPBR || m.GlassIOR != 0 || slices.Contains(m.Features, FeatureUnlit) {
			return bad("strand and iris optics require lit PBR without glass")
		}
	}
	for _, strength := range m.Scatter {
		if !(strength >= 0 && strength <= 1) {
			return bad("scatter must be in [0,1]")
		}
	}
	if !(gfx.MaterialParams{Thickness: m.Thickness, GlassIOR: m.GlassIOR, Optics: m.Optics,
		Absorption: m.Absorption,
		Wetness:    m.Wetness,
		Anisotropy: m.Anisotropy,
		Sheen:      m.Sheen,
		Subsurface: m.Subsurface,
	}).ValidSurface() {
		return bad("invalid surface parameters")
	}
	for _, v := range [...]float32{m.Wind.Sway, m.Wind.Bend, m.Wind.Flutter, m.Wind.Push} {
		if !(v >= 0 && v <= 100) {
			return bad("wind must be in [0,100]")
		}
	}
	if !(m.Clearcoat >= 0 && m.Clearcoat <= 1) {
		return bad("clearcoat must be in [0,1]")
	}
	if m.GlassIOR != 0 && (m.AlphaMode != AlphaBlend || !(m.GlassIOR >= 1 && m.GlassIOR <= 3)) {
		return bad("glass IOR requires blend mode and a value in [1,3]")
	}
	if !slices.IsSorted(m.Features) || len(slices.Compact(slices.Clone(m.Features))) != len(m.Features) {
		return bad("features are not sorted and unique")
	}
	for _, f := range m.Features {
		if f == "" || strings.ContainsFunc(f, func(r rune) bool { return !(r == '_' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') }) {
			return bad("feature key %q is not UPPER_SNAKE_CASE", f)
		}
	}
	for s, t := range m.Textures {
		sm := t.Sampler
		if sm.Mag > FilterNearest || sm.Min > FilterNearest || sm.Mip > FilterNearest || sm.WrapU > WrapMirror || sm.WrapV > WrapMirror {
			return bad("slot %s has a bad sampler", TextureSlot(s))
		}
		if t.TexCoord > 1 {
			return bad("slot %s uses UV set %d; baked meshes carry UV0 and UV1 only", TextureSlot(s), t.TexCoord)
		}
	}
	vals := []float32{m.Metallic, m.Roughness, m.NormalScale, m.OcclusionStrength, m.AlphaCutoff}
	vals = append(append(vals, m.BaseColor[:]...), m.Emissive[:]...)
	for _, v := range vals {
		if v != v || v > 3.4e38 || v < -3.4e38 {
			return bad("NaN or infinite parameter")
		}
	}
	return nil
}

// EncodeMaterial returns the bake container of m under guid.
func EncodeMaterial(guid GUID, m *Material) []byte {
	var e enc
	e.str(m.Name)
	e.str(m.Shader)
	e.u32(uint32(len(m.Features)))
	for _, f := range m.Features {
		e.str(f)
	}
	for _, v := range m.BaseColor {
		e.f32(v)
	}
	e.f32(m.Metallic)
	e.f32(m.Roughness)
	for _, v := range m.Emissive {
		e.f32(v)
	}
	e.f32(m.NormalScale)
	e.f32(m.OcclusionStrength)
	e.u8(uint8(m.AlphaMode))
	e.f32(m.AlphaCutoff)
	for _, strength := range m.Scatter {
		e.f32(strength)
	}
	e.f32(m.Clearcoat)
	e.f32(m.GlassIOR)
	e.f32(m.Thickness)
	for _, v := range m.Absorption {
		e.f32(v)
	}
	e.f32(m.Wetness)
	e.f32(m.Anisotropy)
	e.f32(m.Sheen)
	for _, v := range m.Subsurface {
		e.f32(v)
	}

	o := m.Optics
	e.bool(o.UseDielectricF0)
	for _, v := range o.DielectricF0 {
		e.f32(v)
	}
	for _, v := range o.SheenTint {
		e.f32(v)
	}
	e.f32(o.SheenRoughness)
	e.f32(o.CoatRoughness)
	e.f32(o.AnisotropyRotation)
	e.f32(o.Transmission)
	e.bool(o.PackedCoat)
	e.bool(o.PackedGlass)
	e.bool(m.DoubleSided)
	e.u8(uint8(NumTextureSlots))
	for _, t := range m.Textures {
		e.guid(t.Texture)
		e.u8(t.TexCoord)
		s := t.Sampler
		e.u8(uint8(s.Mag))
		e.u8(uint8(s.Min))
		e.u8(uint8(s.Mip))
		e.u8(uint8(s.WrapU))
		e.u8(uint8(s.WrapV))
	}
	c := &Container{Kind: KindMaterial, FormatVersion: MaterialFormatVersion, GUID: guid}
	c.Add(ChunkMaterial, e.b)
	var spectrum enc
	for _, curve := range []*gfx.Spectrum{o.ReflectanceSpectrum, o.EmissionSpectrum, o.AbsorptionSpectrum, o.IORSpectrum} {
		spectrum.bool(curve != nil)
		if curve != nil {
			for _, x := range curve {
				spectrum.f32(x)
			}
		}
	}
	spectrum.bool(o.Conductor != nil)
	if o.Conductor != nil {
		for _, curve := range [2]gfx.Spectrum{o.Conductor.N, o.Conductor.K} {
			for _, x := range curve {
				spectrum.f32(x)
			}
		}
	}
	if len(spectrum.b) > 5 {
		c.Add(TagOf("SPEC"), spectrum.b)
	}
	if o.Strand || o.IrisDepth > 0 {
		var layers enc
		layers.bool(o.Strand)
		layers.f32(o.IrisDepth)
		layers.f32(o.StrandShadow)
		c.Add(TagOf("CHAR"), layers.b)
	}
	if o.SolidGlass || o.AbbeNumber != 0 {
		var glass enc
		glass.bool(o.SolidGlass)
		glass.f32(o.AbbeNumber)
		c.Add(TagOf("GLAS"), glass.b)
	}
	if o.Film != 0 || o.FilmIOR != 0 || o.FilmThickness != 0 {
		var film enc
		film.f32(o.Film)
		film.f32(o.FilmIOR)
		film.f32(o.FilmThickness)
		c.Add(TagOf("FILM"), film.b)
	}
	if w := m.Wind; w != (gfx.WindBend{}) {
		var wind enc
		for _, v := range [...]float32{w.Sway, w.Bend, w.Flutter, w.Push} {
			wind.f32(v)
		}
		c.Add(TagOf("WIND"), wind.b)
	}
	if m.Surface != nil {
		raw, err := json.Marshal(m.Surface, json.Deterministic(true))
		if err != nil {
			return nil
		}
		c.Add(TagOf("SURF"), raw)
	}
	return c.Encode()
}

// DecodeMaterial decodes a material container and validates the material.
func DecodeMaterial(b []byte, lim Limits) (GUID, *Material, error) {
	c, err := decodeKind(b, lim, KindMaterial, MaterialFormatVersion)
	if err != nil {
		return GUID{}, nil, err
	}
	m, err := materialFromContainer(c, lim)
	return c.GUID, m, err
}

func materialFromContainer(c *Container, lim Limits) (*Material, error) {
	data, err := c.MustChunk(ChunkMaterial)
	if err != nil {
		return nil, err
	}
	d := dec{b: data, maxStr: lim.MaxStringBytes}
	m := &Material{Name: d.str(), Shader: d.str()}
	n := d.count("features", 256, 4)
	m.Features = make([]string, n)
	for i := range m.Features {
		m.Features[i] = d.str()
	}
	for i := range m.BaseColor {
		m.BaseColor[i] = d.f32()
	}
	m.Metallic, m.Roughness = d.f32(), d.f32()
	for i := range m.Emissive {
		m.Emissive[i] = d.f32()
	}
	m.NormalScale, m.OcclusionStrength = d.f32(), d.f32()
	m.AlphaMode = AlphaMode(d.u8())
	m.AlphaCutoff = d.f32()
	for i := range m.Scatter {
		m.Scatter[i] = d.f32()
	}
	m.Clearcoat, m.GlassIOR = d.f32(), d.f32()
	m.Thickness = d.f32()
	for i := range m.Absorption {
		m.Absorption[i] = d.f32()
	}
	m.Wetness = d.f32()
	m.Anisotropy = d.f32()
	m.Sheen = d.f32()
	for i := range m.Subsurface {
		m.Subsurface[i] = d.f32()
	}
	o := &m.Optics
	o.UseDielectricF0 = d.bool()
	for i := range o.DielectricF0 {
		o.DielectricF0[i] = d.f32()
	}
	for i := range o.SheenTint {
		o.SheenTint[i] = d.f32()
	}
	o.SheenRoughness = d.f32()
	o.CoatRoughness = d.f32()
	o.AnisotropyRotation = d.f32()
	o.Transmission = d.f32()
	o.PackedCoat = d.bool()
	o.PackedGlass = d.bool()
	m.DoubleSided = d.bool()
	if slots := d.u8(); d.err == nil && slots != uint8(NumTextureSlots) {
		d.fail("%d texture slots, want %d", slots, NumTextureSlots)
	}
	for i := range m.Textures {
		t := &m.Textures[i]
		t.Texture = d.guid()
		t.TexCoord = d.u8()
		t.Sampler = Sampler{Mag: Filter(d.u8()), Min: Filter(d.u8()), Mip: Filter(d.u8()), WrapU: Wrap(d.u8()), WrapV: Wrap(d.u8())}
	}
	d.end()
	if d.err != nil {
		return nil, d.err
	}
	if raw, ok := c.Chunk(TagOf("SPEC")); ok {
		spectrum := dec{b: raw}
		for _, curve := range []**gfx.Spectrum{&o.ReflectanceSpectrum, &o.EmissionSpectrum, &o.AbsorptionSpectrum, &o.IORSpectrum} {
			if spectrum.bool() {
				s := new(gfx.Spectrum)
				for i := range s {
					s[i] = spectrum.f32()
				}
				*curve = s
			}
		}
		if spectrum.bool() {
			o.Conductor = new(gfx.ConductorSpectrum)
			for _, curve := range []*gfx.Spectrum{&o.Conductor.N, &o.Conductor.K} {
				for i := range curve {
					curve[i] = spectrum.f32()
				}
			}
		}
		spectrum.end()
		if spectrum.err != nil {
			return nil, spectrum.err
		}
	}
	if raw, ok := c.Chunk(TagOf("CHAR")); ok {
		layers := dec{b: raw}
		o.Strand = layers.bool()
		o.IrisDepth = layers.f32()
		o.StrandShadow = layers.f32()
		layers.end()
		if layers.err != nil {
			return nil, layers.err
		}
	}
	if raw, ok := c.Chunk(TagOf("GLAS")); ok {
		glass := dec{b: raw}
		o.SolidGlass = glass.bool()
		o.AbbeNumber = glass.f32()
		glass.end()
		if glass.err != nil {
			return nil, glass.err
		}
	}
	if raw, ok := c.Chunk(TagOf("FILM")); ok {
		film := dec{b: raw}
		o.Film = film.f32()
		o.FilmIOR = film.f32()
		o.FilmThickness = film.f32()
		film.end()
		if film.err != nil {
			return nil, film.err
		}
	}
	if raw, ok := c.Chunk(TagOf("WIND")); ok {
		wind := dec{b: raw}
		m.Wind = gfx.WindBend{Sway: wind.f32(), Bend: wind.f32(), Flutter: wind.f32(), Push: wind.f32()}
		wind.end()
		if wind.err != nil {
			return nil, wind.err
		}
	}
	if raw, ok := c.Chunk(TagOf("SURF")); ok {
		if len(raw) > 65536 {
			return nil, fmt.Errorf("%w: oversized surface", ErrCorrupt)
		}
		m.Surface = new(gfx.SurfaceGraph)
		if err := json.Unmarshal(raw, m.Surface, json.RejectUnknownMembers(true)); err != nil {
			return nil, fmt.Errorf("%w: surface: %v", ErrCorrupt, err)
		}
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return m, nil
}

// Dependencies returns the GUIDs of the textures m uses, in slot order.
func (m *Material) Dependencies() []GUID {
	var out []GUID
	for _, t := range m.Textures {
		if !t.Texture.IsZero() && !slices.Contains(out, t.Texture) {
			out = append(out, t.Texture)
		}
	}
	return out
}
