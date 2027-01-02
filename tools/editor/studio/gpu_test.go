package studio

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/gogpu/gpucontext"
	"github.com/gogpu/gputypes"
	wgpu "github.com/trogonengine/gpu"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render/window"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// view is Studio showing one of its views.
type view struct {
	name string
	s    *studio
	open bool // the 3D scene shows through
}

// hudViews opens the example project in the 3D, 2D and screen views.
func hudViews(t testing.TB) []view {
	t.Helper()
	views := []view{{name: "3D", open: true}, {name: "2D"}, {name: "Screen"}}
	for i, key := range []platform.Key{0, keyFlat, keyCanvas} {
		s, err := screenStudio(t, t.TempDir(), "screens/hud.screen", "../examples/minimal/screens/hud.screen", false)
		if err != nil {
			t.Fatal(err)
		}
		if key != 0 {
			s.execute(key, false)
		}
		views[i].s = s
	}
	return views
}

// eachView runs check with Studio in each of its views.
func eachView(t *testing.T, check func(t *testing.T, s *studio, open bool)) {
	t.Helper()
	_, graph := newGrove(t, nil)
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../panels/character/testdata")); err != nil {
		t.Fatal(err)
	}
	a := core.NewApp(store.NewPlugin(), previewTypes{})
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Shutdown() })
	char := &studio{root: root, path: "level.scene", charPath: "guide.character"}
	if err := char.Init(a); err != nil {
		t.Fatal(err)
	}
	char.execute(keyCharacter, false)
	if !char.char.on {
		t.Fatal(char.status)
	}
	for _, v := range append(hudViews(t), view{"Graph", graph, true}, view{"Character", char, false}) {
		// The handles of the selection and the axes are drawn over the scene.
		opts := v.s.options()
		opts.DragToMove, opts.Axes3D = false, false
		v.s.prefs = &opts
		t.Run(v.name, func(t *testing.T) { check(t, v.s, v.open) })
	}
}

// paintOn paints size points into out pixels, on the CPU layer, or on g if it
// is set, and returns the buttons.
func paintOn(t testing.TB, s *studio, g *gpuUI, size, out image.Point) []button {
	t.Helper()
	s.gpu = g
	s.paintAt(size, out)
	if g != nil {
		if err := g.commit(); err != nil {
			t.Fatal(err)
		}
	}
	s.gpu = nil
	return slices.Clone(s.buttons)
}

// sameButton compares all of a button but its action.
func sameButton(a, b button) bool {
	return a.bounds == b.bounds && a.key == b.key && a.ctrl == b.ctrl && a.index == b.index &&
		a.field == b.field && a.step == b.step && a.extend == b.extend && (a.do == nil) == (b.do == nil)
}

func absDiff(a, b uint8) int { return max(int(a), int(b)) - min(int(a), int(b)) }

// differing returns the share of got's pixels with a channel more than 32
// off want's.
func differing(got, want *image.RGBA) float64 {
	n := 0
	for i := 0; i < len(want.Pix); i += 4 {
		for c := range 4 {
			if d := int(got.Pix[i+c]) - int(want.Pix[i+c]); d < -32 || d > 32 {
				n++
				break
			}
		}
	}
	return float64(n) / float64(len(want.Pix)/4)
}

