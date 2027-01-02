package gpuview

import "github.com/gogpu/gpucontext"

// Option configures a GPUView widget during construction.
type Option func(*config)

// config holds the resolved configuration for a GPUView widget.
type config struct {
	width      int
	height     int
	onRender   func(view gpucontext.TextureView)
	onResize   func(width, height int)
	continuous bool
}

// defaultConfig returns a config with sensible defaults.
func defaultConfig() config {
	return config{
		width:  320,
		height: 240,
	}
}

// Size sets the preferred viewport size in logical pixels. The parent's
// constraints decide the laid-out size (an expanded view fills its slot),
// and the texture follows the laid-out size; see [Widget.ViewportSize].
// Default is 320x240.
func Size(w, h int) Option {
	return func(c *config) {
		if w > 0 {
			c.width = w
		}
		if h > 0 {
			c.height = h
		}
	}
}

// OnRender sets the callback invoked each time the view needs to
// render a new frame. The callback receives the offscreen texture view
// that the producer should render into.
//
// The callback is invoked during the Draw phase. The texture is
// [Widget.TextureSize] physical pixels; [OnResize] reports each new size
// before the first OnRender into that texture. The producer is responsible
// for issuing GPU commands that write to the provided texture view.
func OnRender(fn func(view gpucontext.TextureView)) Option {
	return func(c *config) {
		c.onRender = fn
	}
}

// OnResize sets the callback invoked when the view allocates a texture: on
// the first draw, and whenever the laid-out size or the window scale factor
// changes. width and height are the new texture size in physical pixels.
//
// By the time OnResize runs, the previous texture has been released; drop
// any view or per-size resources (depth buffers, projection) kept for it.
// OnRender follows in the same Draw with the new texture.
func OnResize(fn func(width, height int)) Option {
	return func(c *config) {
		c.onResize = fn
	}
}

// Continuous sets whether the view re-renders every frame (true) or
// only on-demand when explicitly invalidated (false, default).
//
// Use Continuous(true) for real-time 3D scenes, video playback, or any
// content that changes every frame. Use the default (false) for static
// content that only updates in response to explicit signals.
func Continuous(v bool) Option {
	return func(c *config) {
		c.continuous = v
	}
}
