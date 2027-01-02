package primitives

import (
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Anchor is where a widget stands in a [Stack].
type Anchor uint8

// Anchors, row by row.
const (
	AnchorTopLeft Anchor = iota
	AnchorTop
	AnchorTopRight
	AnchorLeft
	AnchorCenter
	AnchorRight
	AnchorBottomLeft
	AnchorBottom
	AnchorBottomRight
)

// place returns where a child starts along one axis. side is 0 for the
// start, 1 for the center and 2 for the end.
func place(side uint8, space, size, offset float32) float32 {
	switch side {
	case 1:
		return round(max(0, space-size)/2) + offset
	case 2:
		return max(0, space-size) - offset
	}
	return offset
}

// Stack creates a container that puts its children over each other, the last
// one on top. [Sized] sets where each one stands and how large it is:
//
//	primitives.Stack(
//	    primitives.Sized(view, primitives.Fill(), primitives.Fill()),
//	    primitives.Sized(hud, primitives.Extent{}, primitives.Extent{}).
//	        Anchor(primitives.AnchorBottomRight).Offset(16, 16),
//	)
//
// The stack is as large as its largest child, or fills if a child does.
func Stack(children ...widget.Widget) *BoxWidget {
	b := Box(children...)
	b.kind = kindStack
	return b
}

// Grid creates a container that puts its children in equal columns, row by
// row, with [BoxWidget.Gap] between both. Children take the width of their
// column and the height of their row unless they have their own.
//
// Columns share the width if the parent sets it or a child fills.
// Otherwise they are as wide as the widest child.
func Grid(columns int, children ...widget.Widget) *BoxWidget {
	b := Box(children...)
	b.kind, b.columns = kindGrid, max(1, columns)
	return b
}

// AutoGrid lays out children in as many equal columns as fit the inner
// width, up to the number of visible children. A narrow parent gets one
// column. An unconstrained parent gets one row at the preferred cell width.
func AutoGrid(minCellWidth float32, children ...widget.Widget) *BoxWidget {
	b := Grid(1, children...)
	b.cellWidth, b.columns = max(1, minCellWidth), 0
	return b
}

// Columns sets the number of columns of a [Grid] or caps an [AutoGrid].
func (b *BoxWidget) Columns(n int) *BoxWidget {
	relayout(b, &b.columns, max(1, n))
	return b
}

type boxKind uint8

const (
	kindFlex boxKind = iota
	kindStack
	kindGrid
	kindDock
)

// inside returns the limits for the content of the box.
func (b *BoxWidget) inside(c geometry.Constraints) geometry.Constraints {
	c = c.Deflate(b.style.Padding)
	c.MinWidth, c.MinHeight = max(0, c.MinWidth), max(0, c.MinHeight)
	c.MaxWidth, c.MaxHeight = max(0, c.MaxWidth), max(0, c.MaxHeight)
	return c
}

func (b *BoxWidget) layoutStack(ctx widget.Context, c geometry.Constraints) geometry.Size {
	c = b.applyExplicitConstraints(c)
	inner := b.inside(c)
	children := shown(b.Children())
	b.problems = b.problems[:0]

	// Children with a size of their own decide how large the stack is, and
	// then the filling ones take that. Only if all fill is it the limit.
	size := geometry.Sz(inner.MinWidth, inner.MinHeight)
	fillX, fillY := false, false
	for _, w := range children {
		own, x, y := stacked(w, inner.Loosen())
		s, _ := widget.MeasureChild(w, ctx, own)
		if x == widget.FlexFill && !hugs(w, true) {
			fillX = true
		} else {
			size.Width = max(size.Width, s.Width)
		}
		if y == widget.FlexFill && !hugs(w, false) {
			fillY = true
		} else {
			size.Height = max(size.Height, s.Height)
		}
	}
	if fillX && inner.HasBoundedWidth() && (!b.hug || size.Width == 0) {
		size.Width = inner.MaxWidth
	}
	if fillY && inner.HasBoundedHeight() && (!b.hug || size.Height == 0) {
		size.Height = inner.MaxHeight
	}
	size = geometry.Sz(min(size.Width, inner.MaxWidth), min(size.Height, inner.MaxHeight))

	for _, w := range children {
		own, _, _ := stacked(w, geometry.Loose(size))
		s := widget.LayoutChild(w, ctx, own)
		var anchor Anchor
		var off geometry.Point
		if sized, ok := w.(*SizedWidget); ok {
			anchor, off = sized.anchor, sized.offset
		}
		at := geometry.Pt(
			b.style.Padding.Left+place(uint8(anchor)%3, size.Width, s.Width, off.X),
			b.style.Padding.Top+place(uint8(anchor)/3, size.Height, s.Height, off.Y),
		)
		setBounds(w, geometry.FromPointSize(at, s))
		if s.Width > size.Width+slack {
			b.report(w, widget.ProblemOverflow, true, s.Width, size.Width)
		}
		if s.Height > size.Height+slack {
			b.report(w, widget.ProblemOverflow, false, s.Height, size.Height)
		}
	}
	return b.finish(c, size)
}

// stacked returns the limits for a child of a stack, and how it takes space in
// both directions. What cannot shrink is not told the limit of the stack, and
// a child that asks for a part of the space gets that.
func stacked(w widget.Widget, limit geometry.Constraints) (own geometry.Constraints, x, y widget.Flex) {
	wide, high := extentOf(w, true, false), extentOf(w, false, false)
	x, y, own = wide.flex(w, true), high.flex(w, false), limit
	if x == widget.FlexRigid {
		own.MaxWidth = geometry.Infinity
	}
	if y == widget.FlexRigid {
		own.MaxHeight = geometry.Infinity
	}
	if e, ok := wide.in(limit.MaxWidth); ok {
		own.MinWidth, own.MaxWidth = e.size, e.size
	}
	if e, ok := high.in(limit.MaxHeight); ok {
		own.MinHeight, own.MaxHeight = e.size, e.size
	}
	return own, x, y
}

// finish sets the size of the box around its content.
func (b *BoxWidget) finish(c geometry.Constraints, content geometry.Size) geometry.Size {
	size := c.Constrain(content.Add(insets(b.style.Padding)))
	b.SetBounds(geometry.FromPointSize(b.Position(), size))
	return size
}

func (b *BoxWidget) layoutGrid(ctx widget.Context, c geometry.Constraints) geometry.Size {
	c = b.applyExplicitConstraints(c)
	inner := b.inside(c)
	children := shown(b.Children())
	b.problems = b.problems[:0]
	if len(children) == 0 {
		return b.finish(c, geometry.Size{})
	}
	gap := b.style.Gap
	columns, column := b.gridDimensions(ctx, children, inner)
	count := float32(columns)
	cell := func(i int, high float32) geometry.Constraints {
		l := geometry.Constraints{MaxWidth: column, MaxHeight: high}
		if b.crossAlign == CrossAxisStretch || !b.crossAlignSet {
			l.MinWidth = column
		}
		if e, ok := extentOf(children[i], true, false).in(column); ok {
			l.MinWidth, l.MaxWidth = e.size, e.size
		}
		return l
	}
	heights, used := b.gridRows(ctx, children, inner, columns, cell)

	var top float32
	for i, w := range children {
		r, col := i/columns, float32(i%columns)
		if i > 0 && i%columns == 0 {
			top += heights[r-1] + gap
		}
		l := cell(i, heights[r])
		if extentOf(w, false, false).mode == extentAuto && (b.crossAlign == CrossAxisStretch || !b.crossAlignSet) {
			l.MinHeight = heights[r]
		}
		s := widget.LayoutChild(w, ctx, l)
		var x, y float32
		switch b.crossAlign {
		case CrossAxisCenter:
			x, y = round(max(0, column-s.Width)/2), round(max(0, heights[r]-s.Height)/2)
		case CrossAxisEnd:
			x, y = max(0, column-s.Width), max(0, heights[r]-s.Height)
		}
		setBounds(w, geometry.FromPointSize(geometry.Pt(
			b.style.Padding.Left+col*(column+gap)+x, b.style.Padding.Top+top+y), s))
		if s.Width > column+slack {
			b.report(w, widget.ProblemOverflow, true, s.Width, column)
		}
		if bottom := top + s.Height; bottom > inner.MaxHeight+slack {
			b.report(w, widget.ProblemOverflow, false, bottom, inner.MaxHeight)
		}
	}
	return b.finish(c, geometry.Sz(column*count+gap*(count-1), used))
}

// Determine the column count for each pass. Measuring at a different
// width must never mutate the configured column limit.
func (b *BoxWidget) gridDimensions(ctx widget.Context, children []widget.Widget, inner geometry.Constraints) (int, float32) {
	if b.cellWidth == 0 {
		return b.columns, b.gridColumn(ctx, children, inner)
	}
	n := len(children)
	if b.columns > 0 {
		n = min(n, b.columns)
	}
	if !inner.HasBoundedWidth() {
		return n, b.cellWidth
	}
	gap := b.style.Gap
	fit := (inner.MaxWidth + gap) / max(1, b.cellWidth+gap)
	n = max(1, int(min(float32(n), fit)))
	return n, max(0, inner.MaxWidth-gap*float32(n-1)) / float32(n)
}

// gridColumn returns the width of the columns of a grid.
func (b *BoxWidget) gridColumn(ctx widget.Context, children []widget.Widget, inner geometry.Constraints) float32 {
	gap, count := b.style.Gap, float32(b.columns)
	most := geometry.Infinity
	if inner.HasBoundedWidth() {
		most = max(0, (inner.MaxWidth-gap*(count-1))/count)
	}
	column := max(0, (inner.MinWidth-gap*(count-1))/count)
	if !b.hug && flexOf(children, true, false) == widget.FlexFill && most < geometry.Infinity {
		column = most
	}
	if column < most {
		for _, w := range children {
			own := geometry.Constraints{MaxWidth: most, MaxHeight: geometry.Infinity}
			if b.hug && widget.LayoutFlexOf(content(w), true) == widget.FlexFill {
				own.MaxWidth = geometry.Infinity // or a text field takes the most
			}
			if s, _ := widget.MeasureChild(w, ctx, own); s.Width < geometry.Infinity {
				column = max(column, min(s.Width, most))
			}
		}
	}
	return column
}

// gridRows returns the heights of the rows of a grid, and what they and the
// gaps take. They are as high as their highest child, and share the height
// that is left over if a child of theirs fills.
func (b *BoxWidget) gridRows(ctx widget.Context, children []widget.Widget, inner geometry.Constraints, columns int, cell func(i int, high float32) geometry.Constraints) (heights []float32, used float32) {
	rows := (len(children)-1)/columns + 1
	heights = make([]float32, rows)
	filling := make([]bool, rows)
	for i, w := range children {
		r := i / columns
		if extentOf(w, false, false).flex(w, false) == widget.FlexFill && inner.HasBoundedHeight() {
			filling[r] = true
			continue
		}
		s, _ := widget.MeasureChild(w, ctx, cell(i, geometry.Infinity))
		heights[r] = max(heights[r], s.Height)
	}
	var fills float32
	for r, h := range heights {
		if used += h; filling[r] {
			fills++
		}
	}
	used += b.style.Gap * float32(rows-1)
	if rest := inner.MaxHeight - used; fills > 0 && rest > 0 && !b.hug {
		for r := range heights {
			if filling[r] {
				heights[r] += rest / fills
			}
		}
		used = inner.MaxHeight
	}
	return heights, used
}
