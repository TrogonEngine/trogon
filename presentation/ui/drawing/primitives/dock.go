package primitives

import (
	"math"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Dock creates a container for the parts of a HUD. It takes all the space
// there is, and [Sized] sets where each child stands, as in a [Stack]. But
// children at the same anchor do not cover each other: they stand in a
// column, [BoxWidget.Gap] apart, with the first one next to the edge. A child
// with an offset has a place of its own and leaves the column.
func Dock(children ...widget.Widget) *BoxWidget {
	b := Box(children...)
	b.kind = kindDock
	return b
}

func (b *BoxWidget) layoutDock(ctx widget.Context, c geometry.Constraints) geometry.Size {
	c = b.applyExplicitConstraints(c)
	inner := b.inside(c)
	children := shown(b.Children())
	b.problems = b.problems[:0]

	sizes := make([]geometry.Size, len(children))
	places := make([]Place, len(children))
	var columns [AnchorBottomRight + 1]float32 // their heights
	size := geometry.Sz(inner.MinWidth, inner.MinHeight)
	for i, w := range children {
		own, _, _ := stacked(w, inner.Loosen())
		sizes[i] = widget.LayoutChild(w, ctx, own)
		if s, ok := w.(*SizedWidget); ok {
			places[i] = Place{s.anchor, s.offset}
		}
		p := &places[i]
		if p.Offset == (geometry.Point{}) {
			at := &columns[p.Anchor]
			if *at > 0 && sizes[i].Height > 0 {
				*at += b.style.Gap
			}
			p.Offset.Y = *at
			*at += sizes[i].Height
		} else {
			size.Height = max(size.Height, sizes[i].Height)
		}
		size.Width = max(size.Width, sizes[i].Width)
	}
	for _, high := range columns {
		size.Height = max(size.Height, high)
	}
	if inner.HasBoundedWidth() {
		size.Width = inner.MaxWidth
	}
	if inner.HasBoundedHeight() {
		size.Height = inner.MaxHeight
	}

	for i, w := range children {
		p, s := places[i], sizes[i]
		side, row := uint8(p.Anchor)%3, uint8(p.Anchor)/3
		at := geometry.Pt(place(side, size.Width, s.Width, p.Offset.X), place(row, size.Height, s.Height, p.Offset.Y))
		if sized, ok := w.(*SizedWidget); row == 1 && (!ok || sized.offset == (geometry.Point{})) {
			at.Y = place(1, size.Height, columns[p.Anchor], p.Offset.Y) // the column is in the center
		}
		setBounds(w, geometry.FromPointSize(at.Add(geometry.Pt(b.style.Padding.Left, b.style.Padding.Top)), s))
		if s.Width > size.Width+slack {
			b.report(w, widget.ProblemOverflow, true, s.Width, size.Width)
		}
		if need := max(s.Height, columns[p.Anchor]); need > size.Height+slack {
			b.report(w, widget.ProblemOverflow, false, need, size.Height)
		}
	}
	return b.finish(c, size)
}

// arc is where the children of a circle stand. A sweep of 0 is all around.
type arc struct{ radius, start, sweep float32 }

// Arc sets how a box with [DirectionCircle] places its children. The centers
// of the first and the last one are start and start+sweep degrees clockwise
// from the top, and a sweep of 0 or 360 goes all around. They are at least
// radius from the center of the circle, and as much further as they need
// not to touch, [BoxWidget.Gap] apart.
//
//	primitives.Box(items...).SetDirection(primitives.DirectionCircle).Arc(120, 0, 360)
func (b *BoxWidget) Arc(radius, start, sweep float32) *BoxWidget {
	relayout(b, &b.arc, arc{radius, start, sweep})
	return b
}

func (b *BoxWidget) layoutCircle(ctx widget.Context, c geometry.Constraints) geometry.Size {
	c = b.applyExplicitConstraints(c)
	inner := b.inside(c)
	children := shown(b.Children())
	b.problems = b.problems[:0]

	sizes := make([]geometry.Size, len(children))
	for i, w := range children {
		sizes[i] = widget.LayoutChild(w, ctx, inner.Loosen())
	}
	around := b.arc.sweep == 0 || math.Abs(float64(b.arc.sweep)) >= 360
	directions := b.arc.directions(len(children), around)
	radius := max(b.arc.radius, spread(directions, sizes, b.style.Gap))

	// The box around them. A whole circle has its center in the middle.
	var low, high geometry.Point
	for i, d := range directions {
		at, half := d.Scale(radius), geometry.Pt(sizes[i].Width/2, sizes[i].Height/2)
		from, to := at.Sub(half), at.Add(half)
		if i == 0 {
			low, high = from, to
		}
		low = geometry.Pt(min(low.X, from.X), min(low.Y, from.Y))
		high = geometry.Pt(max(high.X, to.X), max(high.Y, to.Y))
	}
	if around {
		high = geometry.Pt(max(-low.X, high.X), max(-low.Y, high.Y))
		low = geometry.Pt(-high.X, -high.Y)
	}
	size := geometry.Sz(high.X-low.X, high.Y-low.Y)

	// In a larger box the circle is in the middle.
	out := b.finish(c, size)
	spare := geometry.Pt(
		max(0, out.Width-b.style.Padding.Left-b.style.Padding.Right-size.Width)/2+b.style.Padding.Left,
		max(0, out.Height-b.style.Padding.Top-b.style.Padding.Bottom-size.Height)/2+b.style.Padding.Top)
	for i, w := range children {
		at := directions[i].Scale(radius).Sub(low).Add(spare)
		setBounds(w, geometry.FromPointSize(geometry.Pt(round(at.X-sizes[i].Width/2), round(at.Y-sizes[i].Height/2)), sizes[i]))
		if size.Width > inner.MaxWidth+slack {
			b.report(w, widget.ProblemOverflow, true, size.Width, inner.MaxWidth)
		}
		if size.Height > inner.MaxHeight+slack {
			b.report(w, widget.ProblemOverflow, false, size.Height, inner.MaxHeight)
		}
	}
	return out
}

// directions returns where children stand, seen from the center.
func (a arc) directions(n int, around bool) []geometry.Point {
	all := make([]geometry.Point, n)
	step := float64(a.sweep) / float64(max(1, n-1))
	if around {
		step = math.Copysign(360, float64(a.sweep)) / float64(max(1, n))
	}
	for i := range all {
		sin, cos := math.Sincos((float64(a.start) + float64(i)*step) * math.Pi / 180)
		all[i] = geometry.Pt(float32(sin), float32(-cos))
	}
	return all
}

// spread returns the least radius at which no two boxes are closer than gap.
// Two are apart as soon as they are so in one direction.
func spread(directions []geometry.Point, sizes []geometry.Size, gap float32) float32 {
	var radius float32
	for i, a := range directions {
		for j, b := range directions[:i] {
			apart := geometry.Infinity
			d := a.Sub(b)
			if x := float32(math.Abs(float64(d.X))); x > 1e-4 {
				apart = (sizes[i].Width/2 + sizes[j].Width/2 + gap) / x
			}
			if y := float32(math.Abs(float64(d.Y))); y > 1e-4 {
				apart = min(apart, (sizes[i].Height/2+sizes[j].Height/2+gap)/y)
			}
			if apart < geometry.Infinity {
				radius = max(radius, apart)
			}
		}
	}
	return radius
}
