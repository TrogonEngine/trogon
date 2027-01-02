package slider

import (
	"strconv"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
)

// AccessibilityRole returns that of a slider.
func (*Widget) AccessibilityRole() a11y.Role { return a11y.RoleSlider }

// AccessibilityLabel returns the [A11yHint], as a slider has no text.
func (w *Widget) AccessibilityLabel() string { return w.cfg.a11yHint }

// AccessibilityHint returns nothing.
func (*Widget) AccessibilityHint() string { return "" }

// AccessibilityValue returns the number.
func (w *Widget) AccessibilityValue() string {
	return strconv.FormatFloat(float64(w.cfg.ResolvedValue()), 'g', 4, 32)
}

// AccessibilityState returns whether it can be used.
func (w *Widget) AccessibilityState() a11y.State {
	return a11y.State{Disabled: w.cfg.ResolvedDisabled(), Focused: w.IsFocused()}
}

// AccessibilityActions returns what can be done.
func (*Widget) AccessibilityActions() []a11y.Action {
	return []a11y.Action{a11y.ActionIncrement, a11y.ActionDecrement}
}

var _ a11y.Accessible = (*Widget)(nil)
