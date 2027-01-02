package scene3d

import (
	"errors"
	"fmt"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// ComputeBuffer describes a group-zero storage binding. Size is in bytes
// and must be a positive multiple of four. ReadOnly limits shader access,
// not uploads by the host.
type ComputeBuffer struct {
	Size     uint64
	ReadOnly bool
}

// Compute owns a reusable WGSL pipeline and its storage buffers. Use it
// on the device's frame thread and close it before closing the device.
type Compute struct {
	device    gfx.Device
	resources []gfx.Resource
	buffers   []gfx.BindGroupEntry
	group     gfx.BindGroupID
	pipeline  gfx.PipelineID
	last      gfx.SubmissionIndex
}

// NewCompute compiles an application-supplied WGSL compute entry named
// main. Bindings are numbered from zero in descriptor order. A device
// from render.Renderer.Device() can be shared with the scene renderer.
func NewCompute(dev gfx.Device, wgsl string, buffers ...ComputeBuffer) (*Compute, error) {
	if dev == nil || wgsl == "" || len(buffers) == 0 {
		return nil, errors.New("scene3d: compute needs a device, WGSL and storage bindings")
	}
	limits := dev.Caps().Limits
	if uint64(len(buffers)) > min(limits.MaxStorageBuffersPerShaderStage, limits.MaxBindingsPerBindGroup) {
		return nil, fmt.Errorf("scene3d: excessive compute bindings: %w", gfx.ErrUnsupported)
	}
	layout := gfx.BindGroupLayoutDesc{Label: "scene3d.compute"}
	for i, b := range buffers {
		if b.Size == 0 || b.Size%4 != 0 || b.Size > min(limits.MaxStorageBufferBindingSize, limits.MaxBufferSize) {
			return nil, fmt.Errorf("scene3d: invalid compute buffer size at binding %d", i)
		}
		kind := gfx.BindingStorageBuffer
		if b.ReadOnly {
			kind = gfx.BindingReadOnlyStorageBuffer
		}
		layout.Entries = append(layout.Entries, gfx.BindingLayout{Binding: uint32(i), Visibility: gfx.StageCompute, Type: kind, MinBindingSize: b.Size})
	}
	c := &Compute{device: dev}
	fail := func(err error) (*Compute, error) { return nil, errors.Join(err, c.Close()) }
	shader, err := dev.CreateShader(&gfx.ShaderDesc{Label: layout.Label, WGSL: wgsl})
	if err != nil {
		return fail(err)
	}
	c.resources = append(c.resources, shader.Resource())
	groupLayout, err := dev.CreateBindGroupLayout(&layout)
	if err != nil {
		return fail(err)
	}
	c.resources = append(c.resources, groupLayout.Resource())
	c.pipeline, err = dev.CreateComputePipeline(&gfx.ComputePipelineDesc{Label: layout.Label, Shader: shader, Entry: "main", BindGroupLayouts: []gfx.BindGroupLayoutID{groupLayout}})
	if err != nil {
		return fail(err)
	}
	c.resources = append(c.resources, c.pipeline.Resource())
	for i, b := range buffers {
		id, err := dev.CreateBuffer(&gfx.BufferDesc{Label: layout.Label, Size: b.Size, Usage: gfx.BufferStorage | gfx.BufferCopyDst | gfx.BufferCopySrc})
		if err != nil {
			return fail(err)
		}
		c.resources = append(c.resources, id.Resource())
		c.buffers = append(c.buffers, gfx.BindGroupEntry{Binding: uint32(i), Buffer: id, Size: b.Size})
	}
	c.group, err = dev.CreateBindGroup(&gfx.BindGroupDesc{Label: layout.Label, Layout: groupLayout, Entries: c.buffers})
	if err != nil {
		return fail(err)
	}
	c.resources = append(c.resources, c.group.Resource())
	return c, nil
}

func (c *Compute) binding(slot int, offset uint64, n int) (gfx.BufferID, error) {
	if c.device == nil {
		return 0, gfx.ErrClosed
	}
	if slot < 0 || slot >= len(c.buffers) || offset%4 != 0 || n == 0 || n%4 != 0 || offset > c.buffers[slot].Size || uint64(n) > c.buffers[slot].Size-offset {
		return 0, errors.New("scene3d: invalid compute binding or byte range")
	}
	return c.buffers[slot].Buffer, nil
}

// Write queues an aligned upload before the next dispatch.
func (c *Compute) Write(slot int, offset uint64, data []byte) error {
	b, err := c.binding(slot, offset, len(data))
	if err != nil {
		return err
	}
	return c.device.WriteBuffer(b, offset, data)
}

// Read waits for submitted work and copies an aligned byte range.
func (c *Compute) Read(slot int, offset uint64, dst []byte) error {
	b, err := c.binding(slot, offset, len(dst))
	if err != nil {
		return err
	}
	r, ok := c.device.(gfx.BufferReader)
	if !ok {
		return gfx.ErrUnsupported
	}
	return r.ReadBuffer(b, offset, dst)
}

// Dispatch submits a grid of workgroups without waiting for readback.
func (c *Compute) Dispatch(x, y, z uint32) error {
	if c.device == nil {
		return gfx.ErrClosed
	}
	if min(x, y, z) == 0 || uint64(max(x, y, z)) > c.device.Caps().Limits.MaxComputeWorkgroupsPerDimension {
		return errors.New("scene3d: invalid compute workgroup count")
	}
	var list gfx.CommandList
	list.BeginCompute()
	list.SetPipeline(c.pipeline)
	list.SetBindGroup(0, c.group)
	list.Dispatch(x, y, z)
	list.EndPass()
	index, err := c.device.Submit(&list)
	if err == nil {
		c.last = index
	}
	return err
}

// Close waits for the last dispatch and releases owned resources.
func (c *Compute) Close() error {
	if c.device == nil {
		return nil
	}
	var err error
	if c.last > c.device.Completed() {
		err = c.device.Wait(c.last)
	}
	for i := len(c.resources) - 1; i >= 0; i-- {
		err = errors.Join(err, c.device.Release(c.resources[i]))
	}
	c.device = nil
	return err
}
