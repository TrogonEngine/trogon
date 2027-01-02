package primitives_test

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func block(w, h float32) *primitives.BoxWidget { return primitives.Box().Width(w).Height(h) }

// rects lays a box out and returns the bounds of it and of its children.
func rects(b *primitives.BoxWidget, c geometry.Constraints) string {
	b.Layout(widget.NewContext(), c)
	show := func(r geometry.Rect) string {
		return fmt.Sprintf("%g,%g %g×%g", r.Min.X, r.Min.Y, r.Width(), r.Height())
	}
	out := show(b.Bounds())
	for _, child := range b.Children() {
		out += " | " + show(child.(interface{ Bounds() geometry.Rect }).Bounds())
	}
	return out
}

func TestFlexLayout(t *testing.T) {
	p := struct {
		H, V func(...widget.Widget) *primitives.BoxWidget
	}{primitives.HBox, primitives.VBox}
	loose := geometry.BoxConstraints(0, 300, 0, 200)
	tight := geometry.BoxConstraints(300, 300, 200, 200)
	endless := geometry.BoxConstraints(0, geometry.Infinity, 0, geometry.Infinity)
	three := func() []widget.Widget { return []widget.Widget{block(20, 10), block(40, 30), block(30, 20)} }
	for _, tc := range []struct {
		name string
		box  *primitives.BoxWidget
		in   geometry.Constraints
		want string
	}{
		{"a row hugs", p.H(three()...).Gap(5).Padding(10), loose, "0,0 120×50 | 10,10 20×10 | 35,10 40×30 | 80,10 30×20"},
		{"start", p.H(three()...), geometry.BoxConstraints(150, 150, 0, 200), "0,0 150×30 | 0,0 20×10 | 20,0 40×30 | 60,0 30×20"},
		{"center", p.H(three()...).MainAlign(primitives.MainAxisCenter), geometry.BoxConstraints(150, 150, 0, 200), "0,0 150×30 | 30,0 20×10 | 50,0 40×30 | 90,0 30×20"},
		{"end", p.H(three()...).MainAlign(primitives.MainAxisEnd), geometry.BoxConstraints(150, 150, 0, 200), "0,0 150×30 | 60,0 20×10 | 80,0 40×30 | 120,0 30×20"},
		{"between", p.H(three()...).MainAlign(primitives.MainAxisSpaceBetween), geometry.BoxConstraints(150, 150, 0, 200), "0,0 150×30 | 0,0 20×10 | 50,0 40×30 | 120,0 30×20"},
		{"around", p.H(three()...).MainAlign(primitives.MainAxisSpaceAround), geometry.BoxConstraints(150, 150, 0, 200), "0,0 150×30 | 10,0 20×10 | 50,0 40×30 | 110,0 30×20"},
		{"evenly", p.H(three()...).MainAlign(primitives.MainAxisSpaceEvenly), geometry.BoxConstraints(150, 150, 0, 200), "0,0 150×30 | 15,0 20×10 | 50,0 40×30 | 105,0 30×20"},
		{"one child between", p.V(block(10, 10)).MainAlign(primitives.MainAxisSpaceBetween), tight, "0,0 300×200 | 0,0 10×10"},
		{"a row centers across", p.H(three()...).CrossAlign(primitives.CrossAxisCenter), loose, "0,0 90×30 | 0,10 20×10 | 20,0 40×30 | 60,5 30×20"},
		{"a row ends across", p.H(three()...).CrossAlign(primitives.CrossAxisEnd), loose, "0,0 90×30 | 0,20 20×10 | 20,0 40×30 | 60,10 30×20"},
		{"stretch to the widest", p.V(block(80, 10), p.H(block(10, 10))).CrossAlign(primitives.CrossAxisStretch).Padding(5), loose, "0,0 90×30 | 5,5 80×10 | 5,15 80×10"},
		{"weights", p.H(block(60, 10), primitives.Expanded(block(0, 10)), primitives.Expanded(block(0, 10)).Flex(2)).Gap(15), loose, "0,0 300×10 | 0,0 60×10 | 75,0 70×10 | 160,0 140×10"},
		{"a column with weights centers", p.V(block(60, 50), primitives.Expanded(block(20, 0))).CrossAlign(primitives.CrossAxisCenter), tight, "0,0 300×200 | 120,0 60×50 | 140,50 20×150"},
		{"spacer", p.H(block(20, 10), primitives.Spacer(), block(30, 10)), loose, "0,0 300×10 | 0,0 20×10 | 20,0 250×0 | 270,0 30×10"},
		{"nothing to fill without a limit", p.V(block(20, 10), primitives.Expanded(block(30, 40))), endless, "0,0 30×50 | 0,0 20×10 | 0,10 30×40"},
		{"wrap", p.H(three()...).Wrap(true).Gap(5), geometry.BoxConstraints(0, 70, 0, 200), "0,0 65×55 | 0,0 20×10 | 25,0 40×30 | 0,35 30×20"},
		{"wrap aligned", p.H(three()...).Wrap(true).Gap(5).MainAlign(primitives.MainAxisEnd).CrossAlign(primitives.CrossAxisCenter), geometry.BoxConstraints(70, 70, 0, 200), "0,0 70×55 | 5,10 20×10 | 30,0 40×30 | 40,35 30×20"},
		{"wrap has room", p.H(three()...).Wrap(true), endless, "0,0 90×30 | 0,0 20×10 | 20,0 40×30 | 60,0 30×20"},
		{"empty", p.H().Gap(9).Padding(4).MainAlign(primitives.MainAxisSpaceEvenly), loose, "0,0 8×8"},
	} {
		if got := rects(tc.box, tc.in); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, got, tc.want)
		}
	}
}

