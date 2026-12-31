package gfx

// Op is a command opcode.
type Op uint8

// Opcodes.
const (
	OpBeginPass Op = iota + 1
	OpEndPass
	OpSetPipeline
	OpSetBindGroup
	OpSetVertexBuffer
	OpSetIndexBuffer
	OpDraw
	OpDrawIndexed
	OpBeginCompute
	OpDispatch
	OpDispatchIndirect
	OpDrawIndirect
	OpDrawIndexedIndirect
	OpNativeCompute
	OpSetShadingRate
	OpSetScissor
	OpDrawIndexedIndirectCount
	NumOps
)

func (o Op) String() string {
	switch o {
	case OpBeginPass:
		return "BeginPass"
	case OpEndPass:
		return "EndPass"
	case OpSetPipeline:
		return "SetPipeline"
	case OpSetBindGroup:
		return "SetBindGroup"
	case OpSetVertexBuffer:
		return "SetVertexBuffer"
	case OpSetIndexBuffer:
		return "SetIndexBuffer"
	case OpDraw:
		return "Draw"
	case OpDrawIndexed:
		return "DrawIndexed"
	case OpNativeCompute:
		return "NativeCompute"
	case OpDrawIndexedIndirectCount:
		return "DrawIndexedIndirectCount"
	case OpSetScissor:
		return "SetScissor"
	case OpSetShadingRate:
		return "SetShadingRate"
	case OpBeginCompute:
		return "BeginCompute"
	case OpDispatch:
		return "Dispatch"
	case OpDispatchIndirect:
		return "DispatchIndirect"
	case OpDrawIndirect:
		return "DrawIndirect"
	case OpDrawIndexedIndirect:
		return "DrawIndexedIndirect"
	}
	return "Op?"
}

// IndexFormat is the type of index buffer entries.
type IndexFormat uint8

// Index formats.
const (
	IndexUint32 IndexFormat = iota
	IndexUint16
)

// Command is one recorded GPU command. It is plain data: a [CommandList]
// is recorded by the renderer and its passes, then translated by the
// device in [Device.Submit]. Which fields are used depends on Op:
//
//	BeginPass        Index = index into CommandList.Passes
//	SetPipeline      ID = PipelineID
//	SetBindGroup     Slot = group, ID = BindGroupID
//	SetVertexBuffer  Slot = slot, ID = BufferID, Offset
//	SetIndexBuffer   ID = BufferID, Offset, Format
//	Draw             Count = vertices, Instances, First = first vertex, FirstInstance
//	DrawIndexed      Count = indices, Instances, First = first index, BaseVertex, FirstInstance
//	SetScissor       First = x, FirstInstance = y, Count = width, Instances = height
//	SetShadingRate   Index = ShadingRate (needs FeatureVariableRateShading)
//	BeginCompute     (a compute pass; EndPass ends it)
//	Dispatch         Count, Instances, First = workgroups in x, y, z
//	DispatchIndirect ID = BufferID, Offset: three uint32 workgroup counts
//	DrawIndirect     ID = BufferID, Offset: vertex count, instance count, first vertex, first instance
//	DrawIndexedIndirect ID = BufferID, Offset: index count, instance count, first index, base vertex, first instance;
//	                 Count = consecutive records of 20 bytes (0 means 1; above 1 needs FeatureMultiDrawIndirect)
//
// DrawIndexedIndirectCount uses Offset for the count word followed by Count indexed arguments at Offset+4.
// An indirect record's first instance other than 0 needs
// FeatureIndirectFirstInstance.
//
// Inside a compute pass only SetPipeline (with a compute pipeline),
// SetBindGroup and the dispatches are allowed; draws and vertex and index
// buffers belong to render passes.
type Command struct {
	Op            Op
	Format        IndexFormat
	Slot          uint32
	ID            uint64
	Offset        uint64
	Index         uint32
	Count         uint32
	Instances     uint32
	First         uint32
	FirstInstance uint32
	BaseVertex    int32
}

// LoadOp says what a pass does with an attachment's old contents.
type LoadOp uint8

// Load ops.
const (
	LoadClear LoadOp = iota
	LoadKeep
)

// Color is an RGBA colour with float components.
type Color struct{ R, G, B, A float64 }

// ColorAttachment is the colour target of a render pass: one mip level of
// one array layer of Target.
type ColorAttachment struct {
	// Resolve, when nonzero, receives the average of the multisampled
	// target at the end of this pass, in layer and mip zero.
	Resolve TextureID
	Target  TextureID
	Load    LoadOp
	Clear   Color
	Layer   uint32
	Mip     uint32
}

