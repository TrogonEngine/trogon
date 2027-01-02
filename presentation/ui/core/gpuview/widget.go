package gpuview

import (
	"github.com/gogpu/gpucontext"
	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Widget provides a GPU-rendered view for external content: 3D scenes, video,
// compute visualization, or custom shader output. Uses the Flutter Texture
// widget pattern: the widget owns an offscreen GPU texture, an external
// renderer draws into it, and the Layer Tree compositor blits it to the surface.
//
// The widget is a RepaintBoundary for compositor isolation — re-rendering
// the external content does not invalidate sibling widgets.
//
// The texture follows the laid-out size and the window scale factor; see
// the package documentation for the contract between the widget and the
// producer that renders into it.
//
// Widget implements [widget.Lifecycle] for GPU resource cleanup on unmount.
type Widget struct {
	widget.WidgetBase

	cfg     config
	texture gpucontext.TextureView
	release func()
	dirty   bool

	// texWidth and texHeight are the texture size in physical pixels.
	// Texture creation is deferred until Draw, when the Context's
	// GPUTextureProvider and scale factor are available.
	texWidth, texHeight int

	// laidOut reports whether Layout has run, so ViewportSize can tell
	// "not laid out yet" from "laid out to zero".
	laidOut bool
}

// Verify interface compliance at compile time.
var (
	_ widget.Widget    = (*Widget)(nil)
	_ widget.Lifecycle = (*Widget)(nil)
)

// New creates a new GPUView widget with the given options.
func New(opts ...Option) *Widget {
	cfg := defaultConfig()
	for _, o := range opts {
		o(&cfg)
	}

	w := &Widget{
		cfg:   cfg,
		dirty: true,
	}
	w.SetVisible(true)
	w.SetEnabled(true)
	w.SetRepaintBoundary(true)
	return w
}

// Layout returns the preferred [Size], constrained by the parent. A new
// size invalidates the view so the next Draw resizes the texture.
func (w *Widget) Layout(_ widget.Context, constraints geometry.Constraints) geometry.Size {
	preferred := geometry.Sz(float32(w.cfg.width), float32(w.cfg.height))
	size := constraints.Constrain(preferred)
	w.laidOut = true
	if size != w.Bounds().Size() {
		w.Invalidate()
	}
	return size
}

// Draw renders the view content. The GPU texture is allocated via the
// Context's [widget.GPUTextureProvider] on the first call, and again
// whenever the laid-out size or the scale factor changes. The OnRender
// callback is invoked only when the view is dirty or in continuous mode.
func (w *Widget) Draw(ctx widget.Context, _ widget.Canvas) {
	if !w.IsVisible() {
		return
	}

	w.syncTexture(ctx)

	// Skip rendering if texture was not created (headless, no GPU).
	if w.texture.IsNil() {
		return
	}

	// Invoke render callback when dirty or continuous.
	if w.dirty || w.cfg.continuous {
		if w.cfg.onRender != nil {
			w.cfg.onRender(w.texture)
		}
		w.dirty = false
	}

	// Request next frame for continuous rendering.
	if w.cfg.continuous {
		if sched, ok := ctx.(widget.AnimationScheduler); ok {
			sched.ScheduleAnimationFrame()
		}
		w.SetNeedsRedraw(true)
	}
}

// Event handles input events. GPUView does not consume events by default.
func (w *Widget) Event(_ widget.Context, _ event.Event) bool {
	return false
}

// Children returns nil — GPUView is a leaf widget.
func (w *Widget) Children() []widget.Widget {
	return nil
}

// Mount is called when the widget is added to the tree (Lifecycle interface).
func (w *Widget) Mount(_ widget.Context) {
	// Texture creation happens on first Draw, not Mount, because
	// the GPUTextureProvider may not be available yet during mount.
}

// Unmount is called when the widget is removed from the tree (Lifecycle interface).
// Frees the GPU texture to prevent resource leaks.
func (w *Widget) Unmount() {
	w.Release()
}

// Invalidate marks the view as needing a re-render on the next frame.
// Use this for on-demand rendering when the external content has changed.
func (w *Widget) Invalidate() {
	w.dirty = true
	w.SetNeedsRedraw(true)
}

// Texture returns the offscreen GPU texture view. Returns a nil/zero-value
// TextureView if the texture has not been initialized yet (before first Draw).
func (w *Widget) Texture() gpucontext.TextureView {
	return w.texture
}

// ViewportSize returns the size the texture is composited at, in logical
// pixels: the laid-out size, or the preferred [Size] before the first
// layout. Fractions of a pixel are dropped, as for every boundary.
func (w *Widget) ViewportSize() (width, height int) {
	size := w.Bounds().Size()
	if !w.laidOut && size.IsEmpty() {
		return w.cfg.width, w.cfg.height
	}
	return int(size.Width), int(size.Height)
}

// TextureSize returns the size of the current texture in physical pixels:
// [Widget.ViewportSize] times the window scale factor, rounded to the
// nearest pixel. It returns 0, 0 while no texture is allocated.
func (w *Widget) TextureSize() (width, height int) {
	return w.texWidth, w.texHeight
}

// IsContinuous reports whether the view renders every frame.
func (w *Widget) IsContinuous() bool {
	return w.cfg.continuous
}

// SetContinuous changes the continuous rendering mode at runtime.
func (w *Widget) SetContinuous(v bool) {
	w.cfg.continuous = v
	if v {
		w.SetNeedsRedraw(true)
	}
}

// Release frees the GPU texture. Must be called when the widget is removed
// from the tree to prevent resource leaks. Called automatically by Unmount.
func (w *Widget) Release() {
	if w.release != nil {
		w.release()
		w.release = nil
	}
	w.texture = gpucontext.TextureView{}
	w.texWidth, w.texHeight = 0, 0
}

// Accessible returns accessibility information for the view.
func (w *Widget) Accessible() a11y.Accessible {
	return &viewAccessible{}
}

// syncTexture makes the texture match the viewport size times the scale
// factor, allocating it via the Context's GPUTextureProvider. A new texture
// is reported through OnResize and marks the view dirty. Allocation is
// retried on the next Draw if the provider is missing or fails.
func (w *Widget) syncTexture(ctx widget.Context) {
	vw, vh := w.ViewportSize()
	pw, ph := physicalSize(vw, vh, contextScale(ctx))
	if !w.texture.IsNil() && pw == w.texWidth && ph == w.texHeight {
		return
	}
	w.Release()
	if pw <= 0 || ph <= 0 {
		return
	}

	provider, ok := ctx.(widget.GPUTextureProvider)
	if !ok {
		return
	}
	texAny, release := provider.CreateGPUTexture(pw, ph)
	tex, ok := texAny.(gpucontext.TextureView)
	if !ok || tex.IsNil() {
		// No GPU, or an unexpected type: release if possible and bail.
		if release != nil {
			release()
		}
		return
	}

	w.texture = tex
	w.release = release
	w.texWidth, w.texHeight = pw, ph
	w.dirty = true
	if w.cfg.onResize != nil {
		w.cfg.onResize(pw, ph)
	}
}

// contextScale returns the context's scale factor, or 1 without one.
func contextScale(ctx widget.Context) float64 {
	if ctx == nil {
		return 1
	}
	if s := float64(ctx.Scale()); s > 0 {
		return s
	}
	return 1
}

// physicalSize converts a logical size to physical pixels, rounding to the
// nearest pixel the same way the render loop sizes boundary textures.
func physicalSize(w, h int, scale float64) (int, int) {
	return int(float64(w)*scale + 0.5), int(float64(h)*scale + 0.5)
}

// viewAccessible provides accessibility info for the GPU view widget.
type viewAccessible struct{}

func (va *viewAccessible) AccessibilityRole() a11y.Role        { return a11y.RoleImage }
func (va *viewAccessible) AccessibilityLabel() string          { return "GPU View" }
func (va *viewAccessible) AccessibilityHint() string           { return "" }
func (va *viewAccessible) AccessibilityValue() string          { return "" }
func (va *viewAccessible) AccessibilityState() a11y.State      { return a11y.State{} }
func (va *viewAccessible) AccessibilityActions() []a11y.Action { return nil }
