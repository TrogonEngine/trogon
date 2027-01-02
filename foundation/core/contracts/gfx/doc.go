// Package gfx is the renderer-facing contract (Tier 1).
//
// It has two layers:
//
//   - [Device] is a small, backend-neutral GPU interface: resources by
//     handle, a plain-data [CommandList], submission indices as fences, and
//     texture readback. The plugins under plugins/render (wgpu, null)
//     implement it and provide the [CapDevice] capability.
//   - [Renderer] is the engine's renderer: an ordered pass list, a pipeline
//     cache, deferred deletion and offscreen capture. It consumes a
//     [FramePacket], a plain data struct the simulation fills. plugins/render
//     implements it on top of any Device and provides [CapRenderer].
//
// Every handle here is a uint64 with no pointer inside, so handles can be
// stored in components and frame packets. Depth uses reverse-Z by default
// (see [PerspectiveReverseZ]).
//
// See docs/blueprint/06-rendering.md.
package gfx

import "github.com/trogonengine/trogon/foundation/core"

// Capabilities supplied by the render plugins.
const (
	// CapDevice is provided by a GPU backend plugin (plugins/render/wgpu or
	// plugins/render/null). The provider stores a [Device] resource.
	CapDevice core.Capability = "gfx.device"
	// CapRenderer is provided by plugins/render. The provider stores a
	// [Renderer] resource.
	CapRenderer core.Capability = "gfx.renderer"
)

// Error is the type of this package's sentinel errors. Match them with
// errors.Is; backends wrap them with context.
type Error string

// Error implements the error interface.
func (e Error) Error() string { return string(e) }

// Sentinel errors.
const (
	// ErrNoAdapter reports that no adapter of the requested backend exists
	// on this machine. Tests skip on it.
	ErrNoAdapter Error = "gfx: no adapter for the requested backend"
	// ErrUnknownBackend reports a backend name the device plugin does not
	// know.
	ErrUnknownBackend Error = "gfx: unknown backend"
	// ErrClosed reports a call on a closed device or renderer.
	ErrClosed Error = "gfx: closed"
	// ErrInvalidHandle reports a zero, stale or foreign handle.
	ErrInvalidHandle Error = "gfx: invalid handle"
	// ErrLeakedHandles reports resources still alive when a device closed.
	ErrLeakedHandles Error = "gfx: leaked GPU handles"
	// ErrUnsupported reports a format or feature the device cannot do.
	ErrUnsupported Error = "gfx: unsupported"
	// ErrTooManyVariants reports a shader whose feature permutations exceed
	// the pipeline cache's cap.
	ErrTooManyVariants Error = "gfx: too many shader variants"
	// ErrUnknownShader reports a pipeline key naming an unregistered shader.
	ErrUnknownShader Error = "gfx: unknown shader"
	// ErrDeviceLost reports a GPU device lost for good where the engine
	// cannot rebuild it in place: the window's device, which gogpu owns
	// and whose loss ends gogpu's run (decision 0020). The process writes a
	// crash report and relaunches.
	ErrDeviceLost Error = "gfx: GPU device lost"
)
