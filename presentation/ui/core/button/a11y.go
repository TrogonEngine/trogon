package button

import "github.com/trogonengine/trogon/presentation/ui/a11y"

// AccessibilityRole returns that of a button.
func (*Widget) AccessibilityRole() a11y.Role { return a11y.RoleButton }

// AccessibilityLabel returns the text, also if the painter shows something else.
func (w *Widget) AccessibilityLabel() string { return w.cfg.ResolvedText() }

// AccessibilityHint returns the [A11yHint].
func (w *Widget) AccessibilityHint() string { return w.cfg.a11yHint }

// AccessibilityValue returns nothing.
func (*Widget) AccessibilityValue() string { return "" }

// AccessibilityState returns whether it can be used.
func (w *Widget) AccessibilityState() a11y.State {
	return a11y.State{Disabled: w.cfg.ResolvedDisabled(), Focused: w.IsFocused()}
}

// AccessibilityActions returns what can be done.
func (*Widget) AccessibilityActions() []a11y.Action { return []a11y.Action{a11y.ActionClick} }

var _ a11y.Accessible = (*Widget)(nil)
