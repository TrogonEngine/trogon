package gfx

import (
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
)

// MaterialID names a material made with [Renderer.CreateMaterial]. 0 is the
// default material.
type MaterialID uint64

// ProbeID names a room probe made with [Renderer.CreateProbe].
type ProbeID uint64

// AlphaMode is how a material uses its alpha.
type AlphaMode uint8

// Alpha modes for runtime meshes.
const (
	AlphaOpaque AlphaMode = iota
	AlphaMask             // discard below AlphaCutoff
	AlphaBlend            // straight alpha, per-view back-to-front order
)

// Spectrum samples 400–700 nm at 20 nm intervals, in increasing order.
type Spectrum [16]float32

func (s *Spectrum) within(lo, hi float32) bool {
	if s != nil {
		for _, v := range s {
			if !(v >= lo && v <= hi) {
				return false
			}
		}
	}
	return true
}

// MaterialOptics holds optical parameters shared by the baker
// and the lit pass. The zero value retains the default PBR appearance.
type MaterialOptics struct {
	// Conductor supplies the metal's optical constants in spectral captures.
	Conductor *ConductorSpectrum `json:"conductor,omitempty"`
	// Spectral factors multiply the usual albedo and emissive inputs.
	// Glass curves override RGB absorption and the Abbe approximation.
	ReflectanceSpectrum *Spectrum  `json:"reflectance_spectrum,omitempty"`
	EmissionSpectrum    *Spectrum  `json:"emission_spectrum,omitempty"`
	AbsorptionSpectrum  *Spectrum  `json:"absorption_spectrum,omitempty"`
	IORSpectrum         *Spectrum  `json:"ior_spectrum,omitempty"`
	UseDielectricF0     bool       `json:"use_dielectric_f0,omitempty"`
	DielectricF0        mgl32.Vec3 `json:"dielectric_f0,omitempty"` // RGB reflectance at normal incidence
	SheenTint           mgl32.Vec3 `json:"sheen_tint,omitempty"`    // normalized hue, zero follows base colour
	SheenRoughness      float32    `json:"sheen_roughness,omitempty"`
	CoatRoughness       float32    `json:"coat_roughness,omitempty"`
	AnisotropyRotation  float32    `json:"anisotropy_rotation,omitempty"` // radians about the normal
	Transmission        float32    `json:"transmission,omitempty"`        // fraction for glass, zero uses full transmission
	AbbeNumber          float32    `json:"abbe_number,omitempty"`         // Vd for spectral glass, zero disables dispersion
	SolidGlass          bool       `json:"solid_glass,omitempty"`         // trace the exit face of a closed volume in reference captures
	PackedCoat          bool       `json:"packed_coat,omitempty"`         // occlusion G coat, B coat roughness, A specular weight
	PackedGlass         bool       `json:"packed_glass,omitempty"`        // metallic-roughness R transmission, A thickness
	Strand              bool       `json:"strand,omitempty"`              // hair fibre, tangent points from root to tip
	IrisDepth           float32    `json:"iris_depth,omitempty"`          // iris recess as a fraction of the iris diameter, [0,0.5]
	// A film thin enough for light to interfere in, as on soap bubbles, oil
	// and heated metal. Its colour changes with the angle and the thickness.
	Film          float32 `json:"film,omitempty"`           // strength in [0,1], zero for no film
	FilmIOR       float32 `json:"film_ior,omitempty"`       // [1,3], zero is 1.3
	FilmThickness float32 `json:"film_thickness,omitempty"` // nanometres, [0,10000]
	// Skin pigment controls in [0,1]. Melanin filters light at the
	// epidermis. Blood absorbs it along the subsurface path.
	Melanin float32 `json:"melanin,omitempty"`
	Blood   float32 `json:"blood,omitempty"`
	// StrandShadow lets strands shade each other inside a [HairVolume], with
	// light that takes on their colour on the way. 1 counts the hair that is
	// drawn. Guides that stand for more hairs need more: up to 1000.
	StrandShadow float32 `json:"strand_shadow,omitempty"`
}

