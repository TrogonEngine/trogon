//go:build !nogpu

// Package gputest draws a desktop.Renderer with a hardware GPU device. It is
// a package of its own because it registers gg's process-wide GPU
// accelerator, which the desktop package's own tests run without.
package gputest

import (
	"context"
	"testing"
	"unsafe"

	_ "github.com/trogonengine/canvas/gpu" // the accelerator under test

	"github.com/gogpu/gpucontext"
	"github.com/gogpu/gputypes"
	wgpu "github.com/trogonengine/gpu"
	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/core/gpuview"
	"github.com/trogonengine/trogon/presentation/ui/desktop"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/overlay"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// provider hands a wgpu device to the Renderer the way a host engine does.
type provider struct {
	adapter *wgpu.Adapter
	device  *wgpu.Device
}

func (p *provider) Device() gpucontext.Device { return wgpu.DeviceToHandle(p.device) }
func (p *provider) Queue() gpucontext.Queue   { return wgpu.QueueToHandle(p.device.Queue()) }
func (p *provider) SurfaceFormat() gputypes.TextureFormat {
	return gputypes.TextureFormatBGRA8Unorm
}
func (p *provider) Adapter() gpucontext.Adapter { return wgpu.AdapterToHandle(p.adapter) }
func (p *provider) AdapterInfo() gpucontext.AdapterInfo {
	return gpucontext.AdapterInfo{}
}
func (p *provider) Features() gputypes.Features { return 0 }
func (p *provider) DownlevelCapabilities() gputypes.DownlevelCapabilities {
	return gputypes.DownlevelCapabilities{}
}

// hardwareDevice opens a hardware adapter, or skips the test.
func hardwareDevice(t *testing.T) *provider {
	t.Helper()
	instance, err := wgpu.CreateInstance(&wgpu.InstanceDescriptor{
		Backends: wgpu.BackendsVulkan | wgpu.BackendsMetal,
	})
	if err != nil {
		t.Skipf("no GPU instance: %v", err)
	}
	t.Cleanup(instance.Release)
	adapter, err := instance.RequestAdapter(&wgpu.RequestAdapterOptions{
		PowerPreference: wgpu.PowerPreferenceHighPerformance,
	})
	if err != nil {
		t.Skipf("no GPU adapter: %v", err)
	}
	t.Cleanup(adapter.Release)
	if adapter.Info().DeviceType == gputypes.DeviceTypeCPU {
		t.Skipf("adapter %q is a software rasterizer", adapter.Info().Name)
	}
	device, err := adapter.RequestDevice(&wgpu.DeviceDescriptor{Label: "renderer-test"})
	if err != nil {
		t.Skipf("no GPU device: %v", err)
	}
	t.Cleanup(device.Release)
	t.Logf("GPU: %s", adapter.Info().Name)
	return &provider{adapter: adapter, device: device}
}

type target struct {
	tex  *wgpu.Texture
	view *wgpu.TextureView
	w, h uint32
}

// The size of every host target, in physical pixels.
const targetW, targetH = 64, 48

func newTarget(t *testing.T, d *wgpu.Device, w, h uint32) *target {
	t.Helper()
	tex, err := d.CreateTexture(&wgpu.TextureDescriptor{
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
		t.Fatalf("CreateTexture: %v", err)
	}
	view, err := d.CreateTextureView(tex, nil)
	if err != nil {
		t.Fatalf("CreateTextureView: %v", err)
	}
	t.Cleanup(func() { view.Release(); tex.Release() })
	return &target{tex: tex, view: view, w: w, h: h}
}

func (tg *target) handle() gpucontext.TextureView {
	return gpucontext.NewTextureView(unsafePointer(tg.view))
}

// fill clears the target the way a host's scene pass would.
func fill(t *testing.T, d *wgpu.Device, tg *target, c gputypes.Color) {
	t.Helper()
	enc, err := d.CreateCommandEncoder(nil)
	if err != nil {
		t.Fatal(err)
	}
	pass, err := enc.BeginRenderPass(&wgpu.RenderPassDescriptor{
		ColorAttachments: []wgpu.RenderPassColorAttachment{{
			View: tg.view, LoadOp: gputypes.LoadOpClear, StoreOp: gputypes.StoreOpStore, ClearValue: c,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := pass.End(); err != nil {
		t.Fatal(err)
	}
	cmd, err := enc.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Queue().Submit(cmd); err != nil {
		t.Fatal(err)
	}
}

// pixels reads the target back as BGRA rows.
func pixels(t *testing.T, d *wgpu.Device, tg *target) []byte {
	t.Helper()
	row := tg.w * 4
	padded := (row + 255) / 256 * 256
	size := uint64(padded * tg.h)
	buf, err := d.CreateBuffer(&wgpu.BufferDescriptor{
		Size: size, Usage: gputypes.BufferUsageCopyDst | gputypes.BufferUsageMapRead,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer buf.Release()
	enc, err := d.CreateCommandEncoder(nil)
	if err != nil {
		t.Fatal(err)
	}
	enc.CopyTextureToBuffer(tg.tex, buf, []wgpu.BufferTextureCopy{{
		TextureBase:  wgpu.ImageCopyTexture{Texture: tg.tex},
		BufferLayout: wgpu.ImageDataLayout{BytesPerRow: padded, RowsPerImage: tg.h},
		Size:         wgpu.Extent3D{Width: tg.w, Height: tg.h, DepthOrArrayLayers: 1},
	}})
	cmd, err := enc.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Queue().Submit(cmd); err != nil {
		t.Fatal(err)
	}
	if err := buf.Map(context.Background(), wgpu.MapModeRead, 0, size); err != nil {
		t.Fatalf("Map: %v", err)
	}
	mr, err := buf.MappedRange(0, size)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]byte, row*tg.h)
	for y := range tg.h {
		copy(out[y*row:(y+1)*row], mr.Bytes()[y*padded:y*padded+row])
	}
	mr.Release()
	buf.Unmap()
	return out
}

// rgba returns the pixel at (x, y) of BGRA data as R, G, B, A.
func rgba(data []byte, w, x, y int) [4]byte {
	i := (y*w + x) * 4
	return [4]byte{data[i+2], data[i+1], data[i], data[i+3]}
}

func near(got, want [4]byte) bool {
	for i := range got {
		d := int(got[i]) - int(want[i])
		if d < -2 || d > 2 {
			return false
		}
	}
	return true
}

func TestRendererDrawsOverHostContent(t *testing.T) {
	p := hardwareDevice(t)
	const w, h = targetW, targetH
	tg := newTarget(t, p.device, targetW, targetH)

	uiApp := app.New(app.WithWindowProvider(&gpucontext.NullWindowProvider{W: w, H: h, SF: 1}))
	uiApp.SetRoot(primitives.Box(
		primitives.Box().Width(20).Height(10).Background(widget.RGBA8(0, 0, 255, 255)),
	).Padding(10))

	r, err := desktop.NewRenderer(p, uiApp)
	if err != nil {
		t.Fatalf("NewRenderer: %v", err)
	}
	defer r.Close()

	red := [4]byte{255, 0, 0, 255}
	blue := [4]byte{0, 0, 255, 255}
	for frame := range 3 { // the later frames recompose without re-rendering
		fill(t, p.device, tg, gputypes.Color{R: 1, A: 1})
		if err := r.Draw(desktop.Target{View: tg.handle(), Width: w, Height: h, LoadOp: gputypes.LoadOpLoad}); err != nil {
			t.Fatalf("frame %d: Draw: %v", frame, err)
		}
		data := pixels(t, p.device, tg)
		if got := rgba(data, targetW, 2, 2); !near(got, red) {
			t.Errorf("frame %d: host pixel (2,2) = %v, want the host's red %v", frame, got, red)
		}
		if got := rgba(data, targetW, 50, 40); !near(got, red) {
			t.Errorf("frame %d: host pixel (50,40) = %v, want the host's red %v", frame, got, red)
		}
		if got := rgba(data, targetW, 20, 15); !near(got, blue) {
			t.Errorf("frame %d: UI pixel (20,15) = %v, want blue %v", frame, got, blue)
		}
	}

	// LoadOpClear replaces the host's content with ClearColor.
	fill(t, p.device, tg, gputypes.Color{R: 1, A: 1})
	if err := r.Draw(desktop.Target{
		View: tg.handle(), Width: w, Height: h,
		LoadOp: gputypes.LoadOpClear, ClearColor: gputypes.Color{G: 1, A: 1},
	}); err != nil {
		t.Fatalf("Draw clear: %v", err)
	}
	data := pixels(t, p.device, tg)
	if got := rgba(data, targetW, 2, 2); !near(got, [4]byte{0, 255, 0, 255}) {
		t.Errorf("cleared pixel (2,2) = %v, want green", got)
	}
	if got := rgba(data, targetW, 20, 15); !near(got, blue) {
		t.Errorf("UI pixel (20,15) over clear = %v, want blue %v", got, blue)
	}
}

func unsafePointer(v *wgpu.TextureView) unsafe.Pointer { return unsafe.Pointer(v) }

// TestRendererHiDPIIntoHostEncoder records into the host's encoder at scale
// 2: the host clears, the UI draws in the same command buffer, the host
// submits.
func TestRendererHiDPIIntoHostEncoder(t *testing.T) {
	p := hardwareDevice(t)
	const w, h = targetW, targetH // physical; logical 32x24 at scale 2
	tg := newTarget(t, p.device, targetW, targetH)

	uiApp := app.New(app.WithWindowProvider(&gpucontext.NullWindowProvider{W: w / 2, H: h / 2, SF: 2}))
	uiApp.SetRoot(primitives.Box(
		primitives.Box().Width(10).Height(5).Background(widget.RGBA8(0, 0, 255, 255)),
	).Padding(5))
	r, err := desktop.NewRenderer(p, uiApp)
	if err != nil {
		t.Fatalf("NewRenderer: %v", err)
	}
	defer r.Close()

	for frame := range 2 {
		enc, err := p.device.CreateCommandEncoder(nil)
		if err != nil {
			t.Fatal(err)
		}
		pass, err := enc.BeginRenderPass(&wgpu.RenderPassDescriptor{
			ColorAttachments: []wgpu.RenderPassColorAttachment{{
				View: tg.view, LoadOp: gputypes.LoadOpClear, StoreOp: gputypes.StoreOpStore,
				ClearValue: gputypes.Color{R: 1, A: 1},
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := pass.End(); err != nil {
			t.Fatal(err)
		}
		if err := r.Draw(desktop.Target{
			View: tg.handle(), Width: w, Height: h, LoadOp: gputypes.LoadOpLoad,
			Encoder: gpucontext.NewCommandEncoder(unsafe.Pointer(enc)),
		}); err != nil {
			t.Fatalf("frame %d: Draw: %v", frame, err)
		}
		cmd, err := enc.Finish()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.device.Queue().Submit(cmd); err != nil {
			t.Fatal(err)
		}
		data := pixels(t, p.device, tg)
		// Logical (5,5)-(15,10) is physical (10,10)-(30,20).
		for _, c := range []struct {
			x, y int
			want [4]byte
		}{
			{4, 4, [4]byte{255, 0, 0, 255}},
			{11, 11, [4]byte{0, 0, 255, 255}},
			{28, 18, [4]byte{0, 0, 255, 255}},
			{32, 22, [4]byte{255, 0, 0, 255}},
		} {
			if got := rgba(data, targetW, c.x, c.y); !near(got, c.want) {
				t.Errorf("frame %d: pixel (%d,%d) = %v, want %v", frame, c.x, c.y, got, c.want)
			}
		}
	}
}

// TestRendererModalScrim dims the host's content under a modal overlay
// without clearing it.
func TestRendererModalScrim(t *testing.T) {
	p := hardwareDevice(t)
	const w, h = targetW, targetH
	tg := newTarget(t, p.device, targetW, targetH)

	uiApp := app.New(app.WithWindowProvider(&gpucontext.NullWindowProvider{W: w, H: h, SF: 1}))
	uiApp.SetRoot(primitives.Box())
	content := primitives.Box().Width(8).Height(8).Background(widget.RGBA8(0, 255, 0, 255))
	content.SetRepaintBoundary(true)
	container := overlay.NewContainer(content, geometry.Sz(w, h), overlay.WithModal(true))
	uiApp.Window().Overlays().Push(container)
	widget.MountTree(container, uiApp.Window().Context())
	r, err := desktop.NewRenderer(p, uiApp)
	if err != nil {
		t.Fatalf("NewRenderer: %v", err)
	}
	defer r.Close()

	fill(t, p.device, tg, gputypes.Color{R: 1, A: 1})
	if err := r.Draw(desktop.Target{View: tg.handle(), Width: w, Height: h, LoadOp: gputypes.LoadOpLoad}); err != nil {
		t.Fatalf("Draw: %v", err)
	}
	data := pixels(t, p.device, tg)
	dimmed := [4]byte{173, 0, 0, 255} // red under a 32% black scrim
	for _, c := range []struct {
		x, y int
		want [4]byte
	}{
		{2, 2, [4]byte{0, 255, 0, 255}}, // the modal content, above the scrim
		{20, 20, dimmed},
		{60, 44, dimmed},
	} {
		if got := rgba(data, targetW, c.x, c.y); !near(got, c.want) {
			t.Errorf("pixel (%d,%d) = %v, want %v", c.x, c.y, got, c.want)
		}
	}
}

// TestRendererGPUViewSharesDevice renders a GPUView with the host's device
// and composites it, with a later change of the root showing up.
func TestRendererGPUViewSharesDevice(t *testing.T) {
	p := hardwareDevice(t)
	const w, h = targetW, targetH
	tg := newTarget(t, p.device, targetW, targetH)

	rendered := 0
	view := gpuview.New(
		gpuview.Size(16, 16),
		gpuview.OnRender(func(tv gpucontext.TextureView) {
			rendered++
			fill(t, p.device, &target{view: (*wgpu.TextureView)(tv.Pointer())}, gputypes.Color{G: 1, A: 1})
		}),
	)
	uiApp := app.New(app.WithWindowProvider(&gpucontext.NullWindowProvider{W: w, H: h, SF: 1}))
	uiApp.SetRoot(primitives.Box(view))
	r, err := desktop.NewRenderer(p, uiApp)
	if err != nil {
		t.Fatalf("NewRenderer: %v", err)
	}
	defer r.Close()

	draw := func() []byte {
		t.Helper()
		fill(t, p.device, tg, gputypes.Color{R: 1, A: 1})
		if err := r.Draw(desktop.Target{View: tg.handle(), Width: w, Height: h, LoadOp: gputypes.LoadOpLoad}); err != nil {
			t.Fatalf("Draw: %v", err)
		}
		return pixels(t, p.device, tg)
	}
	data := draw()
	if rendered == 0 {
		t.Fatal("OnRender was not called: the view got no texture on the host device")
	}
	if got, want := rgba(data, targetW, 8, 8), [4]byte{0, 255, 0, 255}; !near(got, want) {
		t.Errorf("GPUView pixel = %v, want %v", got, want)
	}
	if got, want := rgba(data, targetW, 40, 40), [4]byte{255, 0, 0, 255}; !near(got, want) {
		t.Errorf("host pixel = %v, want %v", got, want)
	}

	uiApp.SetRoot(primitives.Box(
		primitives.Box().Width(40).Height(40).Background(widget.RGBA8(0, 0, 255, 255)),
	))
	data = draw()
	if got, want := rgba(data, targetW, 30, 30), [4]byte{0, 0, 255, 255}; !near(got, want) {
		t.Errorf("pixel of the new root = %v, want %v", got, want)
	}
}

// TestRenderersShareOneDevice interleaves an overlay and a widget texture,
// and empties the overlay: its last content must not linger.
func TestRenderersShareOneDevice(t *testing.T) {
	p := hardwareDevice(t)
	const w, h = targetW, targetH
	screen, card := newTarget(t, p.device, targetW, targetH), newTarget(t, p.device, targetW, targetH)
	newUI := func(c widget.Color) (*app.App, *desktop.Renderer) {
		uiApp := app.New(app.WithWindowProvider(&gpucontext.NullWindowProvider{W: w, H: h, SF: 1}))
		uiApp.SetRoot(primitives.Box(primitives.Box().Width(20).Height(10).Rounded(3).Background(c)).Padding(10))
		r, err := desktop.NewRenderer(p, uiApp)
		if err != nil {
			t.Fatalf("NewRenderer: %v", err)
		}
		t.Cleanup(r.Close)
		return uiApp, r
	}
	draw := func(r *desktop.Renderer, tg *target, op gputypes.LoadOp) []byte {
		t.Helper()
		if op == gputypes.LoadOpLoad {
			fill(t, p.device, tg, gputypes.Color{R: 1, A: 1})
		}
		if err := r.Draw(desktop.Target{View: tg.handle(), Width: w, Height: h, LoadOp: op}); err != nil {
			t.Fatalf("Draw: %v", err)
		}
		return pixels(t, p.device, tg)
	}
	check := func(what string, data []byte, x, y int, want [4]byte) {
		t.Helper()
		if got := rgba(data, targetW, x, y); !near(got, want) {
			t.Errorf("%s: pixel (%d,%d) = %v, want %v", what, x, y, got, want)
		}
	}
	red, green, blue := [4]byte{255, 0, 0, 255}, [4]byte{0, 255, 0, 255}, [4]byte{0, 0, 255, 255}

	overlayApp, overlayUI := newUI(widget.RGBA8(0, 0, 255, 255))
	check("overlay", draw(overlayUI, screen, gputypes.LoadOpLoad), 20, 15, blue)

	_, cardUI := newUI(widget.RGBA8(0, 255, 0, 255)) // shares the device again
	data := draw(cardUI, card, gputypes.LoadOpClear)
	check("card", data, 20, 15, green)
	check("card outside the widget", data, 2, 2, [4]byte{}) // transparent

	overlayApp.SetRoot(primitives.Box(primitives.Box().Width(30).Height(30).Background(widget.RGBA8(0, 255, 0, 255))))
	check("overlay after the card", draw(overlayUI, screen, gputypes.LoadOpLoad), 25, 25, green)

	label := primitives.Text("W").FontSize(40).Color(widget.RGBA8(0, 0, 255, 255))
	overlayApp.SetRoot(primitives.Box(label))
	data = draw(overlayUI, screen, gputypes.LoadOpLoad)
	inked := 0
	for y := range h {
		for x := range w {
			if near(rgba(data, targetW, x, y), blue) {
				inked++
			}
		}
	}
	if inked < 20 {
		t.Errorf("text covered %d pixels in full, want more", inked)
	}
	label.SetVisible(false)
	overlayApp.Window().Context().Invalidate()
	data = draw(overlayUI, screen, gputypes.LoadOpLoad)
	for y := range h {
		for x := range w {
			if got := rgba(data, targetW, x, y); !near(got, red) {
				t.Fatalf("empty overlay left %v at (%d,%d)", got, x, y)
			}
		}
	}
}