// TestUIPaths paints each view on the CPU layer and through the widgets
// that the GPU renderer draws. Both lay out the same buttons and show the
// same picture but for the text, whose glyphs the canvas hints and places by
// itself, and nothing is drawn where the 3D scene shows through.
func TestUIPaths(t *testing.T) {
	for _, c := range []struct{ size, out image.Point }{
		{image.Pt(1280, 800), image.Pt(1280, 800)}, {image.Pt(960, 600), image.Pt(960, 600)},
		{image.Pt(1707, 960), image.Pt(1707, 960)}, {image.Pt(1280, 800), image.Pt(2560, 1600)},
	} {
		eachView(t, func(t *testing.T, s *studio, open bool) {
			want := paintOn(t, s, nil, c.size, c.out)
			g := newUI()
			if got := paintOn(t, s, g, c.size, c.out); !slices.EqualFunc(got, want, sameButton) || len(want) == 0 {
				t.Errorf("buttons at %v: %v, the layer has %v", c.out, got, want)
			}
			// Boundaries record scenes, whose text is spaced differently.
			g.root.SetRepaintBoundary(false)
			g.root.shot.SetRepaintBoundary(false)
			g.root.over.SetRepaintBoundary(false)
			out := offscreen.NewRenderer(c.out.X, c.out.Y, offscreen.WithBackground(widget.ColorTransparent))
			out.Render(g.root)
			save(t, out.Image(), s.layer)
			if d := differing(out.Image(), s.layer); d > 0.025 {
				t.Errorf("%.3f%% of the pixels differ at %v", 100*d, c.out)
			}
			v := painter{size: c.size, out: c.out}.px(s.viewRect(c.size))
			for _, o := range g.ops {
				if open && o.r.Overlaps(v) {
					t.Errorf("%+v painted over the viewport %v", o, v)
				}
			}
			for y := v.Min.Y; y < v.Max.Y; y++ {
				for x := v.Min.X; x < v.Max.X; x++ {
					if a, b := out.Image().RGBAAt(x, y).A, s.layer.RGBAAt(x, y).A; (a == 0) != open || (b == 0) != open {
						t.Fatalf("alpha %d on the canvas and %d on the layer at %d,%d, open viewport %v", a, b, x, y, open)
					}
				}
			}
		})
	}
}

// save writes the pictures of the GPU's path and the CPU's side by side for
// review.
func save(t *testing.T, got, want *image.RGBA) {
	t.Helper()
	dir := os.Getenv("STUDIO_CAPTURE_DIR")
	if dir == "" {
		return
	}
	both := image.NewRGBA(image.Rect(0, 0, 2*got.Rect.Dx(), got.Rect.Dy()))
	draw.Draw(both, both.Rect, image.NewUniform(color.RGBA{32, 35, 38, 255}), image.Point{}, draw.Src)
	draw.Draw(both, got.Rect, got, image.Point{}, draw.Over)
	draw.Draw(both, want.Rect.Add(image.Pt(got.Rect.Dx(), 0)), want, image.Point{}, draw.Over)
	savePNG(t, filepath.Join(dir, strings.ReplaceAll(t.Name(), "/", "-")+".png"), both)
}

// TestUnchangedUI repaints without a change: no layer is recorded again and
// the screen preview is not uploaded. A change repaints.
func TestUnchangedUI(t *testing.T) {
	size := image.Pt(1280, 800)
	eachView(t, func(t *testing.T, s *studio, _ bool) {
		g := newUI()
		dirty := func() bool {
			w := g.app.Window()
			defer w.ClearDirtyBoundaries()
			return w.HasDirtyBoundaries()
		}
		paintOn(t, s, g, size, size)
		if !dirty() {
			t.Fatal("the first paint has nothing to draw")
		}
		paintOn(t, s, g, size, size)
		if dirty() {
			t.Error("an unchanged paint is drawn again")
		}
		s.status += " changed"
		paintOn(t, s, g, size, size)
		if !dirty() {
			t.Error("a change is not drawn")
		}
	})
}

// TestScreenPicture changes the widgets of the screen view without a repaint
// of Studio. Only their picture is drawn again.
func TestScreenPicture(t *testing.T) {
	root := t.TempDir()
	writeSettings(t, root)
	a, _, err := designStudio(t, root, false)
	if err != nil {
		t.Fatal(err)
	}
	g := newUI()
	a.s.gpu = g
	a.s.execute(keyCanvas, false)
	a.s.paint(a.size)
	commit := func() {
		if err := g.commit(); err != nil {
			t.Fatal(err)
		}
	}
	commit()
	ver, under, over := g.root.shot.ver, len(g.root.ops), len(g.root.over.ops)
	if g.root.shot.img == nil || under == 0 || over == 0 {
		t.Fatal("the view is not drawn", under, over)
	}
	g.app.Window().ClearDirtyBoundaries()
	a.s.design.editor.RequestRedraw()
	a.s.stepDesign(time.Now())
	if !a.s.upload {
		t.Error("the window is not told to draw")
	}
	commit()
	if g.root.shot.ver == ver || !g.app.Window().HasDirtyBoundaries() {
		t.Error("the change is not drawn")
	}
	if len(g.root.ops) != under || len(g.root.over.ops) != over {
		t.Error("Studio's own controls were drawn again")
	}
}

// gpuHost hands a wgpu device to newGPU the way the window does.
type gpuHost struct {
	adapter *wgpu.Adapter
	device  *wgpu.Device
}

