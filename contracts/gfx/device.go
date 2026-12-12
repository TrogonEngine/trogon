package gfx

// SubmissionIndex numbers submissions to a device's queue, starting at 1.
// It is the device's fence: when [Device.Completed] returns n, the GPU has
// finished every submission up to and including n.
type SubmissionIndex uint64

// DeviceStats are a device's running counters.
type DeviceStats struct {
	Submits  uint64
	Commands uint64 // commands read from command lists
	Draws    uint64
	// DriverCalls counts encoder calls made to the driver for commands;
	// Skipped counts state changes dropped because the state was already
	// bound (decision 0024: a state cache in the renderer).
	DriverCalls uint64
	Skipped     uint64
	Live        HandleCounts
	// Memory is the live buffer and texture memory by tag, as created
	// (BufferDesc.Size, TextureDesc.Bytes).
	Memory MemoryBytes
	// HeapBudget and HeapUsage are the driver-reported local heap budget and
	// usage in bytes for this process. Zero budget means no report available.
	// Usage can include untagged allocations and driver overhead.
	HeapBudget, HeapUsage uint64
}

// RebuildableDevice is a [Device] that can replace its GPU device after a
// loss (§6, decision 0020): Rebuild requests a new device from the same
// adapter. Every object of the old device is gone, and its handles are
// stale: release them first (close the renderer). The wgpu backend's
// device is one, except when it was adopted from the window library.
type RebuildableDevice interface {
	Device
	Rebuild() error
}

// Device is a backend-neutral GPU device.
//
// Create and Release methods are safe for concurrent use, so pipelines can
// be compiled off the render thread. Submit, Wait and the readbacks are called
// by one goroutine at a time (the render thread).
//
// Release frees an object at once. Code that may still have the object in
// flight on the GPU uses the renderer's deferred deletion instead
// ([Renderer.Defer]).
type Device interface {
	// Caps describes the device.
	Caps() Caps

	CreateBuffer(desc *BufferDesc) (BufferID, error)
	// WriteBuffer copies data into b at offset. The write is ordered before
	// the next Submit.
	WriteBuffer(b BufferID, offset uint64, data []byte) error
	CreateTexture(desc *TextureDesc) (TextureID, error)
	// WriteTexture copies one mip level of one array layer into t. data is
	// rows of whole blocks with no padding, LevelBytes long. The texture
	// needs [TextureCopyDst]; the write is ordered before the next Submit.
	WriteTexture(t TextureID, mip, layer uint32, data []byte) error
	CreateSampler(desc *SamplerDesc) (SamplerID, error)
	CreateShader(desc *ShaderDesc) (ShaderID, error)
	CreateBindGroupLayout(desc *BindGroupLayoutDesc) (BindGroupLayoutID, error)
	// CreateShader fails on WGSL the device cannot compile; the error names
	// the line where the backend reports one.
	//
	// CreatePipeline compiles a render pipeline. It can be slow (tens of
	// milliseconds on Metal), so the renderer builds pipelines ahead of the
	// frame through its pipeline cache.
	CreatePipeline(desc *PipelineDesc) (PipelineID, error)
	// CreateComputePipeline compiles a compute pipeline (WebGPU core, so
	// every device has compute).
	CreateComputePipeline(desc *ComputePipelineDesc) (PipelineID, error)
	CreateBindGroup(desc *BindGroupDesc) (BindGroupID, error)
	// Release frees r immediately. Releasing a zero or stale handle returns
	// an error wrapping [ErrInvalidHandle].
	Release(r Resource) error
	// Bytes returns the memory a live buffer or texture holds, as counted
	// in [DeviceStats.Memory]: 0 for other kinds, a borrowed swapchain
	// image, or a stale handle. The renderer uses it to bound the memory
	// waiting in deferred deletion.
	Bytes(r Resource) uint64

	// Submit records l and submits it. It does not keep l.
	Submit(l *CommandList) (SubmissionIndex, error)
	// Completed returns the newest submission the GPU has finished. It does
	// not block.
	Completed() SubmissionIndex
	// Wait blocks until submission i has finished.
	Wait(i SubmissionIndex) error
	// ReadTexture copies a colour texture into dst as tightly packed rows
	// (Width*BytesPerPixel bytes each). It waits for the GPU. The texture
	// needs [TextureCopySrc].
	ReadTexture(t TextureID, dst []byte) error
	// ReadTextureRegion copies the top-left w by h pixels of a colour
	// texture into dst as ReadTexture does, with rows of w pixels: a view
	// drawn into a render target larger than itself is read back at its
	// own size.
	ReadTextureRegion(t TextureID, w, h uint32, dst []byte) error

	// Stats returns the device's counters.
	Stats() DeviceStats
	// Close waits for the GPU and frees the device. Objects still alive are
	// freed too, and Close then returns an error wrapping
	// [ErrLeakedHandles] naming how many of each kind were left.
	Close() error
}

// BufferReader is a [Device] that can read a buffer back. Diagnostics
// and tests use it; the frame never does.
type BufferReader interface {
	// ReadBuffer copies len(dst) bytes of buffer b from offset into dst,
	// after the GPU has finished every submitted command. The buffer
	// needs [BufferCopySrc]; offset and len(dst) are multiples of 4.
	ReadBuffer(b BufferID, offset uint64, dst []byte) error
}
