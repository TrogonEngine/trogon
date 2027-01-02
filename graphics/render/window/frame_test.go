package window

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/gogpu/gputypes"
	gw "github.com/trogonengine/gpu"
	gogpu "github.com/trogonengine/platform"
	gpuapi "github.com/trogonengine/platform/gpu/types"
)

// The window's draw callback gets a gogpu.Context; here gogpu's headless
// renderer makes one over an offscreen image, with the same encoder and view.
const frameSize = 16

var (
	red   = color.RGBA{255, 0, 0, 255}
	green = color.RGBA{0, 255, 0, 255}
	blue  = color.RGBA{0, 0, 255, 255}
	black = color.RGBA{0, 0, 0, 255}
)

// headless runs in software. Set GOD3_GFX_BACKEND=vulkan to use the GPU.
func headless(t *testing.T) *gogpu.Renderer {
	t.Helper()
	api := gpuapi.GraphicsAPISoftware
	if os.Getenv("GOD3_GFX_BACKEND") == "vulkan" {
		api = gpuapi.GraphicsAPIVulkan
	}
	r, err := gogpu.NewHeadlessRenderer(api)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Destroy(); r.ReleaseInstance() })
	return r
}

// device is r's device, which gogpu exports only through a running window.
func device(r *gogpu.Renderer) *gw.Device {
	return (*gw.Device)(reflect.ValueOf(r).Elem().FieldByName("device").UnsafePointer())
}

