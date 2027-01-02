package desktop

import (
	"errors"
	"fmt"
	"image"
	"log"
	"math"
	"slices"

	"github.com/gogpu/gpucontext"
	"github.com/gogpu/gputypes"
	gg "github.com/trogonengine/canvas"
	wgpu "github.com/trogonengine/gpu"
	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/drawing/render"
	"github.com/trogonengine/trogon/presentation/ui/internal/rastercache"
)

// Errors returned by [NewRenderer] and [Renderer.Draw].
var (
	// ErrNoAccelerator means no gg GPU accelerator is registered. Import
	// github.com/trogonengine/canvas/gpu (blank import) to register it.
	ErrNoAccelerator = errors.New("desktop: no gg GPU accelerator registered (import _ \"github.com/trogonengine/canvas/gpu\")")

	// ErrRendererClosed is returned by Draw after Close.
	ErrRendererClosed = errors.New("desktop: renderer is closed")

	// ErrInvalidTarget is returned by Draw for a Target without a view, with
	// a zero extent, or with a LoadOp other than Load or Clear.
	ErrInvalidTarget = errors.New("desktop: invalid render target")
)

// Target is the texture a [Renderer] draws one frame of UI into.
//
// The host owns the view, the frame and presentation: the Renderer never
// acquires, presents or releases the target.
type Target struct {
	// View is the color attachment, a *wgpu.TextureView handle on the
	// Renderer's device: the current swapchain image or a texture of the
	// host's. It must be BGRA8Unorm (not sRGB) with RenderAttachment usage;
	// gg's pipelines are built for that format. Blending is premultiplied
	// alpha.
	View gpucontext.TextureView

	// Width and Height are the view's size in physical pixels. The UI covers
	// the window's logical size times its scale factor from the top-left
	// corner, clipped to this extent, whatever [app.App.Zoom] is.
	Width, Height uint32

	// LoadOp says what happens to the view's contents first.
	// gputypes.LoadOpLoad keeps them (the host's 3D scene, say) and blends
	// the UI over them; gputypes.LoadOpClear first fills the view with
	// ClearColor. Any other value is an error.
	LoadOp gputypes.LoadOp

	// ClearColor is the value written by LoadOpClear, unconverted and with
	// premultiplied alpha. The zero value is transparent black.
	ClearColor gputypes.Color

	// Encoder, if set, is a *wgpu.CommandEncoder handle of the host's
	// frame. The passes that write the view are recorded into it, after
	// anything the host recorded so far, and the host finishes and submits
	// it, before the next Draw. Without one, Draw submits those passes on
	// the device's queue before it returns, so the host must already have
	// submitted the work that draws what LoadOpLoad keeps.
	//
	// Either way, the UI's own offscreen textures (one per repaint
	// boundary) are rendered and submitted during Draw.
	Encoder gpucontext.CommandEncoder
}

// Renderer draws a ui App into a frame that the host owns: the host keeps
// the window, the GPU device and the frame loop, and calls [Renderer.Draw]
// once per frame with the texture to draw into. Use it instead of [Run]
// when another renderer (a game engine, say) presents the window, to draw
// the UI over its scene or into one of its textures.
//
// The UI renders with the host's device. The App must have a window
// provider ([app.WithWindowProvider]): its Size is the logical size the UI
// lays out in and its ScaleFactor the physical pixels per logical pixel.
// For a window that is the host window; for a texture, a
// [gpucontext.NullWindowProvider] with the texture's logical size and scale.
//
// The Renderer never paints the theme background: transparent parts of the
// UI show what was in the view (LoadOpLoad) or the ClearColor (LoadOpClear).
//
// A Renderer is not safe for concurrent use. Call it on the goroutine that
// drives the App. gg's GPU accelerator is process-wide and uses one device,
// so every Renderer in a process must use the same one.
type Renderer struct {
	rl     *renderLoop
	device *wgpu.Device
	queue  *wgpu.Queue
	cc     *gg.Context
	scrim  *boundaryTexEntry
	clears []submittedClear // not known to have completed yet
	closed bool
}

// submittedClear is a clear's command buffer and its submission index.
type submittedClear struct {
	cmd   *wgpu.CommandBuffer
	index uint64
}

// NewRenderer returns a Renderer that draws uiApp with the GPU device of
// provider. It points gg's GPU accelerator at that device, so it fails
// with [ErrNoAccelerator] unless github.com/trogonengine/canvas/gpu is imported.
func NewRenderer(provider gpucontext.DeviceProvider, uiApp *app.App) (*Renderer, error) {
	if gg.Accelerator() == nil {
		return nil, ErrNoAccelerator
	}
	r, err := newRenderer(provider, uiApp)
	if err != nil {
		return nil, err
	}
	if err := gg.SetAcceleratorDeviceProvider(provider); err != nil {
		return nil, fmt.Errorf("desktop: share the host device with gg: %w", err)
	}
	return r, nil
}