// DepthAttachment is the depth target of a render pass. With reverse-Z the
// clear value is 0 ([DepthClearReverseZ]). Layer picks an array layer
// (shadow-map arrays).
type DepthAttachment struct {
	Target TextureID
	Load   LoadOp
	Clear  float32
	Layer  uint32
}

// ScissorRect restricts rasterization in attachment pixels. The zero
// value leaves the viewport unchanged. Attachment clears ignore it.
type ScissorRect struct {
	X, Y, Width, Height uint32
}

// Fits reports whether the rectangle is disabled or inside the drawn area.
func (s ScissorRect) Fits(w, h uint32) bool {
	return s == (ScissorRect{}) || s.Width > 0 && s.Height > 0 &&
		s.X < w && s.Y < h && s.Width <= w-s.X && s.Height <= h-s.Y
}

// ScissorDevice reports support for a scissor independent of the viewport.
type ScissorDevice interface {
	SupportsPassScissor() bool
}

// RenderPassDesc describes a render pass with one colour target and an
// optional depth target. A pass with no colour target (Color.Target 0)
// and a depth target is depth-only.
//
// Width and Height, when not zero, confine the pass's drawing to the
// top-left Width by Height pixels of its attachments: they are the
// viewport and the scissor rectangle. A view's render targets are
// allocated in size buckets, larger than the view (§15.11), so the passes
// on them set the view's size here. A clear still clears the whole
// attachment.
type RenderPassDesc struct {
	Scissor       ScissorRect
	Label         string
	Color         ColorAttachment
	HasDepth      bool
	Depth         DepthAttachment
	Width, Height uint32
	// ShadingRate, when not zero, is a texture with a [ShadingRate] for each
	// tile of the attachments ([ShadingRateDevice]). It covers all of them, and
	// the pipelines of the pass have [PipelineDesc].ShadingRate.
	ShadingRate TextureID
}

// NativeCompute records a trusted provider outside a render or compute
// pass. Handles are borrowed only while Record runs. Vulkan providers
// receive the physical device, device, command buffer and VkImages in
// GENERAL layout, in the order of Storage. Restore GENERAL before returning.
// Metal providers receive zero, MTLDevice, MTLCommandBuffer and MTLTextures.
// DX12 providers receive zero, ID3D12Device, a graphics command list and
// ID3D12Resource pointers in COPY_SOURCE. Restore COPY_SOURCE before returning.
// Do not end, submit or retain the command buffer, or reenter the device.
type NativeCompute struct {
	Backend Backend
	Storage []TextureID
	Record  func(physical, device, command uintptr, images []uintptr) error
}

// Native appends a device-specific compute job. An incompatible backend
// rejects the command rather than running a substitute.
func (l *CommandList) Native(pass NativeCompute) {
	l.NativePasses = append(l.NativePasses, pass)
	l.Cmds = append(l.Cmds, Command{Op: OpNativeCompute, Index: uint32(len(l.NativePasses) - 1)})
}

// CommandList is a reusable list of commands. Reset keeps the backing
// arrays, so recording a frame of the same size again allocates nothing.
type CommandList struct {
	NativePasses []NativeCompute
	Passes       []RenderPassDesc
	Cmds         []Command
}

// Reset empties the list and keeps its capacity.
func (l *CommandList) Reset() {
	clear(l.NativePasses)
	l.NativePasses = l.NativePasses[:0]
	l.Passes = l.Passes[:0]
	l.Cmds = l.Cmds[:0]
}

// Len returns the number of commands.
func (l *CommandList) Len() int { return len(l.Cmds) }

// BeginPass starts a render pass.
func (l *CommandList) BeginPass(desc RenderPassDesc) {
	l.Passes = append(l.Passes, desc)
	l.Cmds = append(l.Cmds, Command{Op: OpBeginPass, Index: uint32(len(l.Passes) - 1)})
}

// EndPass ends the current render pass.
func (l *CommandList) EndPass() { l.Cmds = append(l.Cmds, Command{Op: OpEndPass}) }

// SetScissor replaces the scissor inside a render pass, keeping its viewport.
// Requires a ScissorDevice and a nonempty rectangle within the drawn area.
func (l *CommandList) SetScissor(q ScissorRect) {
	l.Cmds = append(l.Cmds, Command{Op: OpSetScissor, First: q.X, FirstInstance: q.Y, Count: q.Width, Instances: q.Height})
}

// Scissor returns the rectangle recorded by SetScissor.
func (c Command) Scissor() ScissorRect {
	return ScissorRect{X: c.First, Y: c.FirstInstance, Width: c.Count, Height: c.Instances}
}

