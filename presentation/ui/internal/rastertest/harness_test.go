//go:build !nogpu

// Package rastertest draws a desktop.Renderer with gg's GPU accelerator on
// the Pure Go software device of wgpu. It is a package of its own because it
// registers gg's process-wide accelerator, which the desktop package's own
// tests run without, and caps its multisampling, which the software device
// does not offer.
package rastertest

import (
	"context"
	"os"
	"testing"
	"unsafe"

	_ "github.com/trogonengine/canvas/gpu" // the accelerator under test

	"github.com/gogpu/gpucontext"
	"github.com/gogpu/gputypes"
	gg "github.com/trogonengine/canvas"
	wgpu "github.com/trogonengine/gpu"
	"github.com/trogonengine/gpu/wgputest"
	"github.com/trogonengine/trogon/presentation/ui/desktop"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// device is the one software device of the test binary: gg's accelerator is
// process-wide and keeps the first device it is given.
var device *wgpu.Device

func TestMain(m *testing.M) {
	d, _, cleanup, err := wgputest.NewSoftwareDevice()
	if err != nil {
		os.Stderr.WriteString("software device: " + err.Error() + "\n")
		os.Exit(1)
	}
	// The software device has no multisampled depth and stencil.
	gg.SetAcceleratorMaxSampleCount(1)
	device = d
	code := m.Run()
	cleanup()
	os.Exit(code)
}

// provider hands the software device to a Renderer the way a host does.
type provider struct{}

func (provider) Device() gpucontext.Device { return wgpu.DeviceToHandle(device) }
func (provider) Queue() gpucontext.Queue   { return wgpu.QueueToHandle(device.Queue()) }
func (provider) SurfaceFormat() gputypes.TextureFormat {
	return gputypes.TextureFormatBGRA8Unorm
}
func (provider) Adapter() gpucontext.Adapter         { return gpucontext.Adapter{} }
func (provider) AdapterInfo() gpucontext.AdapterInfo { return gpucontext.AdapterInfo{} }
func (provider) Features() gputypes.Features         { return 0 }
func (provider) DownlevelCapabilities() gputypes.DownlevelCapabilities {
	return gputypes.DownlevelCapabilities{}
}

// target is a host texture the Renderer draws into.
type target struct {
	tex  *wgpu.Texture
	view *wgpu.TextureView
	w, h uint32
}

func newTarget(tb testing.TB, w, h uint32) *target {
	tb.Helper()
	tex, err := device.CreateTexture(&wgpu.TextureDescriptor{
		Label:         "host-target",
		Size:          wgpu.Extent3D{Width: w, Height: h, DepthOrArrayLayers: 1},
		MipLevelCount: 1,
		SampleCount:   1,
		Dimension:     gputypes.TextureDimension2D,
		Format:        gputypes.TextureFormatBGRA8Unorm,
		Usage: gputypes.TextureUsageRenderAttachment | gputypes.TextureUsageCopySrc |
			gputypes.TextureUsageTextureBinding,
	})
	if err != nil {
		tb.Fatalf("CreateTexture: %v", err)
	}
	view, err := device.CreateTextureView(tex, nil)
	if err != nil {
		tb.Fatalf("CreateTextureView: %v", err)
	}
	tb.Cleanup(func() { view.Release(); tex.Release() })
	return &target{tex: tex, view: view, w: w, h: h}
}

// draw draws a frame of r into the target, cleared to white.
func (tg *target) draw(tb testing.TB, r *desktop.Renderer) {
	tb.Helper()
	if err := r.Draw(desktop.Target{
		View:  gpucontext.NewTextureView(unsafe.Pointer(tg.view)),
		Width: tg.w, Height: tg.h, LoadOp: gputypes.LoadOpClear,
		ClearColor: gputypes.Color{R: 1, G: 1, B: 1, A: 1},
	}); err != nil {
		tb.Fatalf("Draw: %v", err)
	}
}

// pixels reads the target back as BGRA rows.
func (tg *target) pixels(tb testing.TB) []byte {
	tb.Helper()
	row := tg.w * 4
	padded := (row + 255) / 256 * 256
	size := uint64(padded * tg.h)
	buf, err := device.CreateBuffer(&wgpu.BufferDescriptor{
		Size: size, Usage: gputypes.BufferUsageCopyDst | gputypes.BufferUsageMapRead,
	})
	if err != nil {
		tb.Fatal(err)
	}
	defer buf.Release()
	enc, err := device.CreateCommandEncoder(nil)
	if err != nil {
		tb.Fatal(err)
	}
	enc.CopyTextureToBuffer(tg.tex, buf, []wgpu.BufferTextureCopy{{
		TextureBase:  wgpu.ImageCopyTexture{Texture: tg.tex},
		BufferLayout: wgpu.ImageDataLayout{BytesPerRow: padded, RowsPerImage: tg.h},
		Size:         wgpu.Extent3D{Width: tg.w, Height: tg.h, DepthOrArrayLayers: 1},
	}})
	cmd, err := enc.Finish()
	if err != nil {
		tb.Fatal(err)
	}
	if _, err := device.Queue().Submit(cmd); err != nil {
		tb.Fatal(err)
	}
	if err := buf.Map(context.Background(), wgpu.MapModeRead, 0, size); err != nil {
		tb.Fatalf("Map: %v", err)
	}
	mr, err := buf.MappedRange(0, size)
	if err != nil {
		tb.Fatal(err)
	}
	out := make([]byte, row*tg.h)
	for y := range tg.h {
		copy(out[y*row:(y+1)*row], mr.Bytes()[y*padded:y*padded+row])
	}
	mr.Release()
	buf.Unmap()
	return out
}

// panel draws n shapes in a grid: a static panel that is costly to draw.
type panel struct {
	widget.WidgetBase
	n     int
	shade uint8 // changes the colors
	// translucent draws some shapes half transparent.
	translucent bool
	draws       int // how often Draw ran
}

// recolor changes what the panel draws.
func (p *panel) recolor() {
	p.shade += 50
	p.SetNeedsRedraw(true)
}

func newPanel(n int) *panel {
	p := &panel{n: n}
	p.SetVisible(true)
	p.SetEnabled(true)
	return p
}

func (p *panel) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	s := c.Biggest()
	p.SetBounds(geometry.FromPointSize(p.Position(), s))
	return s
}