// newRenderer is NewRenderer without the accelerator. Without one, Draw
// runs the whole frame but writes nothing except the clear.
func newRenderer(provider gpucontext.DeviceProvider, uiApp *app.App) (*Renderer, error) {
	if provider == nil {
		return nil, errors.New("desktop: provider must not be nil")
	}
	if uiApp == nil {
		return nil, errors.New("desktop: uiApp must not be nil")
	}
	device := wgpu.DeviceFromHandle(provider.Device())
	if device == nil {
		return nil, errors.New("desktop: provider has no device")
	}
	queue := wgpu.QueueFromHandle(provider.Queue())
	if queue == nil {
		queue = device.Queue()
	}
	uiApp.Window().SetRenderMode(app.RenderModeHostManaged)
	return &Renderer{
		rl:     &renderLoop{uiApp: uiApp, hostTarget: true, headless: gg.Accelerator() == nil},
		device: device,
		queue:  queue,
	}, nil
}

// Draw runs one frame of the App (see [app.App.Frame]), re-renders what
// changed and draws the whole UI into t. It must be called for every frame
// the UI should appear in: it records the draw each time, even when the UI
// is unchanged, because the host redraws the view.
//
// On an error the view may hold part of the frame.
func (r *Renderer) Draw(t Target) error {
	if r.closed {
		return ErrRendererClosed
	}
	if t.View.IsNil() || t.Width == 0 || t.Height == 0 {
		return fmt.Errorf("%w: no view or a zero extent", ErrInvalidTarget)
	}
	if t.LoadOp != gputypes.LoadOpLoad && t.LoadOp != gputypes.LoadOpClear {
		return fmt.Errorf("%w: LoadOp %v (want LoadOpLoad or LoadOpClear)", ErrInvalidTarget, t.LoadOp)
	}
	r.freeClears(r.queue.Poll())

	rl := r.rl
	rl.uiApp.Frame()
	win := rl.uiApp.Window()
	size := win.WindowSize()
	w, h := int(size.Width), int(size.Height)
	scale := float64(win.Context().Scale())

	if t.LoadOp == gputypes.LoadOpClear {
		if err := r.clear(t); err != nil {
			return err
		}
	}
	if w <= 0 || h <= 0 {
		return nil
	}
	cc := r.context(w, h, scale)
	cc.BeginGPUFrame()
	cc.ResetFrameDamage()

	if rl.needsFrame(win) {
		win.ClearAnimationFrame()
		rl.frameCounter++
		if _, err := rl.renderBoundaries(win, cc); err != nil {
			return err
		}
		if err := r.renderScrim(cc, w, h); err != nil {
			rl.fullRedrawNeeded = true
			win.Context().Invalidate()
			return fmt.Errorf("desktop: draw the scrim: %w", err)
		}
		win.ClearAfterPaint()
	}
	if rl.layerTree == nil {
		return nil
	}

	// The host's frame is new each time: recompose all of it.
	r.composite(cc, w, h)
	if !t.Encoder.IsNil() {
		cc.SetSharedEncoder(t.Encoder)
		defer cc.SetSharedEncoder(gpucontext.CommandEncoder{})
	}
	// Every draw queued above is a texture blit, so gg takes its blit-only
	// path, where a damage rect means LoadOpLoad: the view keeps what the
	// host (or the clear) put there and the UI blends over it.
	full := []image.Rectangle{image.Rect(0, 0, int(t.Width), int(t.Height))}
	if err := cc.FlushGPUWithViewDamageRects(t.View, t.Width, t.Height, full); err != nil {
		return fmt.Errorf("desktop: draw the UI: %w", err)
	}
	return nil
}

// context returns the gg context, created or resized to the window's
// logical size and synchronized to its scale.
func (r *Renderer) context(w, h int, scale float64) *gg.Context {
	rl := r.rl
	if r.cc == nil {
		r.cc = gg.NewContext(w, h, gg.WithDeviceScale(scale))
		cc := r.cc
		// GPUView widgets get their textures from the same device (#193).
		rl.uiApp.Window().Context().SetOnCreateGPUTexture(func(width, height int) (any, func()) {
			tex, release := cc.CreateOffscreenTexture(width, height)
			return tex, release
		})
		warmUp(cc)
		if !rl.headless {
			rl.useRasterCache(cc)
		}
		return cc
	}
	if r.cc.Width() != w || r.cc.Height() != h {
		// Boundary textures follow each boundary's size, not the window's.
		_ = r.cc.Resize(w, h) // fails only for a non-positive size
	}
	rl.syncScale(r.cc, scale)
	return r.cc
}

// warmUp renders one shape offscreen. A gg context creates the layout its
// texture blits bind with when it first draws shapes. Until then it drops
// every blit, and a flush left with no blits clears the view.
func warmUp(cc *gg.Context) {
	tex, release := cc.CreateOffscreenTexture(1, 1)
	if tex.IsNil() {
		return
	}
	cc.DrawRectangle(0, 0, 1, 1)
	_ = cc.Fill()
	if err := cc.FlushGPUWithView(tex, 1, 1); err != nil {
		log.Printf("desktop: Renderer warm-up: %v", err)
	}
	release()
}

