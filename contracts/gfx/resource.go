package gfx

import "fmt"

// Handle types. Each is a generational handle (slot and generation packed
// into a uint64) issued by a [Device]. The zero value refers to nothing.
type (
	BufferID          uint64
	TextureID         uint64
	ShaderID          uint64
	BindGroupLayoutID uint64
	PipelineID        uint64
	BindGroupID       uint64
	SamplerID         uint64
)

// ResourceKind says which kind of object a [Resource] names.
type ResourceKind uint8

// Resource kinds.
const (
	KindInvalid ResourceKind = iota
	KindBuffer
	KindTexture
	KindShader
	KindBindGroupLayout
	KindPipeline
	KindBindGroup
	KindSampler
	NumResourceKinds
)

func (k ResourceKind) String() string {
	switch k {
	case KindBuffer:
		return "buffer"
	case KindTexture:
		return "texture"
	case KindShader:
		return "shader"
	case KindBindGroupLayout:
		return "bind-group-layout"
	case KindPipeline:
		return "pipeline"
	case KindBindGroup:
		return "bind-group"
	case KindSampler:
		return "sampler"
	}
	return "invalid"
}

// Resource names any device object, for [Device.Release] and deferred
// deletion. It holds no pointer.
type Resource struct {
	Kind ResourceKind
	ID   uint64
}

func (r Resource) String() string { return fmt.Sprintf("%s#%x", r.Kind, r.ID) }

// Resource returns b as a [Resource].
func (b BufferID) Resource() Resource { return Resource{KindBuffer, uint64(b)} }

// Resource returns t as a [Resource].
func (t TextureID) Resource() Resource { return Resource{KindTexture, uint64(t)} }

// Resource returns s as a [Resource].
func (s ShaderID) Resource() Resource { return Resource{KindShader, uint64(s)} }

// Resource returns l as a [Resource].
func (l BindGroupLayoutID) Resource() Resource { return Resource{KindBindGroupLayout, uint64(l)} }

// Resource returns p as a [Resource].
func (p PipelineID) Resource() Resource { return Resource{KindPipeline, uint64(p)} }

// Resource returns g as a [Resource].
func (g BindGroupID) Resource() Resource { return Resource{KindBindGroup, uint64(g)} }

// Resource returns s as a [Resource].
func (s SamplerID) Resource() Resource { return Resource{KindSampler, uint64(s)} }

// HandleCounts is the number of live objects of each kind.
type HandleCounts [NumResourceKinds]int

// Total returns the number of live objects of every kind.
func (c HandleCounts) Total() int {
	n := 0
	for _, v := range c {
		n += v
	}
	return n
}

func (c HandleCounts) String() string {
	s := ""
	for k := KindBuffer; k < NumResourceKinds; k++ {
		if c[k] != 0 {
			if s != "" {
				s += " "
			}
			s += fmt.Sprintf("%s=%d", k, c[k])
		}
	}
	if s == "" {
		return "none"
	}
	return s
}

// TextureFormat is a texel format.
type TextureFormat uint8