func (p *panel) Event(widget.Context, event.Event) bool { return false }

func (p *panel) Draw(_ widget.Context, canvas widget.Canvas) {
	p.draws++
	b := p.Bounds()
	const cell = 8
	cols := max(int(b.Width())/cell, 1)
	for i := range p.n {
		x := b.Min.X + float32(i%cols*cell)
		y := b.Min.Y + float32(i/cols%max(int(b.Height())/cell, 1)*cell)
		alpha := uint8(255)
		if p.translucent && i%5 == 0 {
			alpha = 128 // blends with what is under it
		}
		c := widget.RGBA8(uint8(i*37)+p.shade, uint8(i*91), uint8(i*13), alpha)
		switch i % 3 {
		case 0:
			canvas.DrawRect(geometry.NewRect(x+1, y+1, cell-2, cell-2), c)
		case 1:
			canvas.DrawRoundRect(geometry.NewRect(x+1, y+1, cell-2, cell-2), c, 2)
		default:
			canvas.DrawCircle(geometry.Pt(x+cell/2, y+cell/2), cell/2-1, c)
		}
	}
}

// ticker is a small widget that changes every frame next to the panel.
type ticker struct {
	widget.WidgetBase
	n int
}

func newTicker() *ticker {
	t := &ticker{}
	t.SetVisible(true)
	t.SetEnabled(true)
	return t
}

func (t *ticker) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	s := c.Constrain(geometry.Sz(16, 16))
	t.SetBounds(geometry.FromPointSize(t.Position(), s))
	return s
}

func (t *ticker) Event(widget.Context, event.Event) bool { return false }

func (t *ticker) Draw(_ widget.Context, canvas widget.Canvas) {
	// The same each time, so that frames compare whatever their number.
	canvas.DrawRect(t.Bounds(), widget.RGBA8(200, 0, 55, 255))
}

func (t *ticker) tick() {
	t.n++
	t.SetNeedsRedraw(true)
}
