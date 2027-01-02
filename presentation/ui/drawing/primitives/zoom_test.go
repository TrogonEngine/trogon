package primitives_test

import (
	"math"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func TestZoom(t *testing.T) {
	zoom, clicks := state.NewSignal(primitives.Zoom{Scale: 1, Opacity: 1}), 0
	red := primitives.Sized(primitives.Box().Background(widget.RGBA(1, 0, 0, 1)), primitives.Fixed(40), primitives.Fixed(20))
	push := primitives.Sized(button.New(button.Text("x"), button.OnClick(func() { clicks++ })), primitives.Fixed(40), primitives.Fixed(40))
	z := primitives.Zoomed(primitives.VBox(red, push)).Signal(zoom)
	win := offscreen.NewWindow(primitives.Stack(primitives.Sized(z, primitives.Hug(), primitives.Hug()).Offset(50, 30)))
	defer win.Close()
	win.Resize(300, 300, 2)
	img, _ := win.Draw()
	if z.Size() != geometry.Sz(40, 60) || img.RGBAAt(2*89, 2*49).R != 255 {
		t.Fatalf("as it is: %v, %v", z.Size(), img.RGBAAt(2*89, 2*49))
	}

	zoom.Set(primitives.Zoom{Scale: 1.5, Opacity: .5})
	img, _ = win.Draw()
	if z.Size() != geometry.Sz(60, 90) {
		t.Errorf("larger it is %v", z.Size())
	}
	for _, p := range []struct {
		x, y int // in pixels
		in   bool
	}{{101, 61, true}, {218, 118, true}, {222, 80, false}, {97, 80, false}, {150, 57, false}} {
		c := img.RGBAAt(p.x, p.y)
		if p.in && (c.R < 126 || c.R > 129 || c.A != c.R) || !p.in && c.A != 0 {
			t.Errorf("at %d, %d it is %v", p.x, p.y, c)
		}
	}
	if o := push.ScreenBounds(); o.Min != geometry.Pt(50, 50) { // unscaled below the top
		t.Errorf("the button thinks it is at %v", o)
	}

	// A click on the lower right of the button, outside of where it was.
	at := geometry.Pt(50+55, 30+85)
	for _, kind := range []event.MouseEventType{event.MousePress, event.MouseRelease} {
		win.HandleEvent(event.NewMouseEvent(kind, event.ButtonLeft, event.ButtonStateLeft, at, at, event.ModNone))
	}
	if clicks != 1 {
		t.Errorf("%d clicks", clicks)
	}

	zoom.Set(primitives.Zoom{Scale: float32(math.NaN()), Opacity: float32(math.NaN())})
	win.Draw()
	if z.Zoom() != (primitives.Zoom{Scale: 1, Opacity: 1}) || z.Size() != geometry.Sz(40, 60) {
		t.Errorf("a wrong zoom is %v, %v", z.Zoom(), z.Size())
	}
	zoom.Set(primitives.Zoom{Scale: 2})
	if img, _ = win.Draw(); img.RGBAAt(110, 70).A != 0 {
		t.Error("what has no opacity shows")
	}
}

// A filling child takes the space there is, at any scale.
func TestZoomFills(t *testing.T) {
	z := primitives.Zoomed(primitives.Sized(primitives.Box(), primitives.Fill(), primitives.Fixed(10))).Set(primitives.Zoom{Scale: 2, Opacity: 1})
	if s := z.Layout(widget.NewContext(), geometry.Loose(geometry.Sz(300, 100))); s != geometry.Sz(300, 20) {
		t.Errorf("it is %v", s)
	}
}