// drawHalf runs draw as the window's draw half and returns the frame.
func drawHalf(t *testing.T, r *gogpu.Renderer, p *Plugin, draw func()) *image.RGBA {
	t.Helper()
	t.Cleanup(func() { p.freeLayers(0) })
	img, err := r.RenderToImage(frameSize, frameSize, func(dc *gogpu.Context) {
		p.beginDraw(dc)
		draw()
		p.dc = nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// scene fills the frame the way the renderer does: through gfx.Surface, in a
// command buffer submitted on its own.
func scene(t *testing.T, dev *gw.Device, p *Plugin, c gputypes.Color) {
	t.Helper()
	view, _, _, ok := p.Frame()
	if !ok {
		t.Fatal("no frame")
	}
	enc, err := dev.CreateCommandEncoder(nil)
	if err != nil {
		t.Fatal(err)
	}
	pass, err := enc.BeginRenderPass(&gw.RenderPassDescriptor{ColorAttachments: []gw.RenderPassColorAttachment{{
		View: view.(*gw.TextureView), LoadOp: gputypes.LoadOpClear, StoreOp: gputypes.StoreOpStore, ClearValue: c,
	}}})
	if err == nil {
		err = pass.End()
	}
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := enc.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dev.Queue().Submit(cmd); err != nil {
		t.Fatal(err)
	}
}

// leftHalf returns a DrawFrame callback that records a green left half into
// the frame's encoder and keeps the rest.
func leftHalf(t *testing.T, dev *gw.Device) func(FrameTarget) error {
	t.Helper()
	sh, err := dev.CreateShaderModule(&gw.ShaderModuleDescriptor{WGSL: `
@vertex fn vs(@builtin(vertex_index) i: u32) -> @builtin(position) vec4f {
	var p = array<vec2f, 6>(vec2f(-1, -1), vec2f(0, -1), vec2f(0, 1), vec2f(-1, -1), vec2f(0, 1), vec2f(-1, 1));
	return vec4f(p[i], 0, 1);
}
@fragment fn fs() -> @location(0) vec4f { return vec4f(0, 1, 0, 1); }`})
	if err != nil {
		t.Fatal(err)
	}
	layout, err := dev.CreatePipelineLayout(&gw.PipelineLayoutDescriptor{})
	if err != nil {
		t.Fatal(err)
	}
	pipe, err := dev.CreateRenderPipeline(&gw.RenderPipelineDescriptor{
		Layout:      layout,
		Vertex:      gw.VertexState{Module: sh, EntryPoint: "vs"},
		Primitive:   gputypes.PrimitiveState{Topology: gputypes.PrimitiveTopologyTriangleList},
		Multisample: gputypes.DefaultMultisampleState(),
		Fragment: &gw.FragmentState{Module: sh, EntryPoint: "fs", Targets: []gputypes.ColorTargetState{{
			Format: gputypes.TextureFormatBGRA8Unorm, WriteMask: gputypes.ColorWriteMaskAll,
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pipe.Release(); layout.Release(); sh.Release() })
	return func(f FrameTarget) error {
		if f.Width != frameSize || f.Height != frameSize || f.ScaleFactor != 1 {
			t.Errorf("target is %dx%d at %g", f.Width, f.Height, f.ScaleFactor)
		}
		pass, err := (*gw.CommandEncoder)(f.Encoder.Pointer()).BeginRenderPass(&gw.RenderPassDescriptor{ColorAttachments: []gw.RenderPassColorAttachment{{
			View: (*gw.TextureView)(f.View.Pointer()), LoadOp: gputypes.LoadOpLoad, StoreOp: gputypes.StoreOpStore,
		}}})
		if err != nil {
			return err
		}
		pass.SetPipeline(pipe)
		pass.Draw(gputypes.DrawArgs{VertexCount: 6, InstanceCount: 1})
		return pass.End()
	}
}

func wantHalves(t *testing.T, img *image.RGBA, left, right color.RGBA) {
	t.Helper()
	if got := img.RGBAAt(4, 8); got != left {
		t.Errorf("left half is %v, want %v", got, left)
	}
	if got := img.RGBAAt(12, 8); got != right {
		t.Errorf("right half is %v, want %v", got, right)
	}
}

func fill(c color.RGBA, r image.Rectangle) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, frameSize, frameSize))
	paint(img, c, r)
	return img
}

func paint(img *image.RGBA, c color.RGBA, r image.Rectangle) {
	draw.Draw(img, r, image.NewUniform(c), image.Point{}, draw.Src)
}

func TestStartupLayerSurvivesFirstDraw(t *testing.T) {
	r := headless(t)
	menu := fill(red, image.Rect(0, 0, frameSize, frameSize))
	p := NewPlugin(Config{StartupScreen: func(w, h int) *image.RGBA {
		if w != frameSize || h != frameSize {
			t.Errorf("startup screen got %d x %d", w, h)
		}
		return menu
	}})
	t.Cleanup(func() { p.freeLayers(0) })
	img, err := r.RenderToImage(frameSize, frameSize, p.drawStartup)
	if err != nil {
		t.Fatal(err)
	}
	wantHalves(t, img, red, red)
	if s := p.Stats(); !s.StartupScreen || s.Draws != 0 || p.dc != nil || p.drawn != 1 {
		t.Fatal("startup must leave a reusable layer outside simulation", s)
	}
	tex := p.layers[0].tex
	left := image.Rect(0, 0, 8, frameSize)
	paint(menu, green, left)
	img = drawHalf(t, r, p, func() {
		if err := p.DrawOverlayRegion(menu, left); err != nil {
			t.Error(err)
		}
	})
	wantHalves(t, img, green, red)
	if len(p.layers) != 1 || p.layers[0].tex != tex {
		t.Error("first draw replaced the menu texture")
	}
}

// DrawFrame draws over a scene submitted before it and keeps the rest of it.
func TestDrawFrameOverScene(t *testing.T) {
	r, p := headless(t), NewPlugin(Config{})
	ui := leftHalf(t, device(r))
	img := drawHalf(t, r, p, func() {
		scene(t, device(r), p, gputypes.Color{B: 1, A: 1})
		acquired := p.acquired.Load()
		if err := p.DrawFrame(ui); err != nil {
			t.Error(err)
		}
		if !p.asked || !p.gotImage || p.acquired.Load() != acquired {
			t.Errorf("asked %v, gotImage %v, acquired moved %v", p.asked, p.gotImage, p.acquired.Load() != acquired)
		}
	})
	wantHalves(t, img, green, blue)
}

// Calls land in the order they are made: DrawFrame over an earlier overlay,
// a later overlay over both, and neither clears what is under it.
func TestDrawFrameOrder(t *testing.T) {
	r, p := headless(t), NewPlugin(Config{})
	ui := leftHalf(t, device(r))
	img := drawHalf(t, r, p, func() {
		scene(t, device(r), p, gputypes.Color{B: 1, A: 1})
		if err := p.DrawOverlay(fill(red, image.Rect(0, 0, frameSize, frameSize))); err != nil {
			t.Error(err)
		}
		if err := p.DrawFrame(ui); err != nil {
			t.Error(err)
		}
	})
	wantHalves(t, img, green, red)

	img = drawHalf(t, r, p, func() {
		scene(t, device(r), p, gputypes.Color{B: 1, A: 1})
		if err := p.DrawFrame(ui); err != nil {
			t.Error(err)
		}
		if err := p.DrawOverlay(fill(red, image.Rect(0, 0, frameSize, 4))); err != nil {
			t.Error(err)
		}
	})
	wantHalves(t, img, green, blue)
	if got := img.RGBAAt(4, 1); got != red {
		t.Errorf("the later overlay is %v, want %v", got, red)
	}
}

// Every overlay of a frame keeps its own picture, also when the sizes are
// equal, and an image that stays is found again in the next frame.
func TestOverlaysOfOneSize(t *testing.T) {
	r, p := headless(t), NewPlugin(Config{})
	draw := func(imgs ...*image.RGBA) *image.RGBA {
		t.Helper()
		return drawHalf(t, r, p, func() {
			scene(t, device(r), p, gputypes.Color{B: 1, A: 1})
			for _, img := range imgs {
				if err := p.DrawOverlay(img); err != nil {
					t.Error(err)
				}
			}
		})
	}
	left, right := image.Rect(0, 0, 8, frameSize), image.Rect(8, 0, frameSize, frameSize)
	hud, pad := fill(red, left), fill(green, right)
	wantHalves(t, draw(hud, pad), red, green)
	first, second := p.layers[0].tex, p.layers[1].tex
	wantHalves(t, draw(hud, fill(black, right)), red, black) // the second changed
	if len(p.layers) != 2 || p.layers[0].tex != first || p.layers[1].tex != second {
		t.Error("a changed image did not take its texture again")
	}
	wantHalves(t, draw(pad, hud), red, green) // the order did
	wantHalves(t, draw(hud), red, blue)       // one went away
	wantHalves(t, draw(hud, hud), red, blue)
	if len(p.layers) != 1 {
		t.Errorf("one image holds %d textures", len(p.layers))
	}
}

// A changed part of an overlay that the frame already holds must not change
// what was drawn, and the next frame must start from the newest picture.
func TestOverlayRegionTwiceInOneFrame(t *testing.T) {
	r, p := headless(t), NewPlugin(Config{})
	left, right := image.Rect(0, 0, 8, frameSize), image.Rect(8, 0, frameSize, frameSize)
	img := fill(red, left)
	overlay := func(part image.Rectangle) {
		t.Helper()
		if err := p.DrawOverlayRegion(img, part); err != nil {
			t.Error(err)
		}
	}
	got := drawHalf(t, r, p, func() {
		scene(t, device(r), p, gputypes.Color{B: 1, A: 1})
		overlay(left)
		paint(img, color.RGBA{}, left)
		paint(img, green, right)
		overlay(img.Rect)
	})
	wantHalves(t, got, red, green)
	got = drawHalf(t, r, p, func() {
		scene(t, device(r), p, gputypes.Color{B: 1, A: 1})
		corner := image.Rect(0, 0, 2, 2)
		paint(img, red, corner)
		overlay(corner)
	})
	wantHalves(t, got, blue, green)
	if c := got.RGBAAt(0, 0); c != red {
		t.Errorf("the changed corner is %v, want %v", c, red)
	}
}

// A frame with no scene starts black, and counts as an acquired image.
func TestDrawFrameWithoutScene(t *testing.T) {
	r, p := headless(t), NewPlugin(Config{})
	ui := leftHalf(t, device(r))
	img := drawHalf(t, r, p, func() {
		if err := p.DrawFrame(ui); err != nil {
			t.Error(err)
		}
		if !p.asked || !p.gotImage || p.acquired.Load() == 0 {
			t.Errorf("asked %v, gotImage %v, acquired %d", p.asked, p.gotImage, p.acquired.Load())
		}
	})
	wantHalves(t, img, green, black)
}

// A failed callback reports its error and leaves the scene under the
// overlays that follow.
func TestDrawFrameCallbackError(t *testing.T) {
	r, p := headless(t), NewPlugin(Config{})
	boom := errors.New("boom")
	img := drawHalf(t, r, p, func() {
		scene(t, device(r), p, gputypes.Color{B: 1, A: 1})
		if err := p.DrawFrame(func(FrameTarget) error { return boom }); !errors.Is(err, boom) {
			t.Errorf("DrawFrame = %v, want %v", err, boom)
		}
		if err := p.DrawOverlay(fill(red, image.Rect(0, 0, 8, frameSize))); err != nil {
			t.Error(err)
		}
	})
	wantHalves(t, img, red, blue)
}

func TestDrawFrameSkips(t *testing.T) {
	p := NewPlugin(Config{})
	never := func(FrameTarget) error { t.Error("drew without a frame"); return nil }
	if err := p.DrawFrame(never); err == nil || !strings.Contains(err.Error(), "outside FrameDraw") {
		t.Errorf("outside the draw half: %v", err)
	}

	// Outside RenderToImage the context's surface is not configured, as a
	// minimized window's is not: it has no image and no size.
	r := headless(t)
	var dc *gogpu.Context
	if _, err := r.RenderToImage(1, 1, func(c *gogpu.Context) { dc = c }); err != nil {
		t.Fatal(err)
	}
	p.dc, p.asked = dc, false
	if err := p.DrawFrame(never); err != nil {
		t.Errorf("no image: %v", err)
	}
	if !p.asked || p.gotImage {
		t.Errorf("no image: asked %v, gotImage %v", p.asked, p.gotImage)
	}
}

// When the scene asked for the image and got none, a second try could still
// succeed and present the UI over black, so DrawFrame does not make one.
func TestDrawFrameAfterMissedScene(t *testing.T) {
	r, p := headless(t), NewPlugin(Config{})
	drawHalf(t, r, p, func() {
		p.asked = true
		if err := p.DrawFrame(func(FrameTarget) error { t.Error("drew without the scene"); return nil }); err != nil {
			t.Error(err)
		}
		if p.gotImage {
			t.Error("DrawFrame acquired an image")
		}
	})
}

// The same holds for the panels and overlays. A missing image is no error: it
// happens while a window changes its size.
func TestOverlayAfterMissedScene(t *testing.T) {
	r, p := headless(t), NewPlugin(Config{})
	img := fill(red, image.Rect(0, 0, frameSize, frameSize))
	drawHalf(t, r, p, func() {
		p.asked = true
		for _, draw := range []func(*image.RGBA) error{p.DrawOverlay, p.DrawPanel, p.DrawPrompt} {
			if err := draw(img); err != nil {
				t.Error(err)
			}
		}
		if p.gotImage {
			t.Error("the frame shows the overlay without the scene")
		}
	})

	// A surface that has a size but no image, as after its loss.
	var dc *gogpu.Context
	if _, err := r.RenderToImage(1, 1, func(c *gogpu.Context) { dc = c }); err != nil {
		t.Fatal(err)
	}
	surface := reflect.ValueOf(dc).Elem().FieldByName("surface")
	if surface.IsNil() {
		surface = reflect.ValueOf(r).Elem().FieldByName("primary")
	}
	for _, name := range []string{"width", "height"} {
		*(*uint32)(surface.Elem().FieldByName(name).Addr().UnsafePointer()) = frameSize
	}
	p.beginDraw(dc)
	if err := p.DrawOverlay(img); err != nil {
		t.Errorf("no image: %v", err)
	}
	if !p.asked || p.gotImage {
		t.Errorf("no image: asked %v, gotImage %v", p.asked, p.gotImage)
	}
}

// An overlay in a frame without a scene is over black.
func TestOverlayWithoutScene(t *testing.T) {
	r, p := headless(t), NewPlugin(Config{})
	img := drawHalf(t, r, p, func() {
		if err := p.DrawOverlay(fill(red, image.Rect(0, 0, 8, frameSize))); err != nil {
			t.Error(err)
		}
		if !p.asked || !p.gotImage || p.acquired.Load() == 0 {
			t.Errorf("asked %v, gotImage %v, acquired %d", p.asked, p.gotImage, p.acquired.Load())
		}
	})
	wantHalves(t, img, red, black)
}

func TestCheckFrameFormat(t *testing.T) {
	if err := checkFrameFormat(gputypes.TextureFormatBGRA8Unorm); err != nil {
		t.Error(err)
	}
	for _, f := range []gputypes.TextureFormat{gputypes.TextureFormatBGRA8UnormSrgb, gputypes.TextureFormatRGBA8Unorm} {
		if err := checkFrameFormat(f); err == nil || !strings.Contains(err.Error(), f.String()) {
			t.Errorf("%v: %v", f, err)
		}
	}
}
