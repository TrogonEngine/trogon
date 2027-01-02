// Package desktop provides a managed render loop for gogpu/ui applications
// running inside a [github.com/trogonengine/platform] desktop window.
//
// Without this package, host applications must manually create a ggcanvas,
// handle resize, draw the background, call [app.App.Frame], translate the
// widget canvas, and present to the GPU surface. This results in 50-60 lines
// of render boilerplate in every example and application.
//
// desktop.Run encapsulates the entire rendering pipeline into a single call:
//
//	gogpuApp := gogpu.NewApp(gogpu.DefaultConfig().WithTitle("My App"))
//	uiApp := app.New(
//	    app.WithWindowProvider(gogpuApp),
//	    app.WithPlatformProvider(gogpuApp),
//	    app.WithEventSource(gogpuApp.EventSource()),
//	    app.WithRenderMode(app.RenderModeFrameworkManaged),
//	)
//	uiApp.SetRoot(buildUI())
//	if err := desktop.Run(gogpuApp, uiApp); err != nil {
//	    log.Fatal(err)
//	}
//
// The framework controls the entire rendering pipeline: ggcanvas lifecycle,
// background clear (in FrameworkManaged mode), widget drawing, and GPU
// surface presentation.
//
// # Render Modes
//
// In [app.RenderModeHostManaged] (default), desktop.Run draws a light-gray
// background before calling DrawTo, matching the behavior of existing examples.
//
// In [app.RenderModeFrameworkManaged], desktop.Run does NOT draw a background.
// The framework's DrawTo handles background clearing via the theme color.
// This mode enables frame skip (zero CPU when idle) and future incremental
// dirty-region rendering.
//
// # Drawing Into a Host's Frame
//
// A host that owns the window, the GPU device and the frame loop — a game
// engine, for example — uses a [Renderer] instead of Run. Once per frame the
// host calls [Renderer.Draw] with the texture view to draw into: the current
// swapchain image after its scene pass, or a texture of its own for a widget
// placed in the world. The UI renders with the host's device and never
// presents.
//
//	uiApp := app.New(app.WithWindowProvider(host)) // size and scale factor
//	uiApp.SetRoot(buildUI())                       // transparent where the scene shows
//	ui, err := desktop.NewRenderer(host.GPUContextProvider(), uiApp)
//	...
//	// in the host's frame, after its scene pass on view:
//	err = ui.Draw(desktop.Target{
//	    View:    gpucontext.NewTextureView(unsafe.Pointer(view)), // *wgpu.TextureView
//	    Width:   width, // physical pixels
//	    Height:  height,
//	    LoadOp:  gputypes.LoadOpLoad, // keep the scene; LoadOpClear fills it first
//	    Encoder: encoder,             // optional: record into the host's encoder
//	})
//
// The target must be BGRA8Unorm; the UI is blended with premultiplied alpha.
// [Target] documents each field, including who submits.
//
// # GPU Acceleration
//
// If [github.com/trogonengine/canvas/gpu] is imported via blank import, GPU SDF
// acceleration is active. desktop.Run configures the surface target for
// zero-copy GPU-direct rendering when the backend supports it, and falls
// back to the universal CPU-readback path otherwise.
//
// # Resource Cleanup
//
// desktop.Run registers an OnClose callback that releases the GPU accelerator
// and ggcanvas resources. The ggcanvas is also auto-tracked by gogpu's
// ResourceTracker for additional safety.
package desktop
