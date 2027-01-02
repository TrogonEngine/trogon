package crosshair_test

import (
	"image"
	"math"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/core/crosshair"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func TestShapes(t *testing.T) {
	shape, spread, color := state.NewSignal(crosshair.Cross), state.NewSignal(0.0), state.NewSignal(widget.RGBA(0, 1, 0, 1))
	c := crosshair.New(crosshair.ShapeSignal(shape), crosshair.SpreadSignal(spread), crosshair.ColorSignal(color),
		crosshair.Length(8), crosshair.Gap(6), crosshair.Thickness(2), crosshair.Outline(1))
	win := offscreen.NewWindow(primitives.Stack(primitives.Sized(c, primitives.Hug(), primitives.Hug()).Anchor(primitives.AnchorCenter)))
	defer win.Close()
	win.Resize(100, 100, 1)
	// at reports whether the color is at a distance from the center.
	at := func(img *image.RGBA, x, y int) bool { p := img.RGBAAt(50+x, 50+y); return p.G > 200 && p.A > 200 }

	for s, want := range map[crosshair.Shape][4]bool{ // up, right, center, diagonal of the circle
		crosshair.Cross: {true, true, false, false}, crosshair.CrossDot: {true, true, true, false}, crosshair.Dot: {false, false, true, false},
		crosshair.Circle: {false, false, false, true}, crosshair.CircleDot: {false, false, true, true}, crosshair.Tee: {false, true, false, false},
	} {
		shape.Set(s)
		img, _ := win.Draw()
		if got := [4]bool{at(img, 0, -10), at(img, 10, 0), at(img, 0, 0), at(img, 4, 4) || at(img, 5, 5)}; got != want {
			t.Errorf("%v shows %v, want %v", s, got, want)
		}
		// It is the same from the left and the right, to the pixel.
		for y := range 100 {
			for x := range 50 {
				if a, b := img.RGBAAt(x, y), img.RGBAAt(99-x, y); max(a.A, b.A)-min(a.A, b.A) > 4 {
					t.Fatalf("%v is uneven at %d, %d: %v, %v", s, x, y, a, b)
				}
			}
		}
	}

	shape.Set(crosshair.Cross)
	spread.Set(12)
	img, _ := win.Draw()
	if at(img, 10, 0) || !at(img, 22, 0) {
		t.Error("it does not open")
	}
	if img.RGBAAt(50+17, 50).A == 0 || img.RGBAAt(50+17, 50).G > 20 {
		t.Errorf("the edge is %v", img.RGBAAt(50+17, 50))
	}
	size := c.Size()
	spread.Set(math.NaN())
	color.Set(widget.RGBA(1, 0, 0, 1))
	if img, _ = win.Draw(); img.RGBAAt(60, 50).R < 200 || c.Size() == size {
		t.Error("it does not follow the color, or a wrong spread")
	}
	spread.Set(math.Inf(1))
	win.Draw()
	if s := c.Size().Width; s > 1100 {
		t.Errorf("it is %v wide", s)
	}
	if crosshair.CircleDot.String() != "circleDot" || crosshair.Shape(99).String() != "unknown" {
		t.Error("names")
	}
}
