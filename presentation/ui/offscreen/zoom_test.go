package offscreen_test

import (
	"image"
	"testing"

	"github.com/gogpu/gpucontext"
	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// largeText is a system whose person wants text of double size.
type largeText struct {
	gpucontext.NullPlatformProvider
}

func (largeText) FontScale() float32 { return 2 }

// The scale makes the interface larger and leaves the picture as it is, and
// the interface covers the picture to the last pixel.
func TestWindow_Scale(t *testing.T) {
	blue := widget.RGBA8(0, 0, 255, 255)
	w := offscreen.NewWindow(primitives.VBox(primitives.Expanded(primitives.Box().Background(blue))).
		CrossAlign(primitives.CrossAxisStretch))
	defer w.Close()
	for _, display := range []float64{1, 1.5, 2} {
		w.Resize(102, 68, display)
		want := image.Rect(0, 0, int(102*display), int(68*display))
		for _, zoom := range []float32{1, 1.1, 1.25, 1.5, 2, .75} {
			w.SetScale(zoom)
			img, _ := w.Draw()
			if img.Rect != want {
				t.Fatalf("display %v, zoom %v: the picture is %v, want %v", display, zoom, img.Rect, want)
			}
			for _, p := range []image.Point{{}, {want.Max.X - 1, 0}, {0, want.Max.Y - 1}, want.Max.Sub(image.Pt(1, 1))} {
				if c := img.RGBAAt(p.X, p.Y); c.B < 235 || c.A < 235 {
					t.Errorf("display %v, zoom %v: pixel %v is %v, want blue", display, zoom, p, c)
				}
			}
		}
	}
	// 151.5 pixels: the window reaches into the last one.
	w.SetScale(1)
	w.Resize(101, 67, 1.5)
	if img, _ := w.Draw(); img.Rect.Max != image.Pt(152, 101) || img.RGBAAt(151, 0).B < 100 {
		t.Errorf("the last pixel of %v is %v, want half of it blue", img.Rect, img.RGBAAt(151, 0))
	}
}

// The scale that a window in memory gets has the text size of the system in it
// already, so that it counts only if the program says so.
func TestWindow_SystemTextSize(t *testing.T) {
	for _, follow := range []bool{false, true} {
		options := []app.Option{app.WithPlatformProvider(largeText{})}
		want := float32(1)
		if follow {
			options, want = append(options, app.WithSystemTextSize(true)), 2
		}
		w := offscreen.NewWindow(primitives.Box(), options...)
		w.Draw()
		if got := w.Zoom(); got != want {
			t.Errorf("follow %v: zoom %v, want %v", follow, got, want)
		}
		if got := w.Window().WindowSize().Width; got != 800/want {
			t.Errorf("follow %v: %v units, want %v", follow, got, 800/want)
		}
		w.Close()
	}
}

// The host divides positions by the zoom, and they hit what the picture shows.
func TestWindow_ScaleInput(t *testing.T) {
	clicks := 0
	b := button.New(button.Text("Go"), button.OnClick(func() { clicks++ }))
	w := offscreen.NewWindow(primitives.VBox(b).Padding(40))
	defer w.Close()
	w.Resize(400, 300, 1)
	w.SetScale(1.5)
	img, _ := w.Draw()
	at := inkBounds(img)
	if p := at.Min; p.X < 59 || p.X > 61 || p.Y < 59 || p.Y > 61 {
		t.Fatalf("the button begins at %v, want (60, 60)", p)
	}
	p := geometry.Pt(float32(at.Max.X-5), float32(at.Max.Y-5)).Scale(1 / w.Zoom())
	w.HandleEvent(event.NewMouseEvent(event.MousePress, event.ButtonLeft, event.ButtonStateLeft, p, p, 0))
	w.HandleEvent(event.NewMouseEvent(event.MouseRelease, event.ButtonLeft, 0, p, p, 0))
	if clicks != 1 {
		t.Errorf("%d clicks, want 1", clicks)
	}
}
