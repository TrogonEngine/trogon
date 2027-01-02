package primitives

import (
	"math"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func cell(w, h float32) *SizedWidget { return Sized(Box(), Fixed(w), Fixed(h)) }

func lay(w widget.Widget, width, height float32) geometry.Size {
	return widget.LayoutChild(w, widget.NewContext(), geometry.Loose(geometry.Sz(width, height)))
}

func TestDockColumns(t *testing.T) {
	a, b := cell(40, 10).Anchor(AnchorBottomRight), cell(20, 30).Anchor(AnchorBottomRight)
	top1, top2 := cell(50, 10).Anchor(AnchorTop), cell(30, 10).Anchor(AnchorTop)
	mid1, mid2 := cell(10, 20).Anchor(AnchorLeft), cell(10, 30).Anchor(AnchorLeft)
	free := cell(10, 10).Anchor(AnchorBottomRight).Offset(5, 100)
	hidden := cell(10, 10).Anchor(AnchorTop).Show(false)
	d := Dock(a, hidden, top1, free, b, top2, mid1, mid2).Gap(4).Padding(10)
	if size := lay(d, 320, 220); size != geometry.Sz(320, 220) {
		t.Fatalf("the dock is %v", size)
	}
	for name, c := range map[string]struct {
		w    *SizedWidget
		x, y float32
	}{
		"first at the bottom": {a, 270, 200}, "second is above": {b, 290, 166}, // 210-10-4-30
		"first at the top": {top1, 135, 10}, "second is below": {top2, 145, 24},
		"centered column": {mid1, 10, 83}, "its second": {mid2, 10, 107}, // 54 of 200
		"with an offset": {free, 295, 100},
	} {
		if at := c.w.Position(); at != geometry.Pt(c.x, c.y) {
			t.Errorf("%s: at %v, want %v, %v", name, at, c.x, c.y)
		}
	}
	if len(d.LayoutProblems()) != 0 {
		t.Errorf("problems %v", d.LayoutProblems())
	}
	lay(d, 320, 50)
	if len(d.LayoutProblems()) == 0 {
		t.Error("a column that does not fit is no problem")
	}
}

// Children of a circle never touch, and stand where their angle says.
func TestCircle(t *testing.T) {
	for n := 1; n <= 14; n++ {
		for _, sweep := range []float32{0, 360, -360, 90, 200, -120} {
			kids := make([]widget.Widget, n)
			for i := range kids {
				kids[i] = cell(float32(20+7*(i%3)), float32(30-5*(i%2)))
			}
			c := Box(kids...).SetDirection(DirectionCircle).Arc(0, 30, sweep).Gap(6)
			size := lay(c, 4000, 4000)
			for i, a := range kids {
				r := a.(*SizedWidget).Bounds()
				if r.Min.X < -1 || r.Min.Y < -1 || r.Max.X > size.Width+1 || r.Max.Y > size.Height+1 {
					t.Fatalf("%d over %v: %v is outside %v", n, sweep, r, size)
				}
				for _, b := range kids[:i] {
					// Positions are rounded, which may take a point of the gap.
					if r.Expand(2.4).Intersects(b.(*SizedWidget).Bounds().Expand(2.4)) {
						t.Fatalf("%d over %v: %v touches %v", n, sweep, r, b.(*SizedWidget).Bounds())
					}
				}
			}
		}
	}

	four := []widget.Widget{cell(10, 10), cell(10, 10), cell(10, 10), cell(10, 10)}
	c := Box(four...).SetDirection(DirectionCircle).Arc(50, 0, 0)
	if size := lay(c, 500, 500); size != geometry.Sz(110, 110) {
		t.Errorf("the circle is %v", size)
	}
	for i, want := range []geometry.Point{{X: 50, Y: 0}, {X: 100, Y: 50}, {X: 50, Y: 100}, {X: 0, Y: 50}} {
		if at := four[i].(*SizedWidget).Position(); at.Distance(want) > .5 {
			t.Errorf("%d is at %v, want %v", i, at, want)
		}
	}
	lay(c, 60, 60)
	if len(c.LayoutProblems()) == 0 {
		t.Error("a circle that does not fit is no problem")
	}
	if size := lay(Box().SetDirection(DirectionCircle), 60, 60); size != (geometry.Size{}) || math.IsNaN(float64(size.Width)) {
		t.Errorf("an empty circle is %v", size)
	}
	if DirectionCircle.String() != "Circle" {
		t.Error(DirectionCircle)
	}
}

func TestPlaceSignal(t *testing.T) {
	place := state.NewSignal(Place{Anchor: AnchorTopRight})
	a := cell(10, 10).PlaceSignal(place)
	ctx := widget.NewContext()
	ctx.SetScheduler(state.NewScheduler(func([]widget.Widget) {}))
	d := Dock(a)
	widget.MountTree(d, ctx)
	lay(d, 100, 100)
	if a.Position() != geometry.Pt(90, 0) {
		t.Errorf("at %v", a.Position())
	}
	place.Set(Place{AnchorBottom, geometry.Pt(3, 20)})
	lay(d, 100, 100)
	if a.Position() != geometry.Pt(48, 70) {
		t.Errorf("after a change at %v", a.Position())
	}
	widget.UnmountTree(d)
	place.Set(Place{})
	lay(d, 100, 100)
	if a.Position() != geometry.Pt(48, 70) {
		t.Error("it follows after it was removed")
	}
}
