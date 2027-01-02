package primitives

import (
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

type extentMode uint8

const (
	extentAuto extentMode = iota // as the widget and its container see fit
	extentHug
	extentFixed
	extentFill
	extentPart
)

// Extent is how wide or how high a widget is in its container. The zero
// Extent leaves it to the widget: one with a size of its own has that, and
// one without, such as a list or a text field, fills.
type Extent struct {
	mode     extentMode
	size     float32 // if fixed, or the part of the container
	weight   float32 // if filling; 0 is 1
	min, max float32 // 0 is no limit
}

// Hug is the size of the content, even in a container that stretches.
func Hug() Extent { return Extent{mode: extentHug} }

// Fixed is a size in logical pixels. It stays so if the container is too
// small; see [widget.LayoutProblems].
func Fixed(size float32) Extent { return Extent{mode: extentFixed, size: max(0, size)} }

// Fill is a share of the space that the other widgets leave. Where nothing
// limits the space, as inside a scroll view, it is the size of the content.
func Fill() Extent { return Extent{mode: extentFill} }

// Part is a part of the space inside the container, such as .5 for half of it.
// Two halves with a gap between them both give way a little. Where nothing
// limits the space, as inside a scroll view, it is the size of the content.
func Part(part float32) Extent { return Extent{mode: extentPart, size: max(0, part)} }

// Weight sets how large the share of a [Fill] is relative to others. The
// default is 1, also for weights of zero or less.
func (e Extent) Weight(w float32) Extent {
	e.weight = w
	return e
}

// Min sets the least size.
func (e Extent) Min(v float32) Extent {
	e.min = v
	return e
}

// Max sets the greatest size. Zero is no limit.
func (e Extent) Max(v float32) Extent {
	e.max = v
	return e
}

// in returns the extent for a container with the given space, in which a part
// is a fixed size. fixed is whether it was one.
func (e Extent) in(space float32) (_ Extent, fixed bool) {
	if e.mode != extentPart {
		return e, false
	}
	if space >= geometry.Infinity {
		e.mode, e.size = extentHug, 0
		return e, false
	}
	e.mode, e.size = extentFixed, e.clamp(e.size*space)
	return e, true
}

// share returns the weight of a filling extent.
func (e Extent) share() float32 {
	if e.weight > 0 {
		return e.weight
	}
	return 1
}

// clamp applies the limits. The minimum wins over the maximum.
func (e Extent) clamp(v float32) float32 {
	if e.max > 0 {
		v = min(v, e.max)
	}
	return max(v, e.min)
}

// within returns the range of sizes a widget may have when its container
// allows the range from low to high.
func (e Extent) within(low, high float32) (float32, float32) {
	if e.mode == extentPart && low == high {
		return low, high // the container has worked it out
	}
	e, _ = e.in(high)
	switch {
	case e.mode == extentFixed:
		return e.size, e.size
	case e.mode == extentFill && high < geometry.Infinity:
		v := e.clamp(high)
		return v, v
	case e.mode == extentHug || e.mode == extentFill:
		low = 0
	}
	return e.clamp(low), e.clamp(high)
}

// flex returns how the size follows the space, when the widget's own answer
// is needed only for an extent that leaves it open.
func (e Extent) flex(w widget.Widget, horizontal bool) widget.Flex {
	switch e.mode {
	case extentFixed:
		return widget.FlexRigid
	case extentFill, extentPart:
		return widget.FlexFill
	}
	f := widget.LayoutFlexOf(w, horizontal)
	if e.mode == extentHug && f == widget.FlexFill {
		return widget.FlexShrink
	}
	return f
}

// sizer is implemented by widgets that tell their container their extent.
// The unexported method keeps widgets of other packages from doing so by
// accident. main is whether the container lays out in that direction.
type sizer interface {
	extent(horizontal, main bool) Extent
}

func extentOf(w widget.Widget, horizontal, main bool) Extent {
	if s, ok := w.(sizer); ok {
		return s.extent(horizontal, main)
	}
	return Extent{}
}

// SizedWidget gives its child a width and a height, and a place in a
// [Stack].
type SizedWidget struct {
	wrapper
	width, height   Extent
	margin, padding geometry.Insets
	anchor          Anchor
	offset          geometry.Point
	hidden          bool
	show            state.ReadonlySignal[bool]
	place           state.ReadonlySignal[Place]
}

// Place is where a widget stands in a [Stack] or a [Dock]. See
// [SizedWidget.Anchor] and [SizedWidget.Offset].
type Place struct {
	Anchor Anchor
	Offset geometry.Point
}

// Sized sets how wide and how high a widget is in its container:
//
//	primitives.HBox(
//	    primitives.Sized(sidebar, primitives.Fixed(200), primitives.Fill()),
//	    primitives.Sized(editor, primitives.Fill().Min(300), primitives.Fill()),
//	)
//
// The child must not be nil.
func Sized(child widget.Widget, width, height Extent) *SizedWidget {
	s := &SizedWidget{width: width, height: height}
	s.wrap(s, child)
	return s
}

// SetExtent changes the width and the height.
func (s *SizedWidget) SetExtent(width, height Extent) {
	relayout(s, &s.width, width)
	relayout(s, &s.height, height)
}

// Spacing reserves margin outside the declared size and padding inside it.
// Fixed extents keep their declared size between the margins. Fill and
// percentage extents share the available room, including the margins.
func (s *SizedWidget) Spacing(margin, padding geometry.Insets) *SizedWidget {
	relayout(s, &s.margin, margin)
	relayout(s, &s.padding, padding)
	return s
}

// Margin returns the insets outside the declared size.
func (s *SizedWidget) Margin() geometry.Insets { return s.margin }

// Anchor sets where the widget stands in a [Stack]. The default is the top
// left corner.
func (s *SizedWidget) Anchor(a Anchor) *SizedWidget {
	relayout(s, &s.anchor, a)
	return s
}

// Offset moves the widget in a [Stack] away from its anchor: inwards from an
// edge, and right and down from the center.
func (s *SizedWidget) Offset(x, y float32) *SizedWidget {
	relayout(s, &s.offset, geometry.Pt(x, y))
	return s
}

// PlaceSignal makes the anchor and the offset follow a signal.
func (s *SizedWidget) PlaceSignal(place state.ReadonlySignal[Place]) *SizedWidget {
	s.place = place
	return s.put(place.Get())
}

func (s *SizedWidget) put(p Place) *SizedWidget {
	return s.Anchor(p.Anchor).Offset(p.Offset.X, p.Offset.Y)
}

// Show makes the widget appear or disappear. A widget that is not shown
// takes no space in its container and leaves no gap, unlike one that is only
// made invisible with SetVisible.
func (s *SizedWidget) Show(show bool) *SizedWidget {
	changed := s.hidden == show
	relayout(s, &s.hidden, !show)
	s.SetVisible(show)
	// What is hidden is not laid out, and so cannot tell that it has to be.
	if p, ok := s.Parent().(interface{ MarkNeedsLayout() }); changed && ok {
		p.MarkNeedsLayout()
	}
	return s
}

// ShowSignal makes [SizedWidget.Show] follow a signal.
func (s *SizedWidget) ShowSignal(show state.ReadonlySignal[bool]) *SizedWidget {
	s.show = show
	return s.Show(show.Get())
}

// Mount follows the signals of [SizedWidget.ShowSignal] and
// [SizedWidget.PlaceSignal].
func (s *SizedWidget) Mount(ctx widget.Context) {
	if s.show != nil {
		followSignal(s, ctx, s.show, func(show bool) { s.Show(show) })
	}
	if s.place != nil {
		followSignal(s, ctx, s.place, func(p Place) { s.put(p) })
	}
}

// followSignal sets the value of a signal, now and whenever it changes.
func followSignal[T any](w interface {
	widget.Widget
	AddBinding(widget.Unbinder)
}, ctx widget.Context, signal state.ReadonlySignal[T], set func(T)) {
	set(signal.Get())
	if sched := ctx.Scheduler(); sched != nil {
		w.AddBinding(unsubscribe(signal.SubscribeForever(func(v T) {
			set(v)
			sched.MarkDirty(w)
		})))
	}
}

// Unmount ends what Mount started, through the widget's bindings.
func (s *SizedWidget) Unmount() {}

type unsubscribe func()

func (u unsubscribe) Unbind() { u() }

// shown returns the children that take part in the layout, and gives the
// others no size.
func shown(children []widget.Widget) []widget.Widget {
	out := children
	for i, w := range children {
		s, ok := w.(*SizedWidget)
		if ok && s.hidden {
			s.SetBounds(geometry.FromPointSize(s.Position(), geometry.Size{}))
			if len(out) == len(children) {
				out = append([]widget.Widget(nil), children[:i]...)
			}
		} else if len(out) < len(children) {
			out = append(out, w)
		}
	}
	return out
}

// Layout lays the child out in its width and height.
func (s *SizedWidget) Layout(ctx widget.Context, c geometry.Constraints) geometry.Size {
	c.MinWidth, c.MaxWidth = s.extent(true, false).within(c.MinWidth, c.MaxWidth)
	c.MinHeight, c.MaxHeight = s.extent(false, false).within(c.MinHeight, c.MaxHeight)
	insets := s.margin.Add(s.padding)
	if insets.IsZero() {
		return s.layout(ctx, c)
	}
	content := widget.LayoutChild(s.child, ctx, c.Deflate(insets))
	setBounds(s.child, geometry.FromPointSize(insets.TopLeft(), content))
	size := c.Constrain(content.Add(insets.Size()))
	s.SetBounds(geometry.FromPointSize(s.Position(), size))
	return size
}

// LayoutFlex returns how the widget follows the space it gets.
func (s *SizedWidget) LayoutFlex(horizontal bool) widget.Flex {
	return s.extent(horizontal, false).flex(s.child, horizontal)
}

func (s *SizedWidget) extent(horizontal, _ bool) Extent {
	e, extra := s.height, s.margin.Vertical()
	if horizontal {
		e, extra = s.width, s.margin.Horizontal()
	}
	if e.mode == extentFixed {
		e.size += extra
	}
	if e.max > 0 {
		e.max += extra
	}
	e.min += extra
	return e
}
