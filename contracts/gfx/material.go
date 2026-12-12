package gfx

import "github.com/go-gl/mathgl/mgl32"

// MaterialID names a material made with [Renderer.CreateMaterial]. 0 is the
// default material.
type MaterialID uint64

// ProbeID names a room probe made with [Renderer.CreateProbe].
type ProbeID uint64

// AlphaMode is how a material uses its alpha.
type AlphaMode uint8

// Alpha modes. Blended transparency is not drawn yet.
const (
	AlphaOpaque AlphaMode = iota
	AlphaMask             // discard below AlphaCutoff
)

// MaterialParams are a material's parameters: what an instance of a
// material asset may override (§6). They pack into the group-2 uniform
// block, whose layout is generated from the WGSL.
type MaterialParams struct {
	BaseColor mgl32.Vec4 // linear RGBA; multiplies the base colour texture
	Emissive  mgl32.Vec3 // linear RGB; multiplies the emissive texture
	Metallic  float32
	Roughness float32
	// NormalScale scales the normal map's XY; 0 means 1.
	NormalScale float32
	// Occlusion is how strongly the occlusion map darkens indirect light;
	// 0 means 1.
	Occlusion   float32
	AlphaCutoff float32 // AlphaMask only; 0 means 0.5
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
	Label    string
	Shader   string
	Features []string
	Params   MaterialParams
	Textures MaterialTextures
	Alpha    AlphaMode
	// NoCastShadows leaves the material's instances out of shadow maps:
	// a lamp's bulb around its light, glass, decals.
	NoCastShadows bool
	// NormalXY reconstructs positive Z from two-channel normal data in every view.
	NormalXY bool
}

// TextureData is a texture to upload: a 2D image with its mip chain, as
// the bake step produced it. Mips[0] is the full-size level; each level is
// rows of whole blocks with no padding ([LevelBytes]). Block-compressed
// formats need [FeatureTextureCompressionBC] on the device; without it the
// renderer decodes them to RGBA8 at upload.
type TextureData struct {
	// OmittedMips counts high-resolution levels skipped before reading the archive.
	OmittedMips   uint32
	Label         string
	Width, Height uint32
	Format        TextureFormat
	Mips          [][]byte
}
