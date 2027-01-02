package scrollview

import "github.com/trogonengine/trogon/presentation/ui/a11y"

// AccessibilityRole returns that of a scroll view.
func (*Widget) AccessibilityRole() a11y.Role { return a11y.RoleScrollView }

// AccessibilityLabel returns nothing: the content says what it is.
func (*Widget) AccessibilityLabel() string { return "" }

// AccessibilityHint returns nothing.
func (*Widget) AccessibilityHint() string { return "" }

// AccessibilityValue returns nothing: the scroll bars hold the position.
func (*Widget) AccessibilityValue() string { return "" }

// AccessibilityState returns whether it has the focus and can be used.
func (w *Widget) AccessibilityState() a11y.State {
	return a11y.State{Disabled: !w.IsEnabled(), Focused: w.IsFocused()}
}

// AccessibilityActions returns the directions it can scroll in now, a page
// at a time.
func (w *Widget) AccessibilityActions() []a11y.Action {
	var actions []a11y.Action
	x, y := w.ScrollOffset()
	maxX, maxY := w.maxScroll()
	if w.canScrollY() {
		if y > 0 {
			actions = append(actions, a11y.ActionScrollUp)
		}
		if y < maxY {
			actions = append(actions, a11y.ActionScrollDown)
		}
	}
	if w.canScrollX() {
		if x > 0 {
			actions = append(actions, a11y.ActionScrollLeft)
		}
		if x < maxX {
			actions = append(actions, a11y.ActionScrollRight)
		}
	}
	return actions
}

// PerformAccessibilityAction scrolls a page, as Page Up and Page Down do.
func (w *Widget) PerformAccessibilityAction(action a11y.Action) bool {
	if !w.IsEnabled() {
		return false
	}
	x, y := w.ScrollOffset()
	switch action {
	case a11y.ActionScrollUp:
		y -= w.viewportSize.Height
	case a11y.ActionScrollDown:
		y += w.viewportSize.Height
	case a11y.ActionScrollLeft:
		x -= w.viewportSize.Width
	case a11y.ActionScrollRight:
		x += w.viewportSize.Width
	default:
		return false
	}
	return w.scrollTo(x, y)
}

// AccessibilityChildren returns a scroll bar for each direction it can
// scroll in, holding the position in pixels.
func (w *Widget) AccessibilityChildren() []a11y.Accessible {
	var bars []a11y.Accessible
	x, y := w.ScrollOffset()
	maxX, maxY := w.maxScroll()
	disabled := !w.IsEnabled()
	step := w.cfg.resolvedScrollStep()
	if w.canScrollY() {
		bars = append(bars, w.scrollBar("Vertical", y, maxY, disabled, func(d float32) bool {
			cx, cy := w.ScrollOffset()
			return w.scrollTo(cx, cy+d*step)
		}))
	}
	if w.canScrollX() {
		bars = append(bars, w.scrollBar("Horizontal", x, maxX, disabled, func(d float32) bool {
			cx, cy := w.ScrollOffset()
			return w.scrollTo(cx+d*step, cy)
		}))
	}
	return bars
}

func (w *Widget) scrollBar(label string, now, maxNow float32, disabled bool, move func(float32) bool) *a11y.Element {
	return &a11y.Element{
		Role:  a11y.RoleScrollBar,
		Label: label,
		State: a11y.State{
			Disabled: disabled,
			ValueMin: a11y.Float64Ptr(0),
			ValueMax: a11y.Float64Ptr(float64(maxNow)),
			ValueNow: a11y.Float64Ptr(float64(now)),
		},
		Actions: []a11y.Action{a11y.ActionIncrement, a11y.ActionDecrement},
		Perform: func(action a11y.Action) bool {
			if !w.IsEnabled() {
				return false
			}
			if action == a11y.ActionIncrement {
				return move(1)
			}
			return move(-1)
		},
	}
}

// maxScroll returns the largest offsets.
func (w *Widget) maxScroll() (x, y float32) {
	return max(0, w.contentSize.Width-w.viewportSize.Width), max(0, w.contentSize.Height-w.viewportSize.Height)
}

// scrollTo scrolls to the offsets, clamped, and reports whether it moved.
func (w *Widget) scrollTo(x, y float32) bool {
	oldX, oldY := w.ScrollOffset()
	setScroll(w, nil, x, y)
	newX, newY := w.ScrollOffset()
	return newX != oldX || newY != oldY
}

var (
	_ a11y.Accessible = (*Widget)(nil)
	_ a11y.Performer  = (*Widget)(nil)
	_ a11y.Parent     = (*Widget)(nil)
)