func (h *gpuHost) Device() gpucontext.Device             { return wgpu.DeviceToHandle(h.device) }
func (h *gpuHost) Queue() gpucontext.Queue               { return wgpu.QueueToHandle(h.device.Queue()) }
func (h *gpuHost) Adapter() gpucontext.Adapter           { return wgpu.AdapterToHandle(h.adapter) }
func (h *gpuHost) AdapterInfo() gpucontext.AdapterInfo   { return gpucontext.AdapterInfo{} }
func (h *gpuHost) Features() gputypes.Features           { return 0 }
func (h *gpuHost) SurfaceFormat() gputypes.TextureFormat { return gputypes.TextureFormatBGRA8Unorm }
func (h *gpuHost) DownlevelCapabilities() gputypes.DownlevelCapabilities {
	return gputypes.DownlevelCapabilities{}
}

// hardwareGPU opens a hardware adapter, or skips the test.
func hardwareGPU(t testing.TB) *gpuHost {
	t.Helper()
	instance, err := wgpu.CreateInstance(&wgpu.InstanceDescriptor{Backends: wgpu.BackendsVulkan | wgpu.BackendsMetal})
	if err != nil {
		t.Skip("no GPU instance:", err)
	}
	t.Cleanup(instance.Release)
	adapter, err := instance.RequestAdapter(&wgpu.RequestAdapterOptions{PowerPreference: wgpu.PowerPreferenceHighPerformance})
	if err != nil {
		t.Skip("no GPU adapter:", err)
	}
	t.Cleanup(adapter.Release)
	if adapter.Info().DeviceType == gputypes.DeviceTypeCPU {
		t.Skip("software rasterizer:", adapter.Info().Name)
	}
	device, err := adapter.RequestDevice(nil)
	if err != nil {
		t.Skip("no GPU device:", err)
	}
	t.Cleanup(device.Release)
	return &gpuHost{adapter, device}
}

// frame is an image of the window, cleared to the colour of a scene.
type frame struct {
	t    testing.TB
	dev  *wgpu.Device
	size image.Point
	tex  *wgpu.Texture
	view *wgpu.TextureView
}

func newFrame(t testing.TB, dev *wgpu.Device, size image.Point) *frame {
	t.Helper()
	tex, err := dev.CreateTexture(&wgpu.TextureDescriptor{
		Size: wgpu.Extent3D{Width: uint32(size.X), Height: uint32(size.Y), DepthOrArrayLayers: 1}, MipLevelCount: 1, SampleCount: 1,
		Dimension: gputypes.TextureDimension2D, Format: gputypes.TextureFormatBGRA8Unorm,
		Usage: gputypes.TextureUsageRenderAttachment | gputypes.TextureUsageCopySrc,
	})
	if err != nil {
		t.Fatal(err)
	}
	view, err := dev.CreateTextureView(tex, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { view.Release(); tex.Release() })
	return &frame{t, dev, size, tex, view}
}

// draw clears the frame to magenta and draws g over it, in one command
// buffer like the window's.
func (f *frame) draw(g *gpuUI) {
	f.t.Helper()
	enc, err := f.dev.CreateCommandEncoder(nil)
	if err != nil {
		f.t.Fatal(err)
	}
	pass, err := enc.BeginRenderPass(&wgpu.RenderPassDescriptor{ColorAttachments: []wgpu.RenderPassColorAttachment{{
		View: f.view, LoadOp: gputypes.LoadOpClear, StoreOp: gputypes.StoreOpStore, ClearValue: gputypes.Color{R: 1, B: 1, A: 1},
	}}})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := pass.End(); err != nil {
		f.t.Fatal(err)
	}
	if err := g.draw(window.FrameTarget{
		View: gpucontext.NewTextureView(unsafe.Pointer(f.view)), Width: uint32(f.size.X), Height: uint32(f.size.Y),
		ScaleFactor: 1, Encoder: gpucontext.NewCommandEncoder(unsafe.Pointer(enc)),
	}); err != nil {
		f.t.Fatal(err)
	}
	f.submit(enc)
}

func (f *frame) submit(enc *wgpu.CommandEncoder) {
	f.t.Helper()
	cmd, err := enc.Finish()
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.dev.Queue().Submit(cmd); err != nil {
		f.t.Fatal(err)
	}
}

