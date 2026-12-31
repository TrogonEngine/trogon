package gfx

import "fmt"

// Backend names a GPU backend.
type Backend string

// Backends known to the engine. A device plugin may support a subset.
const (
	BackendNull     Backend = "null"     // no GPU work at all (plugins/render/null)
	BackendSoftware Backend = "software" // wgpu's CPU interpreter, for debugging and CI
	BackendVulkan   Backend = "vulkan"
	BackendDX12     Backend = "dx12"
	BackendMetal    Backend = "metal"
	BackendGLES     Backend = "gles"
)

// DesktopCompute selects the native backends with storage buffers, workgroup
// barriers and indirect commands. Each pass also checks its own device limits.
func (backend Backend) DesktopCompute() bool {
	switch backend {
	case BackendVulkan, BackendDX12, BackendMetal:
		return true
	}
	return false
}

// DeviceType says what kind of adapter a device runs on.
type DeviceType uint8

// Device types.
const (
	DeviceOther DeviceType = iota
	DeviceIntegratedGPU
	DeviceDiscreteGPU
	DeviceVirtualGPU
	DeviceCPU
	DeviceNone // the null backend
)

func (t DeviceType) String() string {
	switch t {
	case DeviceIntegratedGPU:
		return "integrated-gpu"
	case DeviceDiscreteGPU:
		return "discrete-gpu"
	case DeviceVirtualGPU:
		return "virtual-gpu"
	case DeviceCPU:
		return "cpu"
	case DeviceNone:
		return "none"
	}
	return "other"
}

// Features is a set of optional device features. Passes switch on
// capabilities, never on the OS (§6).
type Features uint32

// Optional features.
const (
	FeatureTextureCompressionBC Features = 1 << iota
	FeatureTimestampQuery
	FeatureFloat32Filterable
	FeatureDepth32FloatStencil8
	// FeatureIndirectFirstInstance: an indirect draw's first instance may
	// be other than 0.
	FeatureIndirectFirstInstance
	// FeatureMultiDrawIndirect: an indirect draw command may draw several
	// consecutive argument records ([CommandList.MultiDrawIndexedIndirect]).
	FeatureMultiDrawIndirect
	// FeatureTextureCompressionETC2: the ETC2 and EAC formats (mobile GPUs;
	// every OpenGL ES 3.0 device).
	FeatureTextureCompressionETC2
	// FeatureTextureCompressionASTC: the LDR ASTC formats (mobile GPUs and
	// Apple silicon).
	FeatureTextureCompressionASTC
	// FeatureNativeStorage enables Vulkan storage passes with linear
	// compute derivatives and unformatted writes.
	FeatureNativeStorage
	// FeatureNativeStorageRead adds unformatted storage image reads.
	FeatureNativeStorageRead
	// FeatureBindlessTextures: a bind group may hold an array of textures
	// ([BindingLayout].Count) that a shader indexes with any value.
	FeatureBindlessTextures
	// FeatureAsyncCompute: the device is an [AsyncDevice] with a second
	// queue, which runs compute work beside the drawing.
	FeatureAsyncCompute
	// FeatureVariableRateShading: the device is a [ShadingRateDevice], and the
	// fragment shader can run once for a block of pixels.
	FeatureVariableRateShading
	// FeatureSubgroupOperations enables quad exchange in fragment shaders.
	FeatureSubgroupOperations
	// FeatureMultiDrawIndirectCount allows the GPU to select the number of indexed draws.
	FeatureMultiDrawIndirectCount
)

// Has reports whether every feature in f2 is in f.
func (f Features) Has(f2 Features) bool { return f&f2 == f2 }

// Samples reports whether a device with f can sample t as it is, without
// decoding it on the CPU first.
func (f Features) Samples(t TextureFormat) bool { return f.Has(t.Feature()) }

