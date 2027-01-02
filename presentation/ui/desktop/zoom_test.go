//go:build !nogpu

package desktop

import (
	"fmt"
	"math"
	"testing"

	"github.com/gogpu/gputypes"
	"github.com/trogonengine/canvas"
	"github.com/trogonengine/gpu"
	"github.com/trogonengine/platform"
	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/dnd"
)

// softwareFrame returns a frame of a window of w × h pixels that is drawn
// without a display, at a scale of the display.
func softwareFrame(t *testing.T, w, h int, scale float64) (*gogpu.App, *gogpu.Context) {
	t.Helper()
	device, _, cleanup := createSoftwareDevice(t)
	t.Cleanup(cleanup)
	texture, err := device.CreateTexture(&wgpu.TextureDescriptor{
		Size:          wgpu.Extent3D{Width: uint32(w), Height: uint32(h), DepthOrArrayLayers: 1},
		MipLevelCount: 1,
		SampleCount:   1,
		Dimension:     wgpu.TextureDimension2D,
		Format:        gputypes.TextureFormatRGBA8Unorm,
		Usage:         wgpu.TextureUsageRenderAttachment,
	})
	if err != nil {
		t.Fatalf("create surface texture: %v", err)
	}
	t.Cleanup(texture.Release)
	view, err := device.CreateTextureView(texture, nil)
	if err != nil {
		t.Fatalf("create surface view: %v", err)
	}
	t.Cleanup(view.Release)

	renderer, target, dc := &gogpu.Renderer{}, &gogpu.RenderTarget{}, &gogpu.Context{}
	setPrivateTestField(renderer, "device", device)
	setPrivateTestField(renderer, "surfaceFormat", gputypes.TextureFormatRGBA8Unorm)
	setPrivateTestField(renderer, "primary", target)
	setPrivateTestField(target, "renderer", renderer)
	setPrivateTestField(target, "format", gputypes.TextureFormatRGBA8Unorm)
	setPrivateTestField(target, "width", uint32(w))
	setPrivateTestField(target, "height", uint32(h))
	setPrivateTestField(target, "currentView", view)
	setPrivateTestField(target, "frameStarted", true)
	setPrivateTestField(dc, "renderer", renderer)
	setPrivateTestField(dc, "scaleFactor", scale)

	gogpuApp := gogpu.NewApp(gogpu.DefaultConfig().WithSize(w, h))
	setPrivateTestField(gogpuApp, "renderer", renderer)
	return gogpuApp, dc
}

// The canvas has the scale of the interface, not that of the display, before
// and after a frame, and follows it when it changes.
func TestRenderLoopZoom(t *testing.T) {
	const w, h = 101, 67
	gogpuApp, dc := softwareFrame(t, w, h, 1)
	uiApp := app.New(app.WithWindowProvider(gogpuApp), app.WithScale(1.5))
	box := primitives.Box(primitives.Text("a")).Width(20).Height(20)
	box.SetRepaintBoundary(true)
	uiApp.SetRoot(primitives.Box(box).Padding(5))
	rl := &renderLoop{gogpuApp: gogpuApp, uiApp: uiApp, headless: true}
	t.Cleanup(func() {
		rl.releaseBoundaryTextures()
		if rl.canvas != nil {
			_ = rl.canvas.Close()
		}
	})

	for _, zoom := range []float64{1.5, 2, 1.25, 1, 1.5} {
		uiApp.SetScale(float32(zoom))
		for frame := range 2 {
			rl.draw(dc)
			if rl.canvas == nil {
				t.Fatal("no canvas")
			}
			if got := rl.canvas.DeviceScale(); got != zoom {
				t.Fatalf("zoom %v, frame %d: the canvas has a scale of %v", zoom, frame, got)
			}
			size := uiApp.Window().WindowSize()
			cw, ch := rl.canvas.Size()
			if float32(cw) != size.Width || float32(ch) != size.Height {
				t.Errorf("zoom %v: the canvas has %d × %d units, the window %v", zoom, cw, ch, size)
			}
			if float64(cw)*zoom < w || float64(ch)*zoom < h {
				t.Errorf("zoom %v: %d × %d units do not cover %d × %d pixels", zoom, cw, ch, w, h)
			}
			for key, entry := range rl.boundaryTextures {
				// Either the root or the box in it.
				if bw, bh := scaleToPhysical(cw, ch, zoom); entry.width == bw && entry.height == bh {
					continue
				}
				if want := int(math.Round(20 * zoom)); entry.width != want || entry.height != want {
					t.Errorf("zoom %v: texture %d has %d × %d pixels, want %d", zoom, key, entry.width, entry.height, want)
				}
			}
			if len(rl.boundaryTextures) != 2 {
				t.Errorf("zoom %v: %d textures, want 2", zoom, len(rl.boundaryTextures))
			}
		}
	}
}

// dropProbe is a place for files that keeps where they were dropped.
type dropProbe struct {
	dnd.DropTarget
	at geometry.Point
}

func (*dropProbe) CanAccept(dnd.DragData) bool { return true }
func (*dropProbe) DragEnter(dnd.DragData)      {}
func (d *dropProbe) Drop(_ dnd.DragData, at geometry.Point) bool {
	d.at = at
	return true
}

// Files fall on what is drawn where they are let go.
func TestDropFilesZoom(t *testing.T) {
	for _, zoom := range []float32{1, 1.25, 1.5, 2} {
		uiApp, probe := app.New(app.WithScale(zoom)), &dropProbe{}
		uiApp.Window().DndManager().RegisterTarget(probe, geometry.NewRect(100, 50, 40, 20))
		z := float64(zoom)
		if !dropFiles(uiApp, []string{"a"}, 101*z, 51*z) || probe.at != geometry.Pt(101, 51) {
			t.Errorf("zoom %v: dropped at %v, want (101, 51)", zoom, probe.at)
		}
		for _, at := range [][2]float64{{99, 60}, {141, 60}, {120, 49}, {120, 71}} {
			if dropFiles(uiApp, []string{"a"}, at[0]*z, at[1]*z) {
				t.Errorf("zoom %v: %v is outside of the target", zoom, at)
			}
		}
	}
}

// A texture is shown pixel by pixel, whatever a unit measures.
func TestWholePixels(t *testing.T) {
	for _, scale := range []float64{1, 1.1, 1.25, 1.5, 1.875, 2, 3} {
		cc := gg.NewContext(200, 200, gg.WithDeviceScale(scale))
		for size := 1; size < 60; size++ {
			x, y := blitPosition(geometry.Pt(float32(size)/3, 7), scale)
			before := cc.GetTransform()
			called := false
			wholePixels(cc, x, y, size, size+1, func(x, y float64, w, h int) {
				called = true
				left, top := cc.TransformPoint(x, y)
				right, bottom := cc.TransformPoint(x+float64(w), y+float64(h))
				pw, ph := scaleToPhysical(size, size+1, scale)
				got := fmt.Sprintf("%.3f %.3f", (right-left)*scale, (bottom-top)*scale)
				if want := fmt.Sprintf("%d.000 %d.000", pw, ph); got != want {
					t.Fatalf("scale %v: %d units are shown on %s pixels, and the texture has %s", scale, size, got, want)
				}
				for _, at := range []float64{left * scale, top * scale} {
					if math.Abs(at-math.Round(at)) > 1e-3 {
						t.Fatalf("scale %v: shown between two pixels, at %v", scale, at)
					}
				}
			})
			if !called || cc.GetTransform() != before {
				t.Fatalf("scale %v: called %v, transform %v, was %v", scale, called, cc.GetTransform(), before)
			}
		}
		_ = cc.Close()
	}
}