// Texture formats used by the engine. Backends map them to their own.
//
// The BC formats are block compressed (decision 0003, option A: BC1/4/5
// and BC7, assumed until decided): each 4x4 block of texels is 8 bytes
// (BC1, BC4) or 16 bytes (BC3, BC5, BC7). They need
// [FeatureTextureCompressionBC]. The ETC2 and EAC formats are the mobile
// counterparts, also 4x4 blocks of 8 bytes (ETC2 RGB8, EAC R11) or 16
// (ETC2 RGBA8, EAC RG11), and need [FeatureTextureCompressionETC2]. The
// ASTC formats are 16 bytes a block of 4x4, 6x6 or 8x8 texels, LDR
// profile, and need [FeatureTextureCompressionASTC]. The renderer decodes
// a compressed format on the CPU when the device lacks its feature
// ([TextureFormat.Feature]).
const (
	FormatUndefined TextureFormat = iota
	FormatRGBA8Unorm
	FormatRGBA8UnormSRGB
	FormatBGRA8Unorm
	FormatRGBA16Float
	FormatDepth32Float
	FormatDepth24Plus
	FormatR8Unorm
	FormatBGRA8UnormSRGB
	FormatBC1RGBAUnorm
	FormatBC1RGBAUnormSRGB
	FormatBC3RGBAUnorm
	FormatBC3RGBAUnormSRGB
	FormatBC4RUnorm
	FormatBC5RGUnorm
	FormatBC7RGBAUnorm
	FormatBC7RGBAUnormSRGB
	FormatETC2RGB8Unorm
	FormatETC2RGB8UnormSRGB
	FormatETC2RGBA8Unorm
	FormatETC2RGBA8UnormSRGB
	FormatEACR11Unorm
	FormatEACRG11Unorm
	FormatASTC4x4Unorm
	FormatASTC4x4UnormSRGB
	FormatASTC6x6Unorm
	FormatASTC6x6UnormSRGB
	FormatASTC8x8Unorm
	FormatASTC8x8UnormSRGB
	FormatR32Float
	FormatRGB10A2Unorm // packed R10 G10 B10 A2, HDR10 when used as a display output
	FormatRG16Float
	FormatR8Uint // holds a [ShadingRate] per texel
	NumTextureFormats
)

func (f TextureFormat) String() string {
	switch f {
	case FormatRGBA8Unorm:
		return "rgba8unorm"
	case FormatRGBA8UnormSRGB:
		return "rgba8unorm-srgb"
	case FormatBGRA8Unorm:
		return "bgra8unorm"
	case FormatBGRA8UnormSRGB:
		return "bgra8unorm-srgb"
	case FormatRGB10A2Unorm:
		return "rgb10a2unorm"
	case FormatRG16Float:
		return "rg16float"
	case FormatR32Float:
		return "r32float"
	case FormatRGBA16Float:
		return "rgba16float"
	case FormatDepth32Float:
		return "depth32float"
	case FormatDepth24Plus:
		return "depth24plus"
	case FormatR8Unorm:
		return "r8unorm"
	case FormatR8Uint:
		return "r8uint"
	case FormatBC1RGBAUnorm:
		return "bc1-rgba-unorm"
	case FormatBC1RGBAUnormSRGB:
		return "bc1-rgba-unorm-srgb"
	case FormatBC3RGBAUnorm:
		return "bc3-rgba-unorm"
	case FormatBC3RGBAUnormSRGB:
		return "bc3-rgba-unorm-srgb"
	case FormatBC4RUnorm:
		return "bc4-r-unorm"
	case FormatBC5RGUnorm:
		return "bc5-rg-unorm"
	case FormatBC7RGBAUnorm:
		return "bc7-rgba-unorm"
	case FormatBC7RGBAUnormSRGB:
		return "bc7-rgba-unorm-srgb"
	case FormatETC2RGB8Unorm:
		return "etc2-rgb8unorm"
	case FormatETC2RGB8UnormSRGB:
		return "etc2-rgb8unorm-srgb"
	case FormatETC2RGBA8Unorm:
		return "etc2-rgba8unorm"
	case FormatETC2RGBA8UnormSRGB:
		return "etc2-rgba8unorm-srgb"
	case FormatEACR11Unorm:
		return "eac-r11unorm"
	case FormatEACRG11Unorm:
		return "eac-rg11unorm"
	case FormatASTC4x4Unorm:
		return "astc-4x4-unorm"
	case FormatASTC4x4UnormSRGB:
		return "astc-4x4-unorm-srgb"
	case FormatASTC6x6Unorm:
		return "astc-6x6-unorm"
	case FormatASTC6x6UnormSRGB:
		return "astc-6x6-unorm-srgb"
	case FormatASTC8x8Unorm:
		return "astc-8x8-unorm"
	case FormatASTC8x8UnormSRGB:
		return "astc-8x8-unorm-srgb"
	}
	return "undefined"
}

