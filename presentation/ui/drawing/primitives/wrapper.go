package primitives

import (
	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// wrapper is a widget around one child, for settings that the child's
// container reads. Everything else is the child's.
type wrapper struct {
	widget.WidgetBase
	child widget.Widget
}

// wrap puts the child in. self is the widget that embeds the wrapper.
func (w *wrapper) wrap(self, child widget.Widget) {
	w.child = child
	w.SetVisible(true)
	w.SetEnabled(true)
	w.SetSelf(self)
	// ADR-028: parent chain for upward dirty propagation.
	if ps, ok := child.(interface{ SetParent(widget.Widget) }); ok {
		ps.SetParent(self)
	}
}

// Child returns the wrapped widget.
func (w *wrapper) Child() widget.Widget { return w.child }

// layout gives the child the constraints and takes over its size, or what
// the constraints ask for if the child is smaller or larger.
func (w *wrapper) layout(ctx widget.Context, c geometry.Constraints) geometry.Size {
	size := widget.LayoutChild(w.child, ctx, c)
	setBounds(w.child, geometry.FromPointSize(geometry.Point{}, size))
	size = c.Constrain(size)
	w.SetBounds(geometry.FromPointSize(w.Position(), size))
	return size
}

// Draw draws the child at the wrapper's position.
func (w *wrapper) Draw(ctx widget.Context, canvas widget.Canvas) {
	if !w.IsVisible() {
		return
	}
	canvas.PushTransform(w.Bounds().Min)
	widget.StampScreenOrigin(w.child, canvas)
	widget.DrawChild(w.child, ctx, canvas)
	canvas.PopTransform()
}

// Event passes the event to the child, with mouse and wheel positions
// relative to the wrapper.
func (w *wrapper) Event(ctx widget.Context, ev event.Event) bool {
	if !w.IsVisible() || !w.IsEnabled() {
		return false
	}
	switch e := ev.(type) {
	case *event.MouseEvent:
		local := *e
		local.Position = e.Position.Sub(w.Bounds().Min)
		return w.hit(local.Position) && w.child.Event(ctx, &local)
	case *event.WheelEvent:
		local := *e
		local.Position = e.Position.Sub(w.Bounds().Min)
		return w.hit(local.Position) && w.child.Event(ctx, &local)
	}
	return w.child.Event(ctx, ev)
}

// hit reports whether the child is at a position. It may be smaller than the
// wrapper. One without a size gets every event, as a child that handles
// them for its container has.
func (w *wrapper) hit(at geometry.Point) bool {
	b, ok := w.child.(interface{ Bounds() geometry.Rect })
	return !ok || b.Bounds().IsEmpty() || b.Bounds().Contains(at)
}

// Children returns the wrapped child as a single-element slice.
func (w *wrapper) Children() []widget.Widget {
	if w.child == nil {
		return nil
	}
	return []widget.Widget{w.child}
}

// LayoutFlex returns what the child does with the space it gets.
func (w *wrapper) LayoutFlex(horizontal bool) widget.Flex {
	return widget.LayoutFlexOf(w.child, horizontal)
}

// AccessibilityRole delegates to the child if it implements [a11y.Accessible].
func (w *wrapper) AccessibilityRole() a11y.Role {
	if acc, ok := w.child.(a11y.Accessible); ok {
		return acc.AccessibilityRole()
	}
	return a11y.RoleUnknown
}

// AccessibilityLabel delegates to the child if it implements [a11y.Accessible].
func (w *wrapper) AccessibilityLabel() string {
	if acc, ok := w.child.(a11y.Accessible); ok {
		return acc.AccessibilityLabel()
	}
	return ""
}

// AccessibilityHint delegates to the child if it implements [a11y.Accessible].
func (w *wrapper) AccessibilityHint() string {
	if acc, ok := w.child.(a11y.Accessible); ok {
		return acc.AccessibilityHint()
	}
	return ""
}

// AccessibilityValue delegates to the child if it implements [a11y.Accessible].
func (w *wrapper) AccessibilityValue() string {
	if acc, ok := w.child.(a11y.Accessible); ok {
		return acc.AccessibilityValue()
	}
	return ""
}

// AccessibilityState delegates to the child if it implements [a11y.Accessible].
func (w *wrapper) AccessibilityState() a11y.State {
	if acc, ok := w.child.(a11y.Accessible); ok {
		return acc.AccessibilityState()
	}
	return a11y.State{Disabled: !w.IsEnabled(), Hidden: !w.IsVisible()}
}

// AccessibilityActions delegates to the child if it implements [a11y.Accessible].
func (w *wrapper) AccessibilityActions() []a11y.Action {
	if acc, ok := w.child.(a11y.Accessible); ok {
		return acc.AccessibilityActions()
	}
	return nil
}

// PerformAccessibilityAction delegates to the child if it implements
// [a11y.Performer].
func (w *wrapper) PerformAccessibilityAction(action a11y.Action) bool {
	if p, ok := w.child.(a11y.Performer); ok {
		return p.PerformAccessibilityAction(action)
	}
	return false
}

func setBounds(w widget.Widget, r geometry.Rect) {
	w.(interface{ SetBounds(geometry.Rect) }).SetBounds(r)
}
