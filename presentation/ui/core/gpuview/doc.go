// Package gpuview provides a GPU-rendered view for external content: 3D scenes,
// video playback, compute visualization, or custom shader output.
//
// GPUView uses the Flutter Texture widget pattern: the widget owns an
// offscreen GPU texture, an external renderer (e.g., g3d.Renderer, a video
// decoder, a compute shader) draws into it, and the Layer Tree compositor
// blits it to the surface via [compositor.ExternalTextureLayer].
//
// # Usage
//
// The widget does NOT import any specific 3D engine or renderer. Instead,
// the [OnRender] functional option takes a callback that receives the
// texture view as an opaque [gpucontext.TextureView] handle. The consumer
// converts it to its concrete type (e.g., *wgpu.TextureView) as needed.
//
//	view := gpuview.New(
//	    gpuview.Size(640, 480),
//	    gpuview.OnResize(func(width, height int) {
//	        // Recreate depth buffers and the projection for width×height.
//	    }),
//	    gpuview.OnRender(func(tv gpucontext.TextureView) {
//	        // Render 3D scene, video frame, or shader output into tv.
//	    }),
//	)
//
// # Texture Contract
//
// Size. [Size] is the preferred size in logical pixels; the parent's
// constraints decide the laid-out size, reported by [Widget.ViewportSize].
// The texture is that size times the window scale factor, rounded to the
// nearest pixel, and [Widget.TextureSize] reports it in physical pixels.
// When the laid-out size or the scale factor changes, the next Draw
// releases the texture, allocates one of the new size, calls [OnResize]
// with it and re-renders. A view laid out to zero width or height holds no
// texture and does not render.
//
// Placement. The compositor draws the texture over the view's
// [widget.WidgetBase.ScreenBounds]: at ScreenOrigin, ViewportSize logical
// pixels, one texel per physical pixel (to rounding at fractional scales). A pointer at window position p is at
// texel (p - ScreenOrigin) × TextureSize / ViewportSize.
//
// Format. The texture comes from the Context's [widget.GPUTextureProvider],
// on the GPU device the UI renders with; render into it with that device.
// The desktop render loop allocates BGRA8Unorm (not sRGB), one mip level,
// one sample, usable as a render attachment, a sampled texture and a copy
// source or destination. The compositor blends it with premultiplied alpha:
// write opaque pixels, or premultiply.
//
// Ownership. The widget owns the texture. The producer renders into the view
// passed to [OnRender] and must not release it or keep it past the next
// [OnResize], [Widget.Release] or unmount, which free it.
//
// Rendering. OnRender runs during Draw on the UI goroutine, after a new
// texture is allocated, after [Widget.Invalidate], and every frame with
// [Continuous]. Record and submit the GPU work on the same device before
// returning: the compositor samples the texture later in the same frame.
//
// # Continuous vs On-Demand Rendering
//
// By default, the view renders on-demand (only when explicitly
// invalidated via [Widget.Invalidate]). Use [Continuous](true) for
// content that changes every frame (animations, real-time 3D).
//
// # Enterprise References
//
//   - Flutter: TextureLayer (rendering/layer.dart), Texture widget (widgets/texture.dart)
//   - Android: TextureView (android.view.TextureView), SurfaceTexture
//   - Chrome: TextureLayer (cc/layers/texture_layer.h)
package gpuview
