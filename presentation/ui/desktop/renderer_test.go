//go:build !nogpu

package desktop

import (
	"errors"
	"testing"
	"unsafe"

	"github.com/gogpu/gpucontext"
	"github.com/gogpu/gputypes"
	gg "github.com/trogonengine/canvas"
	wgpu "github.com/trogonengine/gpu"
	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/overlay"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// The desktop tests run without gg's GPU accelerator, so these exercise the
// Renderer's frame logic and its clear on the software device; the UI's own
// pixels are checked on a hardware GPU in internal/gputest.

// testDeviceProvider hands a wgpu device to a Renderer.
type testDeviceProvider struct {
	device *wgpu.Device
	queue  *wgpu.Queue
}

func (p *testDeviceProvider) Device() gpucontext.Device { return wgpu.DeviceToHandle(p.device) }
func (p *testDeviceProvider) Queue() gpucontext.Queue   { return wgpu.QueueToHandle(p.queue) }
func (p *testDeviceProvider) SurfaceFormat() gputypes.TextureFormat {
	return gputypes.TextureFormatBGRA8Unorm
}
func (p *testDeviceProvider) Adapter() gpucontext.Adapter         { return gpucontext.Adapter{} }
func (p *testDeviceProvider) AdapterInfo() gpucontext.AdapterInfo { return gpucontext.AdapterInfo{} }
func (p *testDeviceProvider) Features() gputypes.Features         { return 0 }
func (p *testDeviceProvider) DownlevelCapabilities() gputypes.DownlevelCapabilities {
	return gputypes.DownlevelCapabilities{}
}

// mutableWindow is a window provider whose size and scale a test changes.
type mutableWindow struct {
	w, h  int
	scale float64
}

func (m *mutableWindow) Size() (int, int)     { return m.w, m.h }
func (m *mutableWindow) ScaleFactor() float64 { return m.scale }
func (m *mutableWindow) RequestRedraw()       {}

type rendererFixture struct {
	device   *wgpu.Device
	queue    *wgpu.Queue
	provider *testDeviceProvider
	tex      *wgpu.Texture
	view     *wgpu.TextureView
}

const fixtureSize = 16

func newRendererFixture(t *testing.T) *rendererFixture {
	t.Helper()
	device, queue, cleanup := createSoftwareDevice(t)
	t.Cleanup(cleanup)
	tex, err := device.CreateTexture(&wgpu.TextureDescriptor{
		Label:         "host-target",
		Size:          wgpu.Extent3D{Width: fixtureSize, Height: fixtureSize, DepthOrArrayLayers: 1},
		MipLevelCount: 1,
		SampleCount:   1,
		Dimension:     gputypes.TextureDimension2D,
		Format:        gputypes.TextureFormatBGRA8Unorm,
		Usage:         wgpu.TextureUsageRenderAttachment | wgpu.TextureUsageCopySrc,
	})
	if err != nil {
		t.Fatalf("CreateTexture: %v", err)
	}
	view, err := device.CreateTextureView(tex, nil)
	if err != nil {
		t.Fatalf("CreateTextureView: %v", err)
	}
	t.Cleanup(func() { view.Release(); tex.Release() })
	return &rendererFixture{
		device: device, queue: queue,
		provider: &testDeviceProvider{device: device, queue: queue},
		tex:      tex, view: view,
	}
}

func (f *rendererFixture) target(op gputypes.LoadOp) Target {
	return Target{
		View:  gpucontext.NewTextureView(unsafe.Pointer(f.view)),
		Width: fixtureSize, Height: fixtureSize, LoadOp: op,
	}
}

// pixel reads back the target and returns pixel (x, y) as stored (BGRA).
func (f *rendererFixture) pixel(t *testing.T, x, y int) [4]byte {
	t.Helper()
	data := readbackTexture(t, f.device, f.queue, f.tex, fixtureSize, fixtureSize)
	requireReadback(t, data)
	i := (y*fixtureSize + x) * 4
	return [4]byte{data[i], data[i+1], data[i+2], data[i+3]}
}

func newRendererApp(wp gpucontext.WindowProvider, root widget.Widget) *app.App {
	a := app.New(app.WithWindowProvider(wp))
	if root != nil {
		a.SetRoot(root)
	}
	return a
}

func boxRoot() widget.Widget {
	return primitives.Box(
		primitives.Box().Width(4).Height(4).Background(widget.RGBA8(0, 0, 255, 255)),
	).Padding(2)
}

func TestNewRendererRequiresAccelerator(t *testing.T) {
	if gg.Accelerator() != nil {
		t.Skip("a GPU accelerator is registered in this test binary")
	}
	f := newRendererFixture(t)
	_, err := NewRenderer(f.provider, newRendererApp(&mutableWindow{w: 8, h: 8, scale: 1}, nil))
	if !errors.Is(err, ErrNoAccelerator) {
		t.Fatalf("NewRenderer without an accelerator: err = %v, want ErrNoAccelerator", err)
	}
}

func TestNewRendererRejectsMissingInputs(t *testing.T) {
	f := newRendererFixture(t)
	a := newRendererApp(&mutableWindow{w: 8, h: 8, scale: 1}, nil)
	if _, err := newRenderer(nil, a); err == nil {
		t.Error("nil provider: want an error")
	}
	if _, err := newRenderer(f.provider, nil); err == nil {
		t.Error("nil app: want an error")
	}
	if _, err := newRenderer(&testDeviceProvider{}, a); err == nil {
		t.Error("provider without a device: want an error")
	}
	// A provider without a queue falls back to the device's.
	r, err := newRenderer(&testDeviceProvider{device: f.device}, a)
	if err != nil {
		t.Fatalf("provider without a queue: %v", err)
	}
	if r.queue == nil {
		t.Error("queue not taken from the device")
	}
	if a.Window().RenderMode() != app.RenderModeHostManaged {
		t.Errorf("render mode = %v, want HostManaged", a.Window().RenderMode())
	}
}

func TestRendererDrawRejectsInvalidTargets(t *testing.T) {
	f := newRendererFixture(t)
	r, err := newRenderer(f.provider, newRendererApp(&mutableWindow{w: 8, h: 8, scale: 1}, boxRoot()))
	if err != nil {
		t.Fatal(err)
	}
	valid := f.target(gputypes.LoadOpLoad)
	for name, tg := range map[string]Target{
		"no view":     {Width: 4, Height: 4, LoadOp: gputypes.LoadOpLoad},
		"zero width":  {View: valid.View, Height: 4, LoadOp: gputypes.LoadOpLoad},
		"zero height": {View: valid.View, Width: 4, LoadOp: gputypes.LoadOpLoad},
		"no load op":  {View: valid.View, Width: 4, Height: 4},
	} {
		if err := r.Draw(tg); !errors.Is(err, ErrInvalidTarget) {
			t.Errorf("%s: err = %v, want ErrInvalidTarget", name, err)
		}
	}
	r.Close()
	r.Close() // idempotent
	if err := r.Draw(valid); !errors.Is(err, ErrRendererClosed) {
		t.Errorf("Draw after Close: err = %v, want ErrRendererClosed", err)
	}
}

func TestRendererLoadKeepsHostContent(t *testing.T) {
	f := newRendererFixture(t)
	r, err := newRenderer(f.provider, newRendererApp(&mutableWindow{w: fixtureSize, h: fixtureSize, scale: 1}, boxRoot()))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	clearTexture(t, f.device, f.queue, f.view, gputypes.Color{R: 1, A: 1})
	for frame := range 2 {
		if err := r.Draw(f.target(gputypes.LoadOpLoad)); err != nil {
			t.Fatalf("frame %d: Draw: %v", frame, err)
		}
	}
	if got, want := f.pixel(t, 12, 12), [4]byte{0, 0, 255, 255}; got != want {
		t.Errorf("host pixel after LoadOpLoad = %v (BGRA), want red %v", got, want)
	}
	if r.rl.layerTree == nil || len(r.rl.boundaryTextures) == 0 {
		t.Error("Draw did not build the layer tree and boundary entries")
	}
	if r.rl.fullRedrawNeeded {
		t.Error("fullRedrawNeeded still set after a composite")
	}
}

func TestRendererClearWritesClearColor(t *testing.T) {
	f := newRendererFixture(t)
	r, err := newRenderer(f.provider, newRendererApp(&mutableWindow{w: fixtureSize, h: fixtureSize, scale: 1}, boxRoot()))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	clearTexture(t, f.device, f.queue, f.view, gputypes.Color{R: 1, A: 1})
	tg := f.target(gputypes.LoadOpClear)
	tg.ClearColor = gputypes.Color{G: 1, A: 1}
	if err := r.Draw(tg); err != nil {
		t.Fatalf("Draw: %v", err)
	}
	if len(r.clears) != 1 {
		t.Errorf("clears awaiting completion = %d, want 1", len(r.clears))
	}
	index := r.clears[0].index
	r.freeClears(index - 1)
	if len(r.clears) != 1 {
		t.Error("a clear was freed before its submission completed")
	}
	r.freeClears(index)
	if len(r.clears) != 0 {
		t.Error("a completed clear was kept")
	}
	if got, want := f.pixel(t, 1, 1), [4]byte{0, 255, 0, 255}; got != want {
		t.Errorf("pixel after LoadOpClear = %v (BGRA), want green %v", got, want)
	}
}

func TestRendererClearIntoHostEncoder(t *testing.T) {
	f := newRendererFixture(t)
	r, err := newRenderer(f.provider, newRendererApp(&mutableWindow{w: fixtureSize, h: fixtureSize, scale: 1}, boxRoot()))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	enc, err := f.device.CreateCommandEncoder(nil)
	if err != nil {
		t.Fatal(err)
	}
	tg := f.target(gputypes.LoadOpClear)
	tg.ClearColor = gputypes.Color{B: 1, A: 1}
	tg.Encoder = gpucontext.NewCommandEncoder(unsafe.Pointer(enc))
	if err := r.Draw(tg); err != nil {
		t.Fatalf("Draw: %v", err)
	}
	if len(r.clears) != 0 {
		t.Errorf("Draw submitted %d clears of its own; the host owns the encoder", len(r.clears))
	}
	cmd, err := enc.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.queue.Submit(cmd); err != nil {
		t.Fatal(err)
	}
	if got, want := f.pixel(t, 1, 1), [4]byte{255, 0, 0, 255}; got != want {
		t.Errorf("pixel after the host submitted = %v (BGRA), want blue %v", got, want)
	}
}

func TestRendererFollowsWindowSizeAndScale(t *testing.T) {
	f := newRendererFixture(t)
	win := &mutableWindow{w: 8, h: 8, scale: 1}
	a := newRendererApp(win, boxRoot())
	r, err := newRenderer(f.provider, a)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	draw := func() {
		t.Helper()
		if err := r.Draw(f.target(gputypes.LoadOpLoad)); err != nil {
			t.Fatalf("Draw: %v", err)
		}
	}
	draw()
	if r.cc.Width() != 8 || r.cc.Height() != 8 || r.cc.DeviceScale() != 1 {
		t.Fatalf("context = %dx%d@%v, want 8x8@1", r.cc.Width(), r.cc.Height(), r.cc.DeviceScale())
	}

	win.w, win.h = 12, 10
	draw()
	if r.cc.Width() != 12 || r.cc.Height() != 10 {
		t.Errorf("context after resize = %dx%d, want 12x10", r.cc.Width(), r.cc.Height())
	}

	win.scale = 2
	draw()
	if r.cc.DeviceScale() != 2 {
		t.Errorf("context scale = %v, want 2", r.cc.DeviceScale())
	}
	if got := a.Window().Context().Scale(); got != 2 {
		t.Errorf("window scale = %v, want 2", got)
	}

	// A window with no area draws nothing but still honors the clear.
	win.w, win.h = 0, 0
	tg := f.target(gputypes.LoadOpClear)
	tg.ClearColor = gputypes.Color{R: 1, A: 1}
	if err := r.Draw(tg); err != nil {
		t.Fatalf("Draw of an empty window: %v", err)
	}
	if got, want := f.pixel(t, 0, 0), [4]byte{0, 0, 255, 255}; got != want {
		t.Errorf("pixel = %v, want the clear color %v", got, want)
	}
}

func TestRendererWithoutRootDrawsNothing(t *testing.T) {
	f := newRendererFixture(t)
	r, err := newRenderer(f.provider, newRendererApp(&mutableWindow{w: 8, h: 8, scale: 1}, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.Draw(f.target(gputypes.LoadOpLoad)); err != nil {
		t.Fatalf("Draw: %v", err)
	}
	if r.rl.layerTree != nil {
		t.Error("a layer tree was built without a root")
	}
}

func TestRendererScrimFollowsOverlays(t *testing.T) {
	f := newRendererFixture(t)
	a := newRendererApp(&mutableWindow{w: 8, h: 8, scale: 1}, boxRoot())
	r, err := newRenderer(f.provider, a)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	content := primitives.Box().Width(2).Height(2).Background(widget.RGBA8(0, 255, 0, 255))
	content.SetRepaintBoundary(true)
	container := overlay.NewContainer(content, geometry.Sz(8, 8), overlay.WithModal(true))
	a.Window().Overlays().Push(container)
	if err := r.Draw(f.target(gputypes.LoadOpLoad)); err != nil {
		t.Fatalf("Draw with a modal overlay: %v", err)
	}
	if len(r.rl.frameDamageRects) != 0 {
		t.Errorf("damage tracked for a frame the host recomposes: %v", r.rl.frameDamageRects)
	}
	if r.scrim == nil {
		t.Fatal("no scrim entry while a modal overlay is open")
	}
	if want := 1 + 1; r.rl.mainLayerCount >= len(r.rl.layerTree.Children()) || len(r.rl.layerTree.Children()) < want {
		t.Errorf("layer tree has %d children with %d in the main tree; want the overlay after them",
			len(r.rl.layerTree.Children()), r.rl.mainLayerCount)
	}

	a.Window().Overlays().Pop()
	if err := r.Draw(f.target(gputypes.LoadOpLoad)); err != nil {
		t.Fatalf("Draw after the overlay closed: %v", err)
	}
	if r.scrim != nil {
		t.Error("scrim kept after the last overlay closed")
	}
}

func TestRendererScrimResizesAndReleases(t *testing.T) {
	f := newRendererFixture(t)
	r, err := newRenderer(f.provider, newRendererApp(&mutableWindow{w: 8, h: 8, scale: 1}, boxRoot()))
	if err != nil {
		t.Fatal(err)
	}
	released := 0
	r.scrim = &boundaryTexEntry{
		texture: gpucontext.NewTextureView(unsafe.Pointer(f.view)),
		release: func() { released++ },
		width:   4, height: 4,
	}
	r.cc = gg.NewContext(8, 8)
	r.rl.uiApp.Window().Overlays().Push(overlay.NewContainer(primitives.Box(), geometry.Sz(8, 8)))
	r.rl.headless = false
	old := r.scrim
	if err := r.renderScrim(r.cc, 8, 8); err == nil || r.scrim != old || released != 0 {
		t.Fatal("failed resize discarded the previous scrim")
	}
	r.rl.headless = true
	if err := r.renderScrim(r.cc, 8, 8); err != nil {
		t.Fatal(err)
	}
	if released != 1 {
		t.Errorf("a scrim of the wrong size was released %d times, want 1", released)
	}
	if r.scrim == nil || r.scrim.width != 8 || r.scrim.height != 8 {
		t.Errorf("scrim entry = %+v, want 8x8", r.scrim)
	}
	r.Close()
}

func TestRendererClearReportsBadEncoder(t *testing.T) {
	f := newRendererFixture(t)
	r, err := newRenderer(f.provider, newRendererApp(&mutableWindow{w: 8, h: 8, scale: 1}, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	enc, err := f.device.CreateCommandEncoder(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := enc.Finish(); err != nil {
		t.Fatal(err)
	}
	tg := f.target(gputypes.LoadOpClear)
	tg.Encoder = gpucontext.NewCommandEncoder(unsafe.Pointer(enc))
	if err := r.Draw(tg); err == nil {
		t.Error("Draw with a finished encoder: want an error")
	}
}

func TestRendererScrimStartsTransparent(t *testing.T) {
	f := newRendererFixture(t)
	r, err := newRenderer(f.provider, newRendererApp(&mutableWindow{w: fixtureSize, h: fixtureSize, scale: 1}, boxRoot()))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	clearTexture(t, f.device, f.queue, f.view, gputypes.Color{R: 1, A: 1})
	// Stand the fixture's texture in for the scrim's: the software device
	// renders no gg shapes, so only the clear can be seen.
	r.scrim = &boundaryTexEntry{
		texture: gpucontext.NewTextureView(unsafe.Pointer(f.view)),
		width:   fixtureSize, height: fixtureSize,
	}
	r.cc = gg.NewContext(fixtureSize, fixtureSize)
	r.rl.uiApp.Window().Overlays().Push(overlay.NewContainer(primitives.Box(), geometry.Sz(fixtureSize, fixtureSize)))
	if err := r.renderScrim(r.cc, fixtureSize, fixtureSize); err != nil {
		t.Fatal(err)
	}
	if got := f.pixel(t, 3, 3); got != [4]byte{} {
		t.Errorf("scrim pixel = %v, want transparent before the scrim is drawn", got)
	}
}

// TestRendererBlitsTexturesOverHost reaches the blits with stand-in textures:
// without an accelerator gg allocates none, and the blit itself is a no-op.
func TestRendererBlitsTexturesOverHost(t *testing.T) {
	f := newRendererFixture(t)
	a := newRendererApp(&mutableWindow{w: 8, h: 8, scale: 1}, boxRoot())
	r, err := newRenderer(f.provider, a)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	a.Window().Overlays().Push(overlay.NewContainer(primitives.Box(), geometry.Sz(8, 8), overlay.WithModal(true)))
	if err := r.Draw(f.target(gputypes.LoadOpLoad)); err != nil {
		t.Fatalf("Draw: %v", err)
	}
	view := gpucontext.NewTextureView(unsafe.Pointer(f.view))
	for _, entry := range r.rl.boundaryTextures {
		entry.texture = view
	}
	r.scrim.texture = view
	before := r.rl.blitCount
	if err := r.Draw(f.target(gputypes.LoadOpLoad)); err != nil {
		t.Fatalf("Draw: %v", err)
	}
	if r.rl.blitCount == before {
		t.Error("the second frame blitted no boundary texture")
	}

	tex, release := a.Window().Context().CreateGPUTexture(4, 4)
	if release != nil {
		t.Errorf("CreateGPUTexture without an accelerator = %v with a release func", tex)
	}
}

func TestRendererClearReportsBadView(t *testing.T) {
	f := newRendererFixture(t)
	r, err := newRenderer(f.provider, newRendererApp(&mutableWindow{w: 8, h: 8, scale: 1}, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	view, err := f.device.CreateTextureView(f.tex, nil)
	if err != nil {
		t.Fatal(err)
	}
	view.Release()
	tg := f.target(gputypes.LoadOpClear)
	tg.View = gpucontext.NewTextureView(unsafe.Pointer(view))
	if err := r.Draw(tg); err == nil {
		t.Error("clear of a released view: want an error")
	}
}

// An emptied root records an empty scene, which is never flushed: the texture
// with its last content must go, or it would cover the host's frame.
func TestRendererDropsTextureOfEmptyScene(t *testing.T) {
	f := newRendererFixture(t)
	box := primitives.Box().Width(4).Height(4).Background(widget.RGBA8(0, 0, 255, 255))
	a := newRendererApp(&mutableWindow{w: 8, h: 8, scale: 1}, primitives.Box(box))
	r, err := newRenderer(f.provider, a)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.Draw(f.target(gputypes.LoadOpLoad)); err != nil {
		t.Fatalf("Draw: %v", err)
	}
	if len(r.rl.boundaryTextures) != 1 {
		t.Fatalf("boundary entries = %d, want the root's", len(r.rl.boundaryTextures))
	}
	released := 0
	for _, entry := range r.rl.boundaryTextures {
		entry.release = func() { released++ }
	}

	box.SetVisible(false)
	a.Window().Context().Invalidate()
	for range 2 {
		if err := r.Draw(f.target(gputypes.LoadOpLoad)); err != nil {
			t.Fatalf("Draw: %v", err)
		}
	}
	if len(r.rl.boundaryTextures) != 0 || released != 1 {
		t.Errorf("after emptying the root: %d entries, %d releases; want 0 and 1",
			len(r.rl.boundaryTextures), released)
	}
	r.rl.dropBoundaryTexture(1) // no entry: a no-op
}