// SetPipeline binds a pipeline.
func (l *CommandList) SetPipeline(p PipelineID) {
	l.Cmds = append(l.Cmds, Command{Op: OpSetPipeline, ID: uint64(p)})
}

// SetBindGroup binds g at group index group.
func (l *CommandList) SetBindGroup(group uint32, g BindGroupID) {
	l.Cmds = append(l.Cmds, Command{Op: OpSetBindGroup, Slot: group, ID: uint64(g)})
}

// SetVertexBuffer binds b at slot from offset bytes on.
func (l *CommandList) SetVertexBuffer(slot uint32, b BufferID, offset uint64) {
	l.Cmds = append(l.Cmds, Command{Op: OpSetVertexBuffer, Slot: slot, ID: uint64(b), Offset: offset})
}

// SetIndexBuffer binds the index buffer.
func (l *CommandList) SetIndexBuffer(b BufferID, f IndexFormat, offset uint64) {
	l.Cmds = append(l.Cmds, Command{Op: OpSetIndexBuffer, ID: uint64(b), Format: f, Offset: offset})
}

// Draw draws non-indexed primitives.
func (l *CommandList) Draw(vertices, instances, firstVertex, firstInstance uint32) {
	l.Cmds = append(l.Cmds, Command{Op: OpDraw, Count: vertices, Instances: instances,
		First: firstVertex, FirstInstance: firstInstance})
}

// BeginCompute opens a compute pass; [CommandList.EndPass] closes it.
func (l *CommandList) BeginCompute() { l.Cmds = append(l.Cmds, Command{Op: OpBeginCompute}) }

// Dispatch runs the compute pipeline over x by y by z workgroups.
func (l *CommandList) Dispatch(x, y, z uint32) {
	l.Cmds = append(l.Cmds, Command{Op: OpDispatch, Count: x, Instances: y, First: z})
}

// DispatchIndirect runs the compute pipeline over the workgroup counts at
// offset in b, a buffer with [BufferIndirect].
func (l *CommandList) DispatchIndirect(b BufferID, offset uint64) {
	l.Cmds = append(l.Cmds, Command{Op: OpDispatchIndirect, ID: uint64(b), Offset: offset})
}

// DrawIndirect draws with the arguments at offset in b (four uint32s), a
// buffer with [BufferIndirect]: the GPU can write the draw itself.
func (l *CommandList) DrawIndirect(b BufferID, offset uint64) {
	l.Cmds = append(l.Cmds, Command{Op: OpDrawIndirect, ID: uint64(b), Offset: offset})
}

// DrawIndexedIndirect draws indexed primitives with the arguments at
// offset in b (five 32-bit values), a buffer with [BufferIndirect].
func (l *CommandList) DrawIndexedIndirect(b BufferID, offset uint64) {
	l.Cmds = append(l.Cmds, Command{Op: OpDrawIndexedIndirect, ID: uint64(b), Offset: offset})
}

// CountedDrawsFit checks the aligned count word and every possible
// indexed draw. Check the maximum, even when the GPU might emit zero.
func (c Command) CountedDrawsFit(size uint64) bool {
	return c.Offset%4 == 0 && c.Count != 0 && c.Offset <= size &&
		4+uint64(c.Count)*20 <= size-c.Offset
}

// MultiDrawIndexedIndirectCount uses a count word and up to maxDraws
// indexed records in one buffer. The first record begins at offset+4.
// Requires FeatureMultiDrawIndirectCount and FeatureMultiDrawIndirect.
func (l *CommandList) MultiDrawIndexedIndirectCount(b BufferID, offset uint64, maxDraws uint32) {
	l.Cmds = append(l.Cmds, Command{Op: OpDrawIndexedIndirectCount, ID: uint64(b), Offset: offset, Count: maxDraws})
}

// MultiDrawIndexedIndirect draws count consecutive 20-byte argument
// records at offset in b as DrawIndexedIndirect does; the device needs
// [FeatureMultiDrawIndirect] when count is above 1.
func (l *CommandList) MultiDrawIndexedIndirect(b BufferID, offset uint64, count uint32) {
	l.Cmds = append(l.Cmds, Command{Op: OpDrawIndexedIndirect, ID: uint64(b), Offset: offset, Count: count})
}

// DrawIndexed draws indexed primitives.
func (l *CommandList) DrawIndexed(indices, instances, firstIndex uint32, baseVertex int32, firstInstance uint32) {
	l.Cmds = append(l.Cmds, Command{Op: OpDrawIndexed, Count: indices, Instances: instances,
		First: firstIndex, BaseVertex: baseVertex, FirstInstance: firstInstance})
}