// read returns the frame's pixels.
func (f *frame) read() *image.RGBA {
	f.t.Helper()
	row := (uint32(f.size.X)*4 + 255) &^ 255
	n := uint64(row) * uint64(f.size.Y)
	buf, err := f.dev.CreateBuffer(&wgpu.BufferDescriptor{Size: n, Usage: gputypes.BufferUsageCopyDst | gputypes.BufferUsageMapRead})
	if err != nil {
		f.t.Fatal(err)
	}
	defer buf.Release()
	enc, err := f.dev.CreateCommandEncoder(nil)
	if err != nil {
		f.t.Fatal(err)
	}
	enc.CopyTextureToBuffer(f.tex, buf, []wgpu.BufferTextureCopy{{
		TextureBase: wgpu.ImageCopyTexture{Texture: f.tex}, BufferLayout: wgpu.ImageDataLayout{BytesPerRow: row, RowsPerImage: uint32(f.size.Y)},
		Size: wgpu.Extent3D{Width: uint32(f.size.X), Height: uint32(f.size.Y), DepthOrArrayLayers: 1},
	}})
	f.submit(enc)
	if err := buf.Map(context.Background(), wgpu.MapModeRead, 0, n); err != nil {
		f.t.Fatal(err)
	}
	m, err := buf.MappedRange(0, n)
	if err != nil {
		f.t.Fatal(err)
	}
	img := image.NewRGBA(image.Rectangle{Max: f.size})
	for y := range f.size.Y {
		line := m.Bytes()[y*int(row):]
		for x := range f.size.X {
			img.Pix[y*img.Stride+x*4], img.Pix[y*img.Stride+x*4+1] = line[x*4+2], line[x*4+1]
			img.Pix[y*img.Stride+x*4+2], img.Pix[y*img.Stride+x*4+3] = line[x*4], line[x*4+3]
		}
	}
	m.Release()
	_ = buf.Unmap()
	return img
}

// TestGPUFrame draws each view over a frame with the GPU. The scene shows
// through the 3D viewport untouched, and elsewhere the frame is the CPU
// layer but for the text, whose glyphs the GPU places at fractions of a
// pixel: fewer than 2% of the pixels differ. Without the text they are the
// same, also where controls lie on each other.
func TestGPUFrame(t *testing.T) {
	host := hardwareGPU(t)
	g, err := newGPU(host)
	if err != nil {
		t.Skip(err)
	}
	defer func() {
		_ = host.device.WaitIdle()
		g.close()
	}()
	size := image.Pt(1280, 800)
	f := newFrame(t, host.device, size)
	eachView(t, func(t *testing.T, s *studio, open bool) {
		f.t = t
		paintOn(t, s, nil, size, size)
		paintOn(t, s, g, size, size)
		f.draw(g)
		first := f.read()
		save(t, first, s.layer)
		v := s.viewRect(size)
		want := image.NewRGBA(s.layer.Rect)
		copy(want.Pix, s.layer.Pix)
		for y := v.Min.Y; open && y < v.Max.Y; y++ {
			for x := v.Min.X; x < v.Max.X; x++ {
				if c := first.RGBAAt(x, y); c.R != 255 || c.G != 0 || c.B != 255 || c.A != 255 {
					t.Fatalf("the viewport has %v at %d,%d", c, x, y)
				}
				want.SetRGBA(x, y, first.RGBAAt(x, y))
			}
		}
		if d := differing(first, want); d > 0.02 {
			t.Errorf("%.2f%% of the pixels differ", 100*d)
		}
		// The next frame has the whole UI too, without a repaint.
		f.draw(g)
		if !slices.Equal(f.read().Pix, first.Pix) {
			t.Error("the second frame differs")
		}

		// With the pointer on a stepper, its mark lies on the field.
		if i := slices.IndexFunc(s.buttons, func(b button) bool { return b.key == platform.KeyRight || b.step != 0 }); i >= 0 {
			s.mouse = center(s.buttons[i].bounds)
		}
		paintOn(t, s, g, size, size)
		g.ops = slices.DeleteFunc(g.ops, func(o op) bool { return o.kind == opText })
		if err := g.commit(); err != nil {
			t.Fatal(err)
		}
		f.draw(g)
		got := f.read()
		plain := raster{layer: image.NewRGBA(want.Rect)}
		draw.Draw(plain.layer, want.Rect, image.NewUniform(color.RGBA{255, 0, 255, 255}), image.Point{}, draw.Src)
		for _, o := range g.ops {
			switch o.kind {
			case opFill:
				plain.fill(o.r, o.c)
			case opBox:
				plain.box(o.r, o.look)
			case opIcon:
				plain.icon(o.name, o.r.Min, o.r.Dy(), o.c)
			case opImage:
				plain.image(o.r, o.img, o.ver)
			}
		}
		for y := range size.Y {
			for x := range size.X {
				a, b := got.RGBAAt(x, y), plain.layer.RGBAAt(x, y)
				if d := max(absDiff(a.R, b.R), absDiff(a.G, b.G), absDiff(a.B, b.B)); d > 12 {
					t.Fatalf("without text, %d,%d is %v, the layer has %v", x, y, a, b)
				}
			}
		}
	})
}