// Limits are device limits. The fields match WebGPU's limits; sizes and
// counts are all uint64 here so one clamping rule covers every field.
// Fields named Min... are alignments: smaller is better. Every other field
// is a maximum: larger is better.
type Limits struct {
	MaxTextureDimension1D                     uint64
	MaxTextureDimension2D                     uint64
	MaxTextureDimension3D                     uint64
	MaxTextureArrayLayers                     uint64
	MaxBindGroups                             uint64
	MaxBindGroupsPlusVertexBuffers            uint64
	MaxBindingsPerBindGroup                   uint64
	MaxDynamicUniformBuffersPerPipelineLayout uint64
	MaxDynamicStorageBuffersPerPipelineLayout uint64
	MaxSampledTexturesPerShaderStage          uint64
	MaxSamplersPerShaderStage                 uint64
	MaxStorageBuffersPerShaderStage           uint64
	MaxStorageTexturesPerShaderStage          uint64
	MaxUniformBuffersPerShaderStage           uint64
	MaxUniformBufferBindingSize               uint64
	MaxStorageBufferBindingSize               uint64
	MinUniformBufferOffsetAlignment           uint64
	MinStorageBufferOffsetAlignment           uint64
	MaxVertexBuffers                          uint64
	MaxBufferSize                             uint64
	MaxVertexAttributes                       uint64
	MaxVertexBufferArrayStride                uint64
	MaxInterStageShaderVariables              uint64
	MaxColorAttachments                       uint64
	MaxColorAttachmentBytesPerSample          uint64
	MaxComputeWorkgroupStorageSize            uint64
	MaxComputeInvocationsPerWorkgroup         uint64
	MaxComputeWorkgroupSizeX                  uint64
	MaxComputeWorkgroupSizeY                  uint64
	MaxComputeWorkgroupSizeZ                  uint64
	MaxComputeWorkgroupsPerDimension          uint64
	// MaxNonSamplerBindings is a wgpu extension, not a WebGPU limit. Metal
	// adapters report 0 for it. It is not part of the baseline check.
	MaxNonSamplerBindings uint64
}

// BaselineLimits returns the WebGPU core default limits, the baseline every
// built-in pass must run on (§6): for example 8192 px textures, 4 bind
// groups and 64 KiB uniform bindings.
func BaselineLimits() Limits {
	return Limits{
		MaxTextureDimension1D:                     8192,
		MaxTextureDimension2D:                     8192,
		MaxTextureDimension3D:                     2048,
		MaxTextureArrayLayers:                     256,
		MaxBindGroups:                             4,
		MaxBindGroupsPlusVertexBuffers:            24,
		MaxBindingsPerBindGroup:                   1000,
		MaxDynamicUniformBuffersPerPipelineLayout: 8,
		MaxDynamicStorageBuffersPerPipelineLayout: 4,
		MaxSampledTexturesPerShaderStage:          16,
		MaxSamplersPerShaderStage:                 16,
		MaxStorageBuffersPerShaderStage:           8,
		MaxStorageTexturesPerShaderStage:          4,
		MaxUniformBuffersPerShaderStage:           12,
		MaxUniformBufferBindingSize:               64 << 10,
		MaxStorageBufferBindingSize:               128 << 20,
		MinUniformBufferOffsetAlignment:           256,
		MinStorageBufferOffsetAlignment:           256,
		MaxVertexBuffers:                          8,
		MaxBufferSize:                             256 << 20,
		MaxVertexAttributes:                       16,
		MaxVertexBufferArrayStride:                2048,
		MaxInterStageShaderVariables:              16,
		MaxColorAttachments:                       8,
		MaxColorAttachmentBytesPerSample:          32,
		MaxComputeWorkgroupStorageSize:            16 << 10,
		MaxComputeInvocationsPerWorkgroup:         256,
		MaxComputeWorkgroupSizeX:                  256,
		MaxComputeWorkgroupSizeY:                  256,
		MaxComputeWorkgroupSizeZ:                  64,
		MaxComputeWorkgroupsPerDimension:          65535,
		MaxNonSamplerBindings:                     1_000_000,
	}
}

// LimitField describes one field of [Limits].
type LimitField struct {
	Name string
	// Alignment is true for Min... fields, where a smaller value is better.
	Alignment bool
	// Extension is true for fields outside WebGPU core, which the baseline
	// check ignores.
	Extension bool
	// Ptr returns a pointer to the field in l.
	Ptr func(l *Limits) *uint64
}