// IsDepth reports whether f is a depth format.
func (f TextureFormat) IsDepth() bool { return f == FormatDepth32Float || f == FormatDepth24Plus }

// IsCompressed reports whether f is a block-compressed format: BC, ETC2,
// EAC or ASTC.
func (f TextureFormat) IsCompressed() bool { return f.Feature() != 0 }

// IsBC reports whether f is one of the BC formats.
func (f TextureFormat) IsBC() bool { return f >= FormatBC1RGBAUnorm && f <= FormatBC7RGBAUnormSRGB }

// IsETC2 reports whether f is one of the ETC2 or EAC formats.
func (f TextureFormat) IsETC2() bool { return f >= FormatETC2RGB8Unorm && f <= FormatEACRG11Unorm }

// IsASTC reports whether f is one of the ASTC formats.
func (f TextureFormat) IsASTC() bool { return f >= FormatASTC4x4Unorm && f <= FormatASTC8x8UnormSRGB }

// Feature returns the device feature a compressed format needs, or 0 for
// an uncompressed one.
func (f TextureFormat) Feature() Features {
	switch {
	case f.IsBC():
		return FeatureTextureCompressionBC
	case f.IsETC2():
		return FeatureTextureCompressionETC2
	case f.IsASTC():
		return FeatureTextureCompressionASTC
	}
	return 0
}

// IsSRGB reports whether sampling f decodes sRGB to linear.
func (f TextureFormat) IsSRGB() bool {
	switch f {
	case FormatRGBA8UnormSRGB, FormatBGRA8UnormSRGB, FormatBC1RGBAUnormSRGB, FormatBC3RGBAUnormSRGB, FormatBC7RGBAUnormSRGB,
		FormatETC2RGB8UnormSRGB, FormatETC2RGBA8UnormSRGB, FormatASTC4x4UnormSRGB, FormatASTC6x6UnormSRGB, FormatASTC8x8UnormSRGB:
		return true
	}
	return false
}

// BytesPerPixel returns the size of one texel, or 0 when it is not
// meaningful for readback (Depth24Plus, compressed formats).
func (f TextureFormat) BytesPerPixel() int {
	switch f {
	case FormatRGBA8Unorm, FormatRGBA8UnormSRGB, FormatBGRA8Unorm, FormatBGRA8UnormSRGB, FormatDepth32Float, FormatR32Float, FormatRGB10A2Unorm, FormatRG16Float:
		return 4
	case FormatRGBA16Float:
		return 8
	case FormatR8Unorm, FormatR8Uint:
		return 1
	}
	return 0
}

// BlockBytes returns the size of one block for compressed formats (of
// [TextureFormat.BlockSize] texels square), one texel for the others (4
// for Depth24Plus, an estimate).
func (f TextureFormat) BlockBytes() int {
	switch f {
	case FormatBC1RGBAUnorm, FormatBC1RGBAUnormSRGB, FormatBC4RUnorm,
		FormatETC2RGB8Unorm, FormatETC2RGB8UnormSRGB, FormatEACR11Unorm:
		return 8
	case FormatBC3RGBAUnorm, FormatBC3RGBAUnormSRGB, FormatBC5RGUnorm, FormatBC7RGBAUnorm, FormatBC7RGBAUnormSRGB,
		FormatETC2RGBA8Unorm, FormatETC2RGBA8UnormSRGB, FormatEACRG11Unorm:
		return 16
	case FormatDepth24Plus:
		return 4
	}
	if f.IsASTC() {
		return 16
	}
	return f.BytesPerPixel()
}

// BlockSize returns the width and height of a block in texels: 4 for BC,
// ETC2 and EAC, 4, 6 or 8 for ASTC, 1 for uncompressed formats. Every
// block format here has square blocks.
func (f TextureFormat) BlockSize() uint32 {
	switch f {
	case FormatASTC6x6Unorm, FormatASTC6x6UnormSRGB:
		return 6
	case FormatASTC8x8Unorm, FormatASTC8x8UnormSRGB:
		return 8
	}
	if f.IsCompressed() {
		return 4
	}
	return 1
}

