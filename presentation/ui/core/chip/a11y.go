package chip

import "github.com/trogonengine/trogon/presentation/ui/a11y"

// AccessibilityRole returns that of a toggle button for a chip that can be
// selected, and of a button otherwise.
func (w *Widget) AccessibilityRole() a11y.Role {
	if w.cfg.selectable {
		return a11y.RoleToggleButton
	}
	return a11y.RoleButton
}

// AccessibilityLabel returns the label.
func (w *Widget) AccessibilityLabel() string { return w.cfg.ResolvedLabel() }

// AccessibilityHint returns nothing.
func (*Widget) AccessibilityHint() string { return "" }

// AccessibilityValue returns nothing, as the state says it.
func (*Widget) AccessibilityValue() string { return "" }

// AccessibilityState returns whether it is selected and can be used.
func (w *Widget) AccessibilityState() a11y.State {
	st := a11y.State{Disabled: w.cfg.ResolvedDisabled(), Focused: w.IsFocused()}
	if w.cfg.selectable && w.cfg.ResolvedSelected() {
		st.Checked = a11y.CheckedTrue
	}
	return st
}

// AccessibilityActions returns what can be done.
func (*Widget) AccessibilityActions() []a11y.Action { return []a11y.Action{a11y.ActionClick} }

// PerformAccessibilityAction activates the chip, as a click does.
func (w *Widget) PerformAccessibilityAction(action a11y.Action) bool {
	if action != a11y.ActionClick || w.cfg.ResolvedDisabled() || !w.IsEnabled() {
		return false
	}
	activate(w)
	return true
}

var (
	_ a11y.Accessible = (*Widget)(nil)
	_ a11y.Performer  = (*Widget)(nil)
)