// limitFields lists every field of Limits, in declaration order. A test
// checks it against the struct by reflection.
var limitFields = [...]LimitField{
	{"MaxTextureDimension1D", false, false, func(l *Limits) *uint64 { return &l.MaxTextureDimension1D }},
	{"MaxTextureDimension2D", false, false, func(l *Limits) *uint64 { return &l.MaxTextureDimension2D }},
	{"MaxTextureDimension3D", false, false, func(l *Limits) *uint64 { return &l.MaxTextureDimension3D }},
	{"MaxTextureArrayLayers", false, false, func(l *Limits) *uint64 { return &l.MaxTextureArrayLayers }},
	{"MaxBindGroups", false, false, func(l *Limits) *uint64 { return &l.MaxBindGroups }},
	{"MaxBindGroupsPlusVertexBuffers", false, false, func(l *Limits) *uint64 { return &l.MaxBindGroupsPlusVertexBuffers }},
	{"MaxBindingsPerBindGroup", false, false, func(l *Limits) *uint64 { return &l.MaxBindingsPerBindGroup }},
	{"MaxDynamicUniformBuffersPerPipelineLayout", false, false, func(l *Limits) *uint64 { return &l.MaxDynamicUniformBuffersPerPipelineLayout }},
	{"MaxDynamicStorageBuffersPerPipelineLayout", false, false, func(l *Limits) *uint64 { return &l.MaxDynamicStorageBuffersPerPipelineLayout }},
	{"MaxSampledTexturesPerShaderStage", false, false, func(l *Limits) *uint64 { return &l.MaxSampledTexturesPerShaderStage }},
	{"MaxSamplersPerShaderStage", false, false, func(l *Limits) *uint64 { return &l.MaxSamplersPerShaderStage }},
	{"MaxStorageBuffersPerShaderStage", false, false, func(l *Limits) *uint64 { return &l.MaxStorageBuffersPerShaderStage }},
	{"MaxStorageTexturesPerShaderStage", false, false, func(l *Limits) *uint64 { return &l.MaxStorageTexturesPerShaderStage }},
	{"MaxUniformBuffersPerShaderStage", false, false, func(l *Limits) *uint64 { return &l.MaxUniformBuffersPerShaderStage }},
	{"MaxUniformBufferBindingSize", false, false, func(l *Limits) *uint64 { return &l.MaxUniformBufferBindingSize }},
	{"MaxStorageBufferBindingSize", false, false, func(l *Limits) *uint64 { return &l.MaxStorageBufferBindingSize }},
	{"MinUniformBufferOffsetAlignment", true, false, func(l *Limits) *uint64 { return &l.MinUniformBufferOffsetAlignment }},
	{"MinStorageBufferOffsetAlignment", true, false, func(l *Limits) *uint64 { return &l.MinStorageBufferOffsetAlignment }},
	{"MaxVertexBuffers", false, false, func(l *Limits) *uint64 { return &l.MaxVertexBuffers }},
	{"MaxBufferSize", false, false, func(l *Limits) *uint64 { return &l.MaxBufferSize }},
	{"MaxVertexAttributes", false, false, func(l *Limits) *uint64 { return &l.MaxVertexAttributes }},
	{"MaxVertexBufferArrayStride", false, false, func(l *Limits) *uint64 { return &l.MaxVertexBufferArrayStride }},
	{"MaxInterStageShaderVariables", false, false, func(l *Limits) *uint64 { return &l.MaxInterStageShaderVariables }},
	{"MaxColorAttachments", false, false, func(l *Limits) *uint64 { return &l.MaxColorAttachments }},
	{"MaxColorAttachmentBytesPerSample", false, false, func(l *Limits) *uint64 { return &l.MaxColorAttachmentBytesPerSample }},
	{"MaxComputeWorkgroupStorageSize", false, false, func(l *Limits) *uint64 { return &l.MaxComputeWorkgroupStorageSize }},
	{"MaxComputeInvocationsPerWorkgroup", false, false, func(l *Limits) *uint64 { return &l.MaxComputeInvocationsPerWorkgroup }},
	{"MaxComputeWorkgroupSizeX", false, false, func(l *Limits) *uint64 { return &l.MaxComputeWorkgroupSizeX }},
	{"MaxComputeWorkgroupSizeY", false, false, func(l *Limits) *uint64 { return &l.MaxComputeWorkgroupSizeY }},
	{"MaxComputeWorkgroupSizeZ", false, false, func(l *Limits) *uint64 { return &l.MaxComputeWorkgroupSizeZ }},
	{"MaxComputeWorkgroupsPerDimension", false, false, func(l *Limits) *uint64 { return &l.MaxComputeWorkgroupsPerDimension }},
	{"MaxNonSamplerBindings", false, true, func(l *Limits) *uint64 { return &l.MaxNonSamplerBindings }},
}