// Decompressed returns the RGBA8 format a compressed format decodes to on
// a device without its feature: sRGB when f is. It returns f itself for an
// uncompressed format.
func (f TextureFormat) Decompressed() TextureFormat {
	switch {
	case !f.IsCompressed():
		return f
	case f.IsSRGB():
		return FormatRGBA8UnormSRGB
	}
	return FormatRGBA8Unorm
}

// MipSize returns the size of mip level of a w by h texture, at least 1.
func MipSize(w, h, level uint32) (uint32, uint32) {
	return max(w>>level, 1), max(h>>level, 1)
}

// MipCount returns the length of a full mip chain for a w by h texture.
func MipCount(w, h uint32) uint32 {
	n := uint32(1)
	for m := max(w, h); m > 1; m >>= 1 {
		n++
	}
	return n
}

// LevelBytes returns the size of one array layer of one mip level of a w
// by h texture in format f, as rows of whole blocks with no padding: the
// layout [Device.WriteTexture] takes.
func LevelBytes(f TextureFormat, w, h, level uint32) uint64 {
	mw, mh := MipSize(w, h, level)
	b := f.BlockSize()
	return uint64((mw+b-1)/b) * uint64((mh+b-1)/b) * uint64(f.BlockBytes())
}

// BufferUsage is a set of buffer usages.
type BufferUsage uint32

// Buffer usages.
const (
	BufferVertex BufferUsage = 1 << iota
	BufferIndex
	BufferUniform
	BufferStorage
	BufferCopySrc
	BufferCopyDst
	// BufferIndirect holds the arguments of indirect draws and dispatches.
	BufferIndirect
)

// TextureUsage is a set of texture usages.
type TextureUsage uint32

// Texture usages.
const (
	TextureRenderTarget TextureUsage = 1 << iota
	TextureCopySrc
	TextureCopyDst
	TextureSampled
	TextureStorage // unordered read/write by a GPU compute provider
	// TextureShadingRate lets a pass read its shading rates from the texture
	// ([RenderPassDesc].ShadingRate). It needs FormatR8Uint, one mip, layer and
	// sample, and FeatureVariableRateShading.
	TextureShadingRate
)

// TextureDimension is the shape of a texture as shaders sample it.
type TextureDimension uint8

// Texture dimensions. A cube has 6 layers (+X, -X, +Y, -Y, +Z, -Z); a cube
// array has 6 per cube.
const (
	TextureDim2D TextureDimension = iota
	TextureDim2DArray
	TextureDimCube
	TextureDimCubeArray
)

// ShaderStage is a set of shader stages.
type ShaderStage uint8

// Shader stages.
const (
	StageVertex ShaderStage = 1 << iota
	StageFragment
	StageCompute
)

// BufferDesc describes a buffer.
type BufferDesc struct {
	Label string
	Size  uint64 // bytes; a multiple of 4
	Usage BufferUsage
	Tag   MemoryTag // what the memory is for, in VRAM accounting
	// Async lets the second queue of an [AsyncDevice] use the buffer too.
	// It needs [FeatureAsyncCompute].
	Async bool
}

// TextureDesc describes a 2D texture, a 2D array or a cube (array).
type TextureDesc struct {
	Label         string
	Width, Height uint32
	Format        TextureFormat
	Usage         TextureUsage
	SampleCount   uint32 // 0 means 1
	// Dimension is how shaders sample the texture.
	Dimension TextureDimension
	// Layers is the number of array layers: 0 means 1 (6 for a cube).
	Layers uint32
	// MipLevels is the length of the mip chain: 0 means 1.
	MipLevels uint32
	Tag       MemoryTag // what the memory is for, in VRAM accounting
}

