package studio

import (
	"errors"
	"fmt"
	"image"
	"unsafe"

	"github.com/gogpu/gpucontext"
	"github.com/gogpu/gputypes"
	gg "github.com/trogonengine/canvas"
	_ "github.com/trogonengine/canvas/gpu" // the accelerator desktop.Renderer draws with
	wgpu "github.com/trogonengine/gpu"
	"github.com/trogonengine/trogon/graphics/render/window"
	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/desktop"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// accel is the GPU accelerator that the import of gg/gpu registers. gg has
// one for the process and everything that draws with gg uses it: the labels
// of the CPU layer and the widgets of the screen view would open a device
// or, as gg leaves what they drew on the GPU unread, be lost. So importing
// this package unregisters it, and only [withAccelerator] puts it back.
var accel = func() ggAccelerator {
	a, ok := gg.Accelerator().(ggAccelerator)
	if ok {
		gg.CloseAccelerator()
	}
	return a
}()

// ggAccelerator is all that gg asks an accelerator for.
type ggAccelerator interface {
	gg.GPUAccelerator
	gg.GPURenderContextProvider
	gg.DeviceProviderAware
	gg.DirectRenderCapable
	gg.AdapterAware
	gg.FrameAware
	gg.SampleCountAware
	gg.GPUTextAccelerator
	gg.GPUGlyphMaskAccelerator
	gg.GPUShapedTextAccelerator
	gg.PipelineModeAware
	gg.ComputePipelineAware
	gg.ForceSDFAware
	gg.ClipAware
	gg.RRectClipAware
	gg.LCDLayoutAware
}

// lentAccelerator keeps its GPU resources when gg closes it.
type lentAccelerator struct{ ggAccelerator }

func (lentAccelerator) Close() {}

// withAccelerator runs draw with gg's GPU accelerator registered.
func withAccelerator(draw func() error) error {
	if accel == nil {
		return desktop.ErrNoAccelerator
	}
	if err := gg.RegisterAccelerator(lentAccelerator{accel}); err != nil {
		return err
	}
	defer gg.CloseAccelerator()
	return draw()
}

// gpuUI draws the chrome in the window's frame with the GPU, over the
// scene. It is the ui App's window, whose points are the OS window's pixels:
// the painter has already scaled and rounded what it records.
type gpuUI struct {
	recorder
	size image.Point
	top  int // where a menu or dialog over the panels starts in ops, or 0
	app  *app.App
	ui   *desktop.Renderer
	root *chrome
}

// Size, ScaleFactor and RequestRedraw implement [gpucontext.WindowProvider].
// Studio decides when a frame is drawn, so RequestRedraw does nothing.
func (g *gpuUI) Size() (w, h int)     { return g.size.X, g.size.Y }
func (g *gpuUI) ScaleFactor() float64 { return 1 }
func (g *gpuUI) RequestRedraw()       {}

// newUI returns the ui App without a renderer or a device.
func newUI() *gpuUI {
	g := &gpuUI{size: image.Pt(1280, 800), root: newChrome()}
	g.app = app.New(app.WithWindowProvider(g))
	g.app.SetRoot(g.root)
	return g
}

// newGPU returns the GPU UI for the device of host, or why this device
// cannot draw it.
func newGPU(host any) (*gpuUI, error) {
	provider, ok := host.(gpucontext.DeviceProvider)
	if !ok {
		return nil, fmt.Errorf("window host %T has no GPU device", host)
	}
	if f := provider.SurfaceFormat(); f != gputypes.TextureFormatBGRA8Unorm {
		return nil, fmt.Errorf("window surface is %v, the UI needs %v", f, gputypes.TextureFormatBGRA8Unorm)
	}
	g := newUI()
	g.root.shot.device = wgpu.DeviceFromHandle(provider.Device())
	if err := withAccelerator(func() (err error) {
		if g.ui, err = desktop.NewRenderer(provider, g.app); err == nil && !gg.AcceleratorCanRenderDirect() {
			err = errors.New("a software device, or GOGPU_RENDER_MODE=cpu")
		}
		return err
	}); err != nil {
		g.close()
		return nil, err
	}
	return g, nil
}

// commit hands the recorded paint to the widgets. What is as it was keeps
// its texture.
func (g *gpuUI) commit() error {
	under, shot, over := split(g.ops, g.top)
	if g.root.set(under) {
		g.dirty(g.root)
	}
	if g.root.over.set(over) {
		g.dirty(&g.root.over)
	}
	changed, err := g.root.shot.set(shot.r, shot.img, shot.ver)
	if changed {
		g.dirty(&g.root.shot)
	}
	return err
}

// dirty has the next frame repaint w.
func (g *gpuUI) dirty(w interface {
	InvalidateScene()
	BoundaryCacheKey() uint64
}) {
	w.InvalidateScene()
	g.app.Window().AddDirtyBoundary(w.BoundaryCacheKey())
}

// draw records the UI into the window's frame. Every frame needs it: the
// host draws the scene over the last one.
func (g *gpuUI) draw(f window.FrameTarget) error {
	return withAccelerator(func() error {
		return g.ui.Draw(desktop.Target{View: f.View, Width: f.Width, Height: f.Height, LoadOp: gputypes.LoadOpLoad, Encoder: f.Encoder})
	})
}

// close releases the GPU resources. The GPU must have finished its frames.
func (g *gpuUI) close() {
	if g.ui != nil {
		g.ui.Close()
	}
	g.root.shot.release()
	g.app.Window().Close()
	if accel != nil {
		accel.Close()
	}
}

// preview is the picture of the screen view: a texture of its own, which the
// renderer composites, uploaded when the pixels change.
type preview struct {
	widget.WidgetBase
	device *wgpu.Device // nil draws with the canvas
	img    *image.RGBA
	ver    int // of img's pixels, which change in place
	tex    *wgpu.Texture
	view   *wgpu.TextureView
}

// set shows img at r, or nothing if it is nil, and reports whether that is
// a change.
func (p *preview) set(r image.Rectangle, img *image.RGBA, version int) (bool, error) {
	if img == nil {
		changed := p.img != nil
		p.release()
		return changed, nil
	}
	// Rounding may make the picture a pixel smaller or larger than r.
	b := rect(image.Rectangle{Min: r.Min, Max: r.Min.Add(img.Rect.Size())})
	moved := p.Bounds() != b
	p.SetBounds(b)
	p.SetScreenOrigin(p.Bounds().Min)
	if p.img == img && p.ver == version {
		return moved, nil
	}
	if p.img != nil && p.img.Rect.Size() != img.Rect.Size() {
		p.release()
	}
	p.img, p.ver = img, version
	return true, p.upload()
}

func (p *preview) upload() error {
	if p.device == nil {
		return nil
	}
	size := wgpu.Extent3D{Width: uint32(p.img.Rect.Dx()), Height: uint32(p.img.Rect.Dy()), DepthOrArrayLayers: 1}
	if p.tex == nil {
		var err error
		if p.tex, err = p.device.CreateTexture(&wgpu.TextureDescriptor{
			Label: "studio screen view", Size: size, MipLevelCount: 1, SampleCount: 1,
			Dimension: gputypes.TextureDimension2D, Format: gputypes.TextureFormatRGBA8Unorm,
			Usage: gputypes.TextureUsageTextureBinding | gputypes.TextureUsageCopyDst,
		}); err != nil {
			return fmt.Errorf("screen view: %w", err)
		}
		if p.view, err = p.device.CreateTextureView(p.tex, nil); err != nil {
			return fmt.Errorf("screen view: %w", err)
		}
	}
	if err := p.device.Queue().WriteTexture(&wgpu.ImageCopyTexture{Texture: p.tex}, p.img.Pix,
		&wgpu.ImageDataLayout{BytesPerRow: uint32(p.img.Stride), RowsPerImage: size.Height}, &size); err != nil {
		return fmt.Errorf("screen view: %w", err)
	}
	return nil
}

func (p *preview) release() {
	if p.view != nil {
		p.view.Release()
	}
	if p.tex != nil {
		p.tex.Release()
	}
	p.view, p.tex, p.img = nil, nil, nil
}

// Texture and ViewportSize make the ui compositor draw the texture, between
// the layers of chrome.
func (p *preview) Texture() gpucontext.TextureView {
	return gpucontext.NewTextureView(unsafe.Pointer(p.view))
}

func (p *preview) ViewportSize() (w, h int) {
	return int(p.Bounds().Width()), int(p.Bounds().Height())
}

func (p *preview) Layout(_ widget.Context, _ geometry.Constraints) geometry.Size {
	return p.Bounds().Size()
}

func (*preview) Event(widget.Context, event.Event) bool { return false }

// Draw has nothing to record for a texture. Without a device it draws the
// image itself.
func (p *preview) Draw(_ widget.Context, canvas widget.Canvas) {
	if p.img != nil && p.device == nil {
		canvas.DrawImage(p.img, p.Bounds().Min)
	}
}