// LimitFields returns a description of every field of [Limits].
func LimitFields() []LimitField { return limitFields[:] }

// LimitChange records one limit whose value differs from what was wanted.
type LimitChange struct {
	Name   string
	Wanted uint64
	Got    uint64
}

func (c LimitChange) String() string {
	return fmt.Sprintf("%s: wanted %d, got %d", c.Name, c.Wanted, c.Got)
}

// ClampLimits returns want clamped to what the adapter has: each maximum is
// lowered to the adapter's value and each alignment raised to it. Every
// field that changed is listed. Asking an adapter for more than it has fails
// device creation (Metal refuses the WebGPU defaults because it reports
// MaxNonSamplerBindings = 0), so devices are requested with clamped limits.
func ClampLimits(want, have Limits) (Limits, []LimitChange) {
	got := want
	var changed []LimitChange
	for _, f := range limitFields {
		w, h := *f.Ptr(&want), *f.Ptr(&have)
		g := w
		if f.Alignment {
			g = max(w, h)
		} else {
			g = min(w, h)
		}
		if g != w {
			*f.Ptr(&got) = g
			changed = append(changed, LimitChange{Name: f.Name, Wanted: w, Got: g})
		}
	}
	return got, changed
}

// BelowBaseline lists the WebGPU core limits in l that are worse than
// [BaselineLimits]. Extension fields are ignored. An empty result means
// every built-in pass can run.
func BelowBaseline(l Limits) []LimitChange {
	base := BaselineLimits()
	var out []LimitChange
	for _, f := range limitFields {
		if f.Extension {
			continue
		}
		b, v := *f.Ptr(&base), *f.Ptr(&l)
		if (f.Alignment && v > b) || (!f.Alignment && v < b) {
			out = append(out, LimitChange{Name: f.Name, Wanted: b, Got: v})
		}
	}
	return out
}

// Caps describes a device: what it is, its limits and its optional features.
type Caps struct {
	Backend    Backend
	DeviceType DeviceType
	// Adapter is the adapter's name, for example "llvmpipe (LLVM 20.1.2,
	// 256 bits)" or "Microsoft Basic Render Driver".
	Adapter string
	Driver  string
	// VendorID and DeviceID are the adapter's PCI IDs; zero when the
	// backend does not report them.
	VendorID, DeviceID uint32
	// Limits are the limits the device was created with.
	Limits Limits
	// Clamped lists the limits that were requested lower (or, for
	// alignments, higher) than the baseline because the adapter had less.
	Clamped  []LimitChange
	Features Features
	// MaxBindlessTextures is how many textures the arrays of one bind-group
	// layout may hold together, 0 without FeatureBindlessTextures.
	MaxBindlessTextures uint32
}

// BelowBaseline lists the device's limits that are worse than the baseline.
func (c *Caps) BelowBaseline() []LimitChange { return BelowBaseline(c.Limits) }

// String returns a one-line description.
func (c *Caps) String() string {
	return fmt.Sprintf("backend=%s type=%s adapter=%q driver=%q clamped=%d",
		c.Backend, c.DeviceType, c.Adapter, c.Driver, len(c.Clamped))
}