func (o MaterialOptics) valid() bool {
	unit := func(v float32) bool { return v >= 0 && v <= 1 }
	for i := range 3 {
		if !unit(o.DielectricF0[i]) || !unit(o.SheenTint[i]) {
			return false
		}
	}
	return o.Conductor.valid() && o.ReflectanceSpectrum.within(0, 1) && o.EmissionSpectrum.within(0, 1e6) &&
		o.AbsorptionSpectrum.within(0, 1e6) && o.IORSpectrum.within(1, 3) &&
		unit(o.SheenRoughness) && unit(o.CoatRoughness) && unit(o.Transmission) && unit(o.Melanin) && unit(o.Blood) &&
		o.AbbeNumber >= 0 && o.AbbeNumber <= math.MaxFloat32 &&
		unit(o.Film) && (o.FilmIOR == 0 || o.FilmIOR >= 1 && o.FilmIOR <= 3) && o.FilmThickness >= 0 && o.FilmThickness <= 10000 &&
		o.StrandShadow >= 0 && o.StrandShadow <= 1000 && !(o.StrandShadow > 0 && !o.Strand) &&
		o.IrisDepth >= 0 && o.IrisDepth <= 0.5 && !(o.Strand && o.IrisDepth != 0) &&
		o.AnisotropyRotation >= -math.MaxFloat32 && o.AnisotropyRotation <= math.MaxFloat32
}

// MaterialParams are a material's parameters: what an instance of a
// material asset may override (§6). They pack into the group-2 uniform
// block, whose layout is generated from the WGSL.
type MaterialParams struct {
	Optics    MaterialOptics
	BaseColor mgl32.Vec4 // linear RGBA; multiplies the base colour texture
	Emissive  mgl32.Vec3 // linear RGB; multiplies the emissive texture
	Metallic  float32
	Roughness float32
	// NormalScale scales the normal map's XY; 0 means 1.
	NormalScale float32
	// Occlusion is how strongly the occlusion map darkens indirect light;
	// 0 means 1.
	Occlusion   float32
	AlphaCutoff float32    // AlphaMask only; 0 means 0.5
	Scatter     mgl32.Vec3 // per-channel wrapped diffuse light strength in [0,1]
	Clearcoat   float32    // dielectric top layer strength in [0,1]
	GlassIOR    float32    // AlphaBlend only: 0 disables, [1, 3] refracts light
	Thickness   float32    // slab thickness in metres, positive values enable scene refraction on glass
	Absorption  mgl32.Vec3 // RGB absorption coefficients per metre
	Wetness     float32    // water film coverage in [0,1]
	Anisotropy  float32    // signed tangent stretch in [-1,1]
	Sheen       float32    // cloth sheen strength in [0,1]
	Subsurface  mgl32.Vec3 // RGB scattering distances in metres
	// LeafTransmission is the thin lamina's RGB throughput at normal incidence.
	// Supply relative thickness in occlusion G and vein density in B.
	LeafTransmission mgl32.Vec3
}

// ValidSurface checks the optical and layered parameters for both baked and runtime materials.
func (p MaterialParams) ValidSurface() bool {
	if (p.Optics.SolidGlass || p.Optics.AbbeNumber != 0 || p.Optics.AbsorptionSpectrum != nil || p.Optics.IORSpectrum != nil) && !(p.GlassIOR >= 1 && p.GlassIOR <= 3) {
		return false
	}
	if !(p.Thickness >= 0 && p.Thickness <= 1e6 && p.Wetness >= 0 && p.Wetness <= 1 &&
		p.Anisotropy >= -1 && p.Anisotropy <= 1 && p.Sheen >= 0 && p.Sheen <= 1) {
		return false
	}
	if p.LeafTransmission != (mgl32.Vec3{}) && (p.GlassIOR != 0 || p.Subsurface != (mgl32.Vec3{}) || p.Optics.PackedCoat || p.Optics.Strand) {
		return false
	}
	for i, a := range p.Absorption {
		if !(p.LeafTransmission[i] >= 0 && p.LeafTransmission[i] <= 1) {
			return false
		}
		if !(a >= 0 && a <= 1e6 && p.Subsurface[i] >= 0 && p.Subsurface[i] <= 1e6) {
			return false
		}
	}
	return p.Optics.valid()
}

// MaterialTextures are a material's textures, by the handle
// [Renderer.UploadTexture] returned; 0 is a neutral default. The layout
// follows glTF: metallic in B and roughness in G of MetallicRoughness,
// occlusion in R of Occlusion, a tangent-space normal map.
type MaterialTextures struct {
	BaseColor         TextureID // sRGB
	MetallicRoughness TextureID // linear
	Normal            TextureID // linear
	Occlusion         TextureID // linear
	Emissive          TextureID // sRGB
	// UV1 are the textures that sample the mesh's second UV set (glTF
	// texCoord 1); the others sample the first. A mesh without a second
	// set samples the first for all of them.
	UV1 TextureSet
}