// renderScrim renders the modal scrim into a texture of its own. Drawn as a
// shape on the view, it would put gg on its multisampled path, which clears
// the view; as a texture it keeps the composite a blit.
func (r *Renderer) renderScrim(cc *gg.Context, w, h int) error {
	win := r.rl.uiApp.Window()
	if !win.HasOverlays() {
		r.releaseScrim()
		return nil
	}
	entry := r.rl.offscreenTexture(r.scrim, w, h, cc)
	if entry == nil {
		return fmt.Errorf("allocate scrim (%dx%d)", w, h)
	}
	if err := r.drawScrim(entry, cc, w, h); err != nil {
		if entry != r.scrim && entry.release != nil {
			entry.release()
		}
		return err
	}
	if entry != r.scrim {
		r.releaseScrim()
		r.scrim = entry
	}
	return nil
}

func (r *Renderer) drawScrim(entry *boundaryTexEntry, cc *gg.Context, w, h int) error {
	if entry.texture.IsNil() {
		return nil
	}
	// Non-modal overlays draw no scrim: start from transparent.
	if err := r.clear(Target{View: entry.texture}); err != nil || r.rl.headless {
		return err
	}
	r.rl.uiApp.Window().DrawOverlayScrim(render.NewCanvas(cc, w, h))
	return cc.FlushGPUWithView(entry.texture, uint32(entry.width), uint32(entry.height)) //nolint:gosec // positive physical extents
}

func (r *Renderer) releaseScrim() {
	if r.scrim != nil && r.scrim.release != nil {
		r.scrim.release()
	}
	r.scrim = nil
}

// composite queues the boundary textures, main tree first, then the modal
// scrim, then the overlays.
func (r *Renderer) composite(cc *gg.Context, w, h int) {
	rl := r.rl
	children := rl.layerTree.Children()
	main := min(rl.mainLayerCount, len(children))
	for _, child := range children[:main] {
		rl.compositeFromTreeRecursive(child, cc, 1)
	}
	if r.scrim != nil && !r.scrim.texture.IsNil() {
		cc.DrawGPUTexture(r.scrim.texture, 0, 0, w, h)
	}
	for _, child := range children[main:] {
		rl.compositeFromTreeRecursive(child, cc, 1)
	}
	rl.fullRedrawNeeded = false
}

// clear fills t.View with t.ClearColor, recording into t.Encoder or
// submitting on the queue.
func (r *Renderer) clear(t Target) error {
	if enc := (*wgpu.CommandEncoder)(t.Encoder.Pointer()); enc != nil {
		return clearPass(enc, t)
	}
	enc, err := r.device.CreateCommandEncoder(&wgpu.CommandEncoderDescriptor{Label: "ui_clear"})
	if err != nil {
		return fmt.Errorf("desktop: clear: %w", err)
	}
	if err := clearPass(enc, t); err != nil {
		enc.DiscardEncoding()
		return err
	}
	cmd, err := enc.Finish()
	if err != nil {
		return fmt.Errorf("desktop: clear: %w", err)
	}
	index, err := r.queue.Submit(cmd)
	if err != nil {
		r.device.FreeCommandBuffer(cmd)
		return fmt.Errorf("desktop: clear: %w", err)
	}
	r.clears = append(r.clears, submittedClear{cmd: cmd, index: index})
	return nil
}

// clearPass records the render pass that fills t.View with t.ClearColor.
func clearPass(enc *wgpu.CommandEncoder, t Target) error {
	pass, err := enc.BeginRenderPass(&wgpu.RenderPassDescriptor{
		Label: "ui_clear",
		ColorAttachments: []wgpu.RenderPassColorAttachment{{
			View:       (*wgpu.TextureView)(t.View.Pointer()),
			LoadOp:     gputypes.LoadOpClear,
			StoreOp:    gputypes.StoreOpStore,
			ClearValue: t.ClearColor,
		}},
	})
	if err == nil {
		err = pass.End()
	}
	if err != nil {
		return fmt.Errorf("desktop: clear: %w", err)
	}
	return nil
}

// freeClears frees the clears up to the submission index completed.
func (r *Renderer) freeClears(completed uint64) {
	r.clears = slices.DeleteFunc(r.clears, func(c submittedClear) bool {
		if c.index > completed {
			return false
		}
		r.device.FreeCommandBuffer(c.cmd)
		return true
	})
}

// Close releases the Renderer's GPU resources: its boundary textures and
// its gg context. It leaves the App, the device and gg's accelerator to the
// host. Call it once the GPU has finished the last frame drawn with it and
// the host has submitted that frame's encoder. Close is idempotent.
func (r *Renderer) Close() {
	if r.closed {
		return
	}
	r.closed = true
	r.rl.releaseBoundaryTextures()
	r.releaseScrim()
	r.freeClears(math.MaxUint64)
	if r.cc != nil {
		r.rl.uiApp.Window().Context().SetOnCreateGPUTexture(nil)
		rastercache.Attach(r.rl.uiApp.Window().Context(), nil)
		_ = r.cc.Close()
		r.cc = nil
	}
}