// TestGPUFrameScaled draws the 3D view at window sizes and scales whose
// points are not pixels. The viewport is open where the 3D panel and the hit
// test place it, to the pixel, and the rest is as on the CPU layer.
func TestGPUFrameScaled(t *testing.T) {
	testGPUFrameScaled(t, DefaultSettings())
}

func TestGPUFrameDocked(t *testing.T) {
	opts := DefaultSettings()
	opts.InspectorLeft = true
	opts.HierarchyWidth, opts.InspectorWidth = 293, 337
	testGPUFrameScaled(t, opts)
}

func testGPUFrameScaled(t *testing.T, opts Settings) {
	opts.DragToMove, opts.Axes3D = false, false // keep the handles and axes off the scene
	host := hardwareGPU(t)
	g, err := newGPU(host)
	if err != nil {
		t.Skip(err)
	}
	defer func() {
		_ = host.device.WaitIdle()
		g.close()
	}()
	s := hudViews(t)[0].s
	s.prefs = &opts
	for _, c := range []struct {
		win   image.Point
		scale float64
	}{{image.Pt(800, 500), 1}, {image.Pt(1366, 768), 1}, {image.Pt(1921, 1081), 1.25}, {image.Pt(1920, 1200), 1.5}, {image.Pt(2560, 1440), 2}} {
		size := logical(c.win.X, c.win.Y, c.scale)
		paintOn(t, s, nil, size, c.win)
		want := s.layer
		paintOn(t, s, g, size, c.win)
		f := newFrame(t, host.device, c.win)
		f.draw(g)
		img := f.read()
		v := painter{size: size, out: c.win}.px(s.viewRect(size))
		for y := range c.win.Y {
			for x := range c.win.X {
				in := image.Pt(x, y).In(v)
				if scene := img.RGBAAt(x, y) == (color.RGBA{255, 0, 255, 255}); scene != in {
					t.Fatalf("window %v at %v: the scene shows at %d,%d: %v, the viewport is %v", c.win, c.scale, x, y, scene, v)
				}
				if in {
					want.SetRGBA(x, y, img.RGBAAt(x, y))
				}
			}
		}
		if d := differing(img, want); d > 0.02 {
			t.Errorf("window %v at %v: %.2f%% of the pixels differ", c.win, c.scale, 100*d)
		}
	}
}

// BenchmarkPaint times one repaint of each view at 1280 by 800: on the CPU
// layer without its upload, and on the GPU until the device is idle. The
// frames are drawn again without a repaint too.
func BenchmarkPaint(b *testing.B) {
	size := image.Pt(1280, 800)
	host := hardwareGPU(b)
	g, err := newGPU(host)
	if err != nil {
		b.Skip(err)
	}
	defer g.close()
	f := newFrame(b, host.device, size)
	for _, v := range hudViews(b) {
		s := v.s
		b.Run(v.name+"/CPU", func(b *testing.B) {
			for b.Loop() {
				s.paint(size)
			}
		})
		status := s.status
		for _, c := range []struct {
			name    string
			repaint bool
		}{{"GPU", true}, {"GPUUnchanged", false}} {
			b.Run(v.name+"/"+c.name, func(b *testing.B) {
				s.gpu = g
				defer func() { s.gpu, s.status = nil, status }()
				for i := 0; b.Loop(); i++ {
					if c.repaint {
						s.status = []string{"one", "two"}[i%2] // else nothing is drawn again
						s.paint(size)
						if err := g.commit(); err != nil {
							b.Fatal(err)
						}
					}
					f.draw(g)
					if err := host.device.WaitIdle(); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
