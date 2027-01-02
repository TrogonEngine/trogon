package gfx

import "github.com/trogonengine/trogon/foundation/core"

// CapSurface is provided by a window plugin (plugins/window) that shows the
// engine's frames in a window. The provider stores a [Surface] resource in
// Init. A GPU backend lists it in OptionalAfter, so it starts after the
// window and can draw into the window when there is one.
const CapSurface core.Capability = "gfx.surface"

// Surface is a window's presentable surface, as the window plugin hands it
// to the GPU backend. The two plugins never import each other; they meet
// through this interface and the App's resources.
//
// The window library owns the swapchain: it acquires the image of each
// frame, reconfigures the surface after a resize or a DPI change, recreates
// it after a loss, and presents. With gogpu it also owns the GPU device
// (§1), so the backend adopts that device instead of opening its own.
//
// The native objects cross as any: contracts/ may not name a third-party
// type (§2). Only the backend built for the same library looks inside.
type Surface interface {
	// Host returns the GPU objects the window library created, in the
	// library's own types (for gogpu, a gpucontext.DeviceProvider), or nil
	// when it created none. The engine itself never looks inside.
	Host() any
	// Frame returns the swapchain image of the frame being drawn, as the
	// library's own texture view, and its size in physical pixels. ok is
	// false when there is no image: outside the draw half, while the
	// window is minimized, or while the surface is lost. Calling Frame
	// acquires the image, so call it only to draw into it.
	Frame() (view any, width, height uint32, ok bool)
}

// SurfaceTexture is the swapchain image of the current frame as a texture
// handle. The handle is valid until the draw half ends; the window library,
// not the device, owns the image.
type SurfaceTexture struct {
	Texture       TextureID
	Width, Height uint32
	Format        TextureFormat
}

// SurfaceDevice is a [Device] that can draw into a window's surface. The
// wgpu backend is one when a [Surface] was present at Init; the null device
// always is one, with a surface of a fixed size, so tests can draw a
// surface view with no window.
type SurfaceDevice interface {
	Device
	// AcquireSurface returns the current frame's swapchain image. ok is
	// false, with a nil error, when there is no image this frame (see
	// [Surface.Frame]); the renderer then skips the view.
	AcquireSurface() (t SurfaceTexture, ok bool, err error)
	// SurfaceFormat is the format of the swapchain images, known before
	// the first frame so pipelines can be built ahead of it.
	SurfaceFormat() TextureFormat
}
