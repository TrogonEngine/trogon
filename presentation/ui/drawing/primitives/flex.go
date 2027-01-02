package primitives

import (
	"math"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// MainAxisAlignment controls how a box shares out space left over in its
// layout direction: vertically for VBox, horizontally for HBox. There is
// space left only when the box is larger than its children, because of its
// parent, [BoxWidget.Width] or [BoxWidget.Height], and no child fills it.
//
// Flutter equivalent: MainAxisAlignment in Column/Row.
type MainAxisAlignment int

const (
	// MainAxisStart packs children at the start (default).
	MainAxisStart MainAxisAlignment = iota
	// MainAxisCenter packs children in the middle.
	MainAxisCenter
	// MainAxisEnd packs children at the end.
	MainAxisEnd
	// MainAxisSpaceBetween puts the space between children.
	MainAxisSpaceBetween
	// MainAxisSpaceAround puts equal space around every child, so that the
	// ends get half as much as the gaps.
	MainAxisSpaceAround
	// MainAxisSpaceEvenly makes the ends and the gaps equal.
	MainAxisSpaceEvenly
)

// place returns where the first of n children starts and what is added to
// each gap when free space is left. Overflowing children start at the start.
func (a MainAxisAlignment) place(free float32, n int) (start, extra float32) {
	if free <= 0 || n == 0 {
		return 0, 0
	}
	count := float32(n)
	switch a {
	case MainAxisCenter:
		return round(free / 2), 0
	case MainAxisEnd:
		return free, 0
	case MainAxisSpaceBetween:
		if n > 1 {
			return 0, free / (count - 1)
		}
	case MainAxisSpaceAround:
		return free / count / 2, free / count
	case MainAxisSpaceEvenly:
		return free / (count + 1), free / (count + 1)
	}
	return 0, 0
}

// round keeps centered content on whole pixels, where text is sharp.
func round(v float32) float32 { return float32(math.Round(float64(v))) }

// axis turns sizes and constraints so that one layout serves both
// directions. Main is the layout direction and cross is the other.
type axis bool

const (
	vertical   axis = false
	horizontal axis = true
)

func (a axis) split(s geometry.Size) (main, cross float32) {
	if a == horizontal {
		return s.Width, s.Height
	}
	return s.Height, s.Width
}

func (a axis) size(main, cross float32) geometry.Size {
	if a == horizontal {
		return geometry.Sz(main, cross)
	}
	return geometry.Sz(cross, main)
}

// limits are constraints along the main and cross axes.
type limits struct{ minMain, maxMain, minCross, maxCross float32 }

func (a axis) limits(c geometry.Constraints) limits {
	if a == horizontal {
		return limits{c.MinWidth, c.MaxWidth, c.MinHeight, c.MaxHeight}
	}
	return limits{c.MinHeight, c.MaxHeight, c.MinWidth, c.MaxWidth}
}

func (a axis) constraints(l limits) geometry.Constraints {
	if a == horizontal {
		return geometry.Constraints{MinWidth: l.minMain, MaxWidth: l.maxMain, MinHeight: l.minCross, MaxHeight: l.maxCross}
	}
	return geometry.Constraints{MinWidth: l.minCross, MaxWidth: l.maxCross, MinHeight: l.minMain, MaxHeight: l.maxMain}
}

// flexItem is a child during a layout pass.
type flexItem struct {
	w       widget.Widget
	ext     Extent // along the main axis
	flex    widget.Flex
	stretch bool   // takes the cross size of the box
	fills   bool   // follows the cross size of the box
	hugs    bool   // fills, but also has a cross size of its own
	part    bool   // ext is a part of the box
	cut     Extent // across, if that is a part of the box

	c           geometry.Constraints // what it was last measured for
	laidOut     bool                 // its layout is the one for c
	main, cross float32
}

// init sets what is known about a child before it is measured. stretch is
// whether the box gives children its cross size, and maxMain its main one.
func (it *flexItem) init(w widget.Widget, a axis, stretch bool, maxMain float32) {
	it.w = w
	it.ext, it.part = extentOf(w, bool(a), true).in(maxMain)
	if it.flex = it.ext.flex(w, bool(a)); it.part {
		it.flex = widget.FlexShrink
	}
	it.cut = extentOf(w, !bool(a), false)
	it.hugs = it.cut.mode == extentAuto && hugs(w, !bool(a))
	it.stretch = it.cut.mode == extentFill || stretch && it.cut.mode == extentAuto || it.hugs
}

// fill sets whether a child follows the cross size of a box that has none yet.
func (it *flexItem) fill(a axis, hug bool) {
	it.fills = extentOf(it.w, !bool(a), false).flex(it.w, !bool(a)) == widget.FlexFill
	it.stretch = it.stretch || it.fills && hug
}

// flex is one layout pass over the children of a box. The rules:
//
//  1. Children with a size of their own are measured first, and the filling
//     ones share what is left, by weight and within their limits.
//  2. If that is too little, filling children go down to their minimum, and
//     then the shrinking ones, such as text, give way in proportion to their
//     size. Fixed sizes and controls keep theirs. What still does not fit
//     overflows, and is reported.
//  3. The order of the children only decides where they stand.
type flex struct { // the context is passed on its own, so that items can stay on the stack
	axis
	items []flexItem
	in    limits // the space inside the padding
	gap   float32
	hug   bool
}

// maxStackItems is how many children a box lays out without allocating.
const maxStackItems = 12

// layoutFlex lays the children out along one axis.
func (b *BoxWidget) layoutFlex(ctx widget.Context, constraints geometry.Constraints, a axis) geometry.Size {
	constraints = b.applyExplicitConstraints(constraints)
	pad := b.style.Padding

	// Snapshot the child list once per pass. A child removed from inside its
	// own Layout must not shift the slice under us (GTK save-next / Flutter
	// toList equivalent).
	children := shown(b.Children())
	var buf [maxStackItems]flexItem
	f := flex{axis: a, items: buf[:0], in: a.limits(b.inside(constraints)), gap: b.style.Gap, hug: b.hug}
	if len(children) > len(buf) {
		f.items = make([]flexItem, 0, len(children))
	}
	// A row gives its children the height its own parent sets, unless told
	// otherwise. A column leaves their width to them.
	stretch := b.crossAlign == CrossAxisStretch || a == horizontal && !b.crossAlignSet
	full := f.in.minCross >= f.in.maxCross // the parent has set the cross size
	for i, w := range children {
		f.items = f.items[:i+1]
		f.items[i].init(w, a, stretch, f.in.maxMain)
		if !full {
			f.items[i].fill(a, b.hug)
		}
	}

	b.problems = b.problems[:0]
	if b.wrap {
		return b.layoutLines(ctx, &f, constraints)
	}

	explicit := b.crossAlign == CrossAxisStretch || b.hug
	if a == vertical && !full {
		f.settleWidth(ctx, explicit)
	}
	used, room := f.measure(ctx, b)
	if f.in.maxMain < geometry.Infinity || b.hug {
		used = f.share(ctx, b, used, room)
	}
	if a == horizontal && !full {
		f.settleHeight(ctx, explicit)
	}

	var cross float32
	for i := range f.items {
		it := &f.items[i]
		if !it.laidOut {
			widget.LayoutChild(it.w, ctx, it.c)
		}
		cross = max(cross, it.cross)
	}
	size := constraints.Constrain(a.size(used, cross).Add(insets(pad)))
	space, across := a.split(size.Sub(insets(pad)))
	b.placeLine(&f, f.items, space-used, 0, across)
	b.reportOverflow(&f, used, space, across)
	b.SetBounds(geometry.FromPointSize(b.Position(), size))
	return size
}

func insets(p geometry.Insets) geometry.Size { return geometry.Sz(p.Horizontal(), p.Vertical()) }

// try measures a child along both axes.
func (f *flex) try(ctx widget.Context, it *flexItem, l limits) {
	c := f.constraints(l)
	if it.laidOut && it.c == c {
		return
	}
	size, current := widget.MeasureChild(it.w, ctx, c)
	it.c, it.laidOut = c, current
	it.main, it.cross = f.split(size)
}

// across returns the cross limits for a child.
func (f *flex) across(it *flexItem) limits {
	l := limits{maxCross: f.in.maxCross}
	if e, part := it.cut.in(f.in.maxCross); part {
		l.minCross, l.maxCross = e.size, e.size
	} else if it.stretch {
		l.minCross = f.in.minCross
	}
	return l
}

// natural measures a child at the size it wants along the main axis. What
// cannot shrink is not told the limit, so that it cannot hide that it needs
// more.
func (f *flex) natural(ctx widget.Context, it *flexItem) {
	l := f.across(it)
	if l.maxMain = f.in.maxMain; it.flex == widget.FlexRigid || it.flex == widget.FlexFill && f.hug {
		l.maxMain = geometry.Infinity
	}
	if it.part {
		l.minMain, l.maxMain = it.ext.size, it.ext.size
	}
	f.try(ctx, it, l)
}

// settleWidth decides the width of a column whose parent leaves it open, if
// a child stretches to it: the width of the widest child. In a column that
// hugs, children without a width of their own do not count.
func (f *flex) settleWidth(ctx widget.Context, explicit bool) {
	stretching := false
	for i := range f.items {
		stretching = stretching || f.items[i].stretch
	}
	if !stretching {
		return
	}
	width, found := f.in.minCross, false
	for i := range f.items {
		if it := &f.items[i]; !it.fills {
			f.natural(ctx, it)
			width, found = max(width, it.cross), true
		} else if !f.hug && !it.hugs {
			width, found = f.in.maxCross, true
		} else if v := f.wanted(ctx, it); v > 0 {
			width, found = max(width, v), true
		}
	}
	if !found && f.in.maxCross < geometry.Infinity {
		width = f.in.maxCross
	}
	if width = min(width, f.in.maxCross); explicit || !found || width < geometry.Infinity {
		f.in.minCross, f.in.maxCross = f.setCross(width)
	}
}

// wanted returns the width that a filling child is best used at, or 0 if any
// will do. Controls have one, such as a text field or a button with its
// label, and so do boxes that hug. Text that is told to fill wraps instead.
func (f *flex) wanted(ctx widget.Context, it *flexItem) float32 {
	w := content(it.w)
	if b, ok := w.(*BoxWidget); ok && !b.hug {
		return 0
	}
	if extentOf(it.w, true, false).mode == extentFill && widget.LayoutFlexOf(w, true) == widget.FlexShrink {
		return 0
	}
	size, _ := widget.MeasureChild(it.w, ctx, geometry.Constraints{MaxWidth: geometry.Infinity, MaxHeight: geometry.Infinity})
	it.laidOut = false
	if size.Width >= geometry.Infinity {
		return 0
	}
	return size.Width
}

// content returns the widget inside the wrappers of this package.
func content(w widget.Widget) widget.Widget {
	for {
		switch x := w.(type) {
		case *SizedWidget:
			w = x.child
		case *ExpandedWidget:
			w = x.child
		default:
			return w
		}
	}
}

// hugs reports whether a widget fills the space it is given, and is as large
// as its content if it has the choice: a box with [BoxWidget.Hug] and a
// filling child.
func hugs(w widget.Widget, horizontal bool) bool {
	b, ok := content(w).(*BoxWidget)
	return ok && b.hug && widget.LayoutFlexOf(w, horizontal) == widget.FlexFill
}

func (f *flex) setCross(v float32) (float32, float32) {
	if v >= geometry.Infinity {
		return f.in.minCross, f.in.maxCross
	}
	return v, v
}

// settleHeight stretches the children of a row whose parent leaves its
// height open to the highest one, now that their widths are known.
func (f *flex) settleHeight(ctx widget.Context, explicit bool) {
	height, found := f.in.minCross, false
	for i := range f.items {
		if it := &f.items[i]; !it.fills || !f.hug || it.hugs {
			height, found = max(height, it.cross), true
		}
	}
	for i := range f.items {
		it := &f.items[i]
		if it.stretch && found && (explicit || it.fills) && it.cross != height {
			f.try(ctx, it, limits{it.main, it.main, height, height})
		}
	}
}

// measure lays out the children that have a size of their own, and all of
// them where nothing limits the space. It returns what they and the gaps
// take, and what the filling children need at least.
func (f *flex) measure(ctx widget.Context, b *BoxWidget) (used, floor float32) {
	used = f.gap * float32(max(0, len(f.items)-1))
	endless := f.in.maxMain >= geometry.Infinity
	for i := range f.items {
		it := &f.items[i]
		if it.flex == widget.FlexFill && !endless && !f.hug {
			floor += it.ext.min
			continue
		}
		f.natural(ctx, it)
		if it.flex != widget.FlexFill {
			used += it.main
			continue
		}
		if it.main = it.ext.clamp(it.main); it.main >= geometry.Infinity {
			it.main = f.in.maxMain // such as a list, which has no size of its own
		}
		if endless && it.main > 0 && (!f.hug || it.main >= geometry.Infinity) {
			b.report(it.w, widget.ProblemEndless, bool(f.axis), it.main, it.main)
		}
		if endless {
			used += it.main
		} else {
			floor += it.main // a box that hugs is as large as they want to be
		}
	}
	return used, floor
}

// share divides the space: the filling children get what is left, and if
// floor does not fit, the shrinking ones give way. It returns what all of
// them take.
func (f *flex) share(ctx widget.Context, b *BoxWidget, used, floor float32) float32 {
	if f.hug && f.in.maxMain >= geometry.Infinity && used >= f.in.minMain {
		return used // nothing to fill, and everything fits
	}
	avail, floor := f.room(used, floor)
	if over := used + floor - avail; over > tolerance {
		used = f.shrink(ctx, used, over)
	}
	unit, fills := f.divide(avail - used)
	if !fills {
		return used
	}
	for i := range f.items {
		it := &f.items[i]
		if it.flex != widget.FlexFill {
			continue
		}
		size := it.main
		if size < 0 {
			size = unit * it.ext.share()
		}
		f.settle(ctx, b, it, size)
		used += it.main
	}
	return used
}

// room returns the space there is along the main axis, and what the filling
// children need of it at least. A box that hugs only takes what its children
// want to have.
func (f *flex) room(used, floor float32) (avail, least float32) {
	if !f.hug {
		return f.in.maxMain, floor
	}
	avail = min(f.in.maxMain, max(f.in.minMain, used+floor))
	if f.in.maxMain >= geometry.Infinity {
		avail = f.in.minMain
	}
	for i := range f.items {
		if f.items[i].flex == widget.FlexFill {
			least += f.items[i].ext.min
		}
	}
	return avail, least
}

// divide hands out the space that is left. Filling children at a limit get
// their size, and the others share what that changes: theirs stays negative,
// and is unit for each of their shares. It reports whether any child fills.
func (f *flex) divide(left float32) (unit float32, fills bool) {
	var weights float32
	for i := range f.items {
		if it := &f.items[i]; it.flex == widget.FlexFill {
			it.main = -1
			weights += it.ext.share()
		}
	}
	if weights == 0 {
		return 0, false
	}
	for {
		// Minimums first: they take from what maximums would give back.
		rest, others := f.limit(left, weights, true)
		if others == weights {
			rest, others = f.limit(left, weights, false)
		}
		if others == weights {
			return max(0, left) / weights, true
		}
		if left, weights = rest, others; weights <= 0 {
			return 0, true
		}
	}
}

// limit gives those of the filling children their size that would be below
// their minimum if all shared the space that is left, or else those above
// their maximum. It returns the space and the weights without them.
func (f *flex) limit(left, weights float32, low bool) (rest, others float32) {
	unit := max(0, left) / weights
	for i := range f.items {
		it := &f.items[i]
		if it.flex != widget.FlexFill || it.main >= 0 {
			continue
		}
		want := unit * it.ext.share()
		if got := it.ext.clamp(want); low && got > want || !low && got < want {
			it.main = got
			left -= got
			weights -= it.ext.share()
		}
	}
	return left, weights
}

// settle lays out a filling child with its size, and reports if it needs more.
func (f *flex) settle(ctx widget.Context, b *BoxWidget, it *flexItem, size float32) {
	l := f.across(it)
	l.minMain, l.maxMain = size, size
	f.try(ctx, it, l)
	need := it.ext.min
	if size <= tolerance && !isSpace(it.w) {
		need = max(1, need)
	}
	if f.axis == horizontal && widget.LayoutFlexOf(content(it.w), true) == widget.FlexRigid {
		// A button gets its share, but may need more for its label.
		l := f.across(it)
		l.maxMain = geometry.Infinity
		own, current := widget.MeasureChild(it.w, ctx, f.constraints(l))
		it.laidOut = it.laidOut && !current
		need = max(need, own.Width)
	}
	if size < need-slack {
		b.report(it.w, widget.ProblemSqueezed, bool(f.axis), need, size)
	}
}

// tolerance is the rounding error that layout puts up with, in pixels.
const tolerance = .01

// shrink takes space from the children that can do with less, in proportion
// to their size. One that does not give way keeps its size, and the others
// give more. It returns what the children take then.
func (f *flex) shrink(ctx widget.Context, used, over float32) float32 {
	for range 4 {
		var pool float32
		for i := range f.items {
			if it := &f.items[i]; it.flex == widget.FlexShrink {
				pool += max(0, it.main-it.ext.min)
			}
		}
		if pool <= 0 {
			break
		}
		part := min(1, over/pool)
		for i := range f.items {
			it := &f.items[i]
			if it.flex != widget.FlexShrink {
				continue
			}
			before := it.main
			l := f.across(it)
			l.maxMain = before - max(0, before-it.ext.min)*part
			if it.part {
				l.minMain = l.maxMain
			}
			f.try(ctx, it, l)
			if it.main > l.maxMain+tolerance {
				it.flex = widget.FlexRigid
			}
			used += it.main - before
			over += it.main - before
		}
		if over <= tolerance {
			break
		}
	}
	return used
}

// isSpace reports whether a child only keeps its siblings apart.
func isSpace(w widget.Widget) bool {
	b, ok := content(w).(*BoxWidget)
	return ok && b.ChildCount() == 0
}

// placeLine positions items in a line that starts at top on the cross axis
// and is across thick, with free space along it.
func (b *BoxWidget) placeLine(f *flex, items []flexItem, free, top, across float32) {
	at, extra := b.mainAlign.place(free, len(items))
	x, y := b.style.Padding.Left, b.style.Padding.Top
	for i := range items {
		it := &items[i]
		var off float32
		switch b.crossAlign {
		case CrossAxisCenter:
			off = round((across - it.cross) / 2)
		case CrossAxisEnd:
			off = across - it.cross
		}
		// What is too large starts at the start, where reading begins.
		pos := f.size(at, top+max(0, off))
		setBounds(it.w, geometry.FromPointSize(geometry.Pt(x+pos.Width, y+pos.Height), f.size(it.main, it.cross)))
		at += it.main + f.gap + extra
	}
}

// layoutLines breaks the children into lines that fit, each as thick as
// its thickest child.
func (b *BoxWidget) layoutLines(ctx widget.Context, f *flex, constraints geometry.Constraints) geometry.Size {
	type line struct {
		from, to    int
		main, cross float32
	}
	var lines []line
	for i := range f.items {
		it := &f.items[i]
		l := limits{maxMain: f.in.maxMain, maxCross: f.in.maxCross}
		if it.part {
			l.minMain, l.maxMain = it.ext.size, it.ext.size
		}
		f.try(ctx, it, l)
		if n := len(lines); n > 0 && lines[n-1].main+f.gap+it.main <= f.in.maxMain+tolerance {
			l := &lines[n-1]
			l.to, l.main, l.cross = i+1, l.main+f.gap+it.main, max(l.cross, it.cross)
			continue
		}
		lines = append(lines, line{i, i + 1, it.main, it.cross})
	}
	var main float32
	cross := f.gap * float32(max(0, len(lines)-1))
	for _, l := range lines {
		main, cross = max(main, l.main), cross+l.cross
	}
	pad := insets(b.style.Padding)
	size := constraints.Constrain(f.size(main, cross).Add(pad))
	space, across := f.split(size.Sub(pad))
	var top float32
	for _, l := range lines {
		for i := l.from; i < l.to; i++ {
			it := &f.items[i]
			if b.crossAlign == CrossAxisStretch && it.stretch {
				f.try(ctx, it, limits{it.main, it.main, l.cross, l.cross})
			}
			if !it.laidOut {
				widget.LayoutChild(it.w, ctx, it.c)
			}
		}
		b.placeLine(f, f.items[l.from:l.to], space-l.main, top, l.cross)
		top += l.cross + f.gap
	}
	b.reportOverflow(f, main, space, max(across, 0))
	if cross > across+slack && len(f.items) > 0 {
		b.report(f.items[len(f.items)-1].w, widget.ProblemOverflow, !bool(f.axis), cross, across)
	}
	b.SetBounds(geometry.FromPointSize(b.Position(), size))
	return size
}

// slack is how far content may reach out before it is worth reporting.
const slack = .5

// reportOverflow reports children that do not fit in the box.
func (b *BoxWidget) reportOverflow(f *flex, used, space, across float32) {
	if used > space+slack {
		// Blame the first child that crosses the edge.
		at, child := float32(0), f.items[len(f.items)-1].w
		for i := range f.items {
			if at += f.items[i].main; at > space+slack {
				child = f.items[i].w
				break
			}
			at += f.gap
		}
		b.report(child, widget.ProblemOverflow, bool(f.axis), used, space)
	}
	for i := range f.items {
		if it := &f.items[i]; it.cross > across+slack {
			b.report(it.w, widget.ProblemOverflow, !bool(f.axis), it.cross, across)
		}
	}
}

func (b *BoxWidget) report(child widget.Widget, kind widget.LayoutProblemKind, horizontal bool, need, have float32) {
	b.problems = append(b.problems, widget.LayoutProblem{Widget: b, Child: child, Kind: kind, Horizontal: horizontal, Need: need, Have: have})
}

// LayoutProblems returns the children that did not fit in the last layout.
// [widget.LayoutProblems] collects them for a whole tree.
func (b *BoxWidget) LayoutProblems() []widget.LayoutProblem { return b.problems }

// LayoutFlex returns how the box follows the space it gets, which its
// children decide: it fills if one of them does, and it is rigid if none of
// them gives way. A box that hugs also fills if [BoxWidget.MainAlign] shares
// out the space that is left.
func (b *BoxWidget) LayoutFlex(horizontal bool) widget.Flex {
	if b.extent(horizontal, false).mode == extentFixed {
		return widget.FlexRigid
	}
	if b.kind == kindDock {
		return widget.FlexFill
	}
	if b.kind == kindFlex && b.ResolvedDirection() == DirectionCircle {
		return widget.FlexRigid
	}
	main := b.kind == kindFlex && horizontal == (b.ResolvedDirection() == DirectionHorizontal)
	if b.wrap && main {
		return widget.FlexShrink
	}
	if main && b.hug && b.mainAlign != MainAxisStart {
		return widget.FlexFill // or there is no space to share out
	}
	return flexOf(b.Children(), horizontal, main)
}

// flexOf returns how a container of children follows the space it gets.
func flexOf(children []widget.Widget, horizontal, main bool) widget.Flex {
	all := widget.FlexRigid
	for _, w := range children {
		if s, ok := w.(*SizedWidget); ok && s.hidden {
			continue
		}
		switch extentOf(w, horizontal, main).flex(w, horizontal) {
		case widget.FlexFill:
			return widget.FlexFill
		case widget.FlexShrink:
			all = widget.FlexShrink
		}
	}
	return all
}

func (b *BoxWidget) extent(horizontal, _ bool) Extent {
	s := &b.style
	size, e := s.ExplicitHeight, Extent{min: s.MinHeight, max: s.MaxHeight}
	if horizontal {
		size, e = s.ExplicitWidth, Extent{min: s.MinWidth, max: s.MaxWidth}
	}
	if size > 0 {
		e.mode, e.size = extentFixed, size
	}
	return e
}