// Whatever the settings, a box respects its constraints, and children that
// fit neither leave it nor overlap.
func TestFlexKeepsChildrenInside(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	for n := range 3000 {
		var children []widget.Widget
		for range rnd.IntN(5) {
			b := block(float32(1+rnd.IntN(30)), float32(1+rnd.IntN(30)))
			if rnd.IntN(4) == 0 {
				children = append(children, primitives.Expanded(b).Flex(float32(1+rnd.IntN(3))))
			} else {
				children = append(children, b)
			}
		}
		b := primitives.Box(children...).Padding(float32(rnd.IntN(8))).Gap(float32(rnd.IntN(6))).
			MainAlign(primitives.MainAxisAlignment(rnd.IntN(6))).CrossAlign(primitives.CrossAxisAlignment(rnd.IntN(4))).Wrap(rnd.IntN(3) == 0)
		if rnd.IntN(2) == 0 {
			b.SetDirection(primitives.DirectionHorizontal)
		}
		c := geometry.BoxConstraints(0, 400, 0, 400)
		if rnd.IntN(2) == 0 {
			c.MinWidth, c.MinHeight = 250, 250
		}
		size := b.Layout(widget.NewContext(), c)
		if c.Constrain(size) != size {
			t.Fatalf("case %d: %v outside %v", n, size, c)
		}
		inner := geometry.FromPointSize(geometry.Pt(b.Style().Padding.Left, b.Style().Padding.Top), size.Sub(geometry.Sz(b.Style().Padding.Horizontal(), b.Style().Padding.Vertical()))).Expand(.01)
		seen := make([]geometry.Rect, 0, len(children))
		for _, child := range children {
			r := child.(interface{ Bounds() geometry.Rect }).Bounds()
			if r.Min.X < inner.Min.X || r.Min.Y < inner.Min.Y || r.Max.X > inner.Max.X || r.Max.Y > inner.Max.Y {
				t.Fatalf("case %d: child %v leaves %v", n, r, inner)
			}
			for _, o := range seen {
				if r.Min.X < o.Max.X-.01 && o.Min.X < r.Max.X-.01 && r.Min.Y < o.Max.Y-.01 && o.Min.Y < r.Max.Y-.01 {
					t.Fatalf("case %d: %v overlaps %v", n, r, o)
				}
			}
			seen = append(seen, r)
		}
	}
}