// LayerCount returns the number of array layers, defaults applied.
func (d *TextureDesc) LayerCount() uint32 {
	switch {
	case d.Layers > 0:
		return d.Layers
	case d.Dimension == TextureDimCube || d.Dimension == TextureDimCubeArray:
		return 6
	}
	return 1
}

// MipCount returns the number of mip levels, defaults applied.
func (d *TextureDesc) MipCount() uint32 { return max(d.MipLevels, 1) }

// Bytes returns the texture's size in memory: every layer of every mip
// level, times the sample count. Backends may pad; this is what VRAM
// accounting counts.
func (d *TextureDesc) Bytes() uint64 {
	var n uint64
	for m := range d.MipCount() {
		n += LevelBytes(d.Format, d.Width, d.Height, m)
	}
	return n * uint64(d.LayerCount()) * uint64(max(d.SampleCount, 1))
}

// FilterMode is how a sampler filters.
type FilterMode uint8

// Filter modes.
const (
	FilterLinear FilterMode = iota
	FilterNearest
)

// AddressMode is how a sampler treats coordinates outside 0..1.
type AddressMode uint8

// Address modes.
const (
	AddressClamp AddressMode = iota
	AddressRepeat
	AddressMirror
)

// SamplerDesc describes a sampler. A sampler with a Compare function is a
// comparison sampler, for shadow maps.
type SamplerDesc struct {
	// Anisotropy requests up to 16 samples for oblique surfaces with linear
	// minification, magnification and mip filtering. Zero or one disables it.
	// Devices without support keep ordinary filtering.
	Anisotropy uint16
	Label      string
	Filter     FilterMode // magnification and minification
	MipFilter  FilterMode
	Address    AddressMode
	Compare    CompareFunction // CompareUndefined: not a comparison sampler
}

// ShaderDesc is one WGSL module.
type ShaderDesc struct {
	Label string
	WGSL  string
}

// BindingType is the type of one bind-group binding.
type BindingType uint8

// Binding types.
const (
	BindingUniformBuffer BindingType = iota + 1
	BindingStorageBuffer
	BindingReadOnlyStorageBuffer
	BindingTexture           // a sampled texture; see BindingLayout.Sample and View
	BindingSampler           // a filtering sampler
	BindingComparisonSampler // a sampler with a compare function
)

// SampleType is how a shader reads a sampled texture.
type SampleType uint8

// Sample types.
const (
	SampleFloat             SampleType = iota // texture_2d<f32> and friends, filterable
	SampleUnfilterableFloat                   // read with textureLoad only
	SampleDepth                               // texture_depth_*
)

// BindingLayout is one entry of a bind-group layout.
//
// Storage-buffer bindings should be visible to both the vertex and fragment
// stages: Metal fails pipeline creation for a fragment-only storage binding
// (S0). Backends widen fragment-only storage bindings for this reason.
type BindingLayout struct {
	Binding          uint32
	Visibility       ShaderStage
	Type             BindingType
	HasDynamicOffset bool
	MinBindingSize   uint64
	// Sample, View and Multisampled describe a BindingTexture.
	Sample       SampleType
	View         TextureDimension
	Multisampled bool // textureLoad takes a sample index instead of a mip level
	// Count, when it is not 0, makes a BindingTexture an array with room for
	// that many textures, filled by BindGroupDesc.Arrays. It needs
	// FeatureBindlessTextures.
	Count uint32
}

// BindGroupLayoutDesc describes a bind-group layout. The engine's group
// frequencies are 0 = frame, 1 = pass, 2 = material, 3 = object (§6).
type BindGroupLayoutDesc struct {
	Label   string
	Entries []BindingLayout
}

// BindGroupEntry binds one resource to one binding: a buffer range, a
// texture (all its layers and mips, as its Dimension says) or a sampler.
// Exactly one of Buffer, Texture and Sampler is set.
type BindGroupEntry struct {
	Binding uint32
	Buffer  BufferID
	Offset  uint64
	Size    uint64 // 0 means the rest of the buffer
	Texture TextureID
	Sampler SamplerID
}