// LayerAtlas describes independently sampled RGBA8 images in the
// Occlusion binding. Maps and UV1 are bit sets in this order: base,
// metal-roughness, normal, emissive, occlusion, coat, coat roughness,
// coat normal, transmission, thickness, film, film thickness, sheen,
// sheen roughness, anisotropy, specular strength and specular tint.
// The layout is defined alongside the packer in graphics/scene3d/atlas.go.
type LayerAtlas struct {
	Maps, UV1 uint32
	// Sampled additionally identifies descriptors available at graph-defined UVs.
	// Descriptors 17..31 are independent of the standard material maps.
	Sampled                      uint32
	CoatNormalScale, FilmMinimum float32
}

// TextureSet is a set of a material's textures.
type TextureSet uint8

// The textures of [MaterialTextures], as members of a [TextureSet].
const (
	TexBaseColor TextureSet = 1 << iota
	TexMetallicRoughness
	TexNormal
	TexOcclusion
	TexEmissive
)

// WindBend gives the maximum displacements in metres. Sway moves the
// whole mesh, Bend increases along local Y from 0 to 1, and Flutter
// follows the leaf tip weight stored in UV.y.
//
// Push lets the packet's [GrassField] bend the mesh along its local Y, which
// must begin at the ground: how many radians a metre leans when it is pressed
// flat. 3 to 5 suits grass that reaches to the knee. The part above one metre
// moves along. A blade keeps its length.
type WindBend struct {
	Sway    float32 `json:"sway,omitempty"`
	Bend    float32 `json:"bend,omitempty"`
	Flutter float32 `json:"flutter,omitempty"`
	Push    float32 `json:"push,omitempty"`
}

// MaterialDesc is a material as the renderer consumes it (§6): a shader,
// its feature keys, parameter values and textures. A material asset
// (contracts/assets) converts to it by resolving its texture GUIDs to
// uploaded textures.
//
// Shader "" is the built-in metallic-roughness PBR shader. Another name
// must be a program registered with [Renderer.RegisterShader] that uses
// the built-in bind-group layouts; Features names its feature keys. The
// renderer adds NORMAL_MAP when Normal is set and ALPHA_MASK for AlphaMask.
type MaterialDesc struct {
	// ScreenSize expands unlit, double-sided quads in framebuffer pixels.
	// Positive values give square point diameters, negatives give line widths.
	// Tangent.xy holds signed corners and normal holds the local segment vector.
	ScreenSize float32
	// AssetID identifies this material across reloads and render workers.
	// Film mattes use the runtime handle when it is zero.
	AssetID    uuid.UUID
	Surface    *SurfaceGraph
	Wind       WindBend
	Label      string
	Shader     string
	Features   []string
	Params     MaterialParams
	Textures   MaterialTextures
	LayerAtlas *LayerAtlas
	Alpha      AlphaMode
	// NoCastShadows leaves the material's instances out of shadow maps:
	// a lamp's bulb around its light, glass, decals.
	NoCastShadows bool
	// FixedShadowAlpha promises that the alpha inputs used for shadow
	// coverage are immutable until this material is replaced. Transforms,
	// instance opacity, skinning and wind still invalidate cached shadows.
	// Leave false for changing textures and procedural coverage.
	FixedShadowAlpha bool
	// DoubleSided draws both windings with the authored normals. Thin
	// foliage can share one triangle across both sides of the leaf.
	DoubleSided bool
	// NormalXY reconstructs positive Z from two-channel normal data in every view.
	NormalXY bool
	// ShadingRate colours blocks of pixels at once wherever the material shows,
	// on a device with [FeatureVariableRateShading]. It saves time on large
	// smooth surfaces. The outline of the object stays sharp, but what an alpha
	// mask cuts out does not.
	ShadingRate ShadingRate
	// VirtualTile is the tile size, in texels without the border, of a base
	// color that comes in pages: BaseColor is then the atlas of the pages and
	// MetallicRoughness their table. Zero is an ordinary material. Package
	// graphics/render/resources/virtualtexture makes these materials.
	VirtualTile uint32
	// VirtualRepeat wraps the texture coordinates of a paged material.
	VirtualRepeat bool
	// VirtualAnisotropy samples a paged material up to four times along a
	// stretched footprint.
	VirtualAnisotropy bool
	// VirtualDetail says that Normal is a second atlas on the same pages, with
	// the normal's X and Y, the roughness and the metalness in its channels.
	VirtualDetail bool
}

// TextureData is a texture to upload: a 2D image with its mip chain, as
// the bake step produced it. Mips[0] is the full-size level; each level is
// rows of whole blocks with no padding ([LevelBytes]). Block-compressed
// formats need their feature on the device ([TextureFormat.Feature]);
// without it the renderer decodes them to RGBA8 at upload.
type TextureData struct {
	// OmittedMips counts high-resolution levels skipped before reading the archive.
	OmittedMips   uint32
	Label         string
	Width, Height uint32
	Format        TextureFormat
	Mips          [][]byte
}