// BindGroupDesc describes a bind group.
type BindGroupDesc struct {
	Label   string
	Layout  BindGroupLayoutID
	Entries []BindGroupEntry
	// Arrays fills each binding of the layout that has a Count. Entries
	// leaves those bindings out.
	Arrays []TextureArray
}

// TextureArray fills the array binding Binding with at least one texture. The
// places after the last one repeat the first.
type TextureArray struct {
	Binding  uint32
	Textures []TextureID
}

// VertexFormat is the format of one vertex attribute.
type VertexFormat uint8

// Vertex formats.
const (
	VertexFloat32 VertexFormat = iota + 1
	VertexFloat32x2
	VertexFloat32x3
	VertexFloat32x4
	VertexUint32
	VertexUint32x4
)

// Size returns the attribute size in bytes.
func (f VertexFormat) Size() uint32 {
	switch f {
	case VertexFloat32, VertexUint32:
		return 4
	case VertexFloat32x2:
		return 8
	case VertexFloat32x3:
		return 12
	case VertexFloat32x4, VertexUint32x4:
		return 16
	}
	return 0
}

// VertexAttribute is one attribute of a vertex buffer layout.
type VertexAttribute struct {
	Format   VertexFormat
	Offset   uint32
	Location uint32
}

// VertexBufferLayout describes one vertex buffer slot.
type VertexBufferLayout struct {
	Stride     uint32
	Instance   bool // step per instance instead of per vertex
	Attributes []VertexAttribute
}

// Topology is the primitive topology.
type Topology uint8

// Topologies.
const (
	TriangleList Topology = iota
	TriangleStrip
	LineList
	LineStrip
	PointList
)

// CullMode selects the faces to discard.
type CullMode uint8

// Cull modes.
const (
	CullNone CullMode = iota
	CullBack
	CullFront
)

// CompareFunction is a depth comparison.
type CompareFunction uint8

// Compare functions.
const (
	CompareUndefined CompareFunction = iota
	CompareNever
	CompareLess
	CompareEqual
	CompareLessEqual
	CompareGreater
	CompareNotEqual
	CompareGreaterEqual
	CompareAlways
)

// BlendMode is one of a few fixed blend states.
type BlendMode uint8

// Blend modes.
const (
	BlendOpaque BlendMode = iota
	BlendAlpha
	BlendPremultiplied
	BlendAdditive
	BlendMultiply // the target times the output, alpha too
)

// DepthState is the depth part of a pipeline.
type DepthState struct {
	Format  TextureFormat // FormatUndefined: no depth attachment
	Write   bool
	Compare CompareFunction
}

// ComputePipelineDesc describes a compute pipeline: an entry point of a
// shader module and its bind-group layouts. [Device.CreateComputePipeline]
// returns a [PipelineID] that [CommandList.SetPipeline] binds inside a
// compute pass.
type ComputePipelineDesc struct {
	Label            string
	Shader           ShaderID
	Entry            string
	BindGroupLayouts []BindGroupLayoutID
}

// PipelineDesc describes a render pipeline. Counter-clockwise faces are
// front faces. A pipeline with no FragmentEntry and no ColorFormat is
// depth-only (shadow maps, the depth prepass).
type PipelineDesc struct {
	Label            string
	Shader           ShaderID
	VertexEntry      string
	FragmentEntry    string
	BindGroupLayouts []BindGroupLayoutID
	VertexBuffers    []VertexBufferLayout
	Topology         Topology
	Cull             CullMode
	Depth            DepthState
	ColorFormat      TextureFormat // one colour target; FormatUndefined for none
	Blend            BlendMode
	SampleCount      uint32 // 0 means 1
	// ShadingRate makes the pipeline for passes with a shading rate texture. It
	// does not fit any other pass, nor does another pipeline fit these.
	ShadingRate bool
}
