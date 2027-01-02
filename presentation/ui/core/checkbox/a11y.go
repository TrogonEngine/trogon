package checkbox

import "github.com/trogonengine/trogon/presentation/ui/a11y"

// AccessibilityRole returns that of a checkbox.
func (*Widget) AccessibilityRole() a11y.Role { return a11y.RoleCheckbox }

// AccessibilityLabel returns the label.
func (w *Widget) AccessibilityLabel() string { return w.cfg.ResolvedLabel() }

// AccessibilityHint returns the [A11yHint].
func (w *Widget) AccessibilityHint() string { return w.cfg.a11yHint }

// AccessibilityValue returns nothing, as the state says it.
func (*Widget) AccessibilityValue() string { return "" }

// AccessibilityState returns whether it is checked and can be used.
func (w *Widget) AccessibilityState() a11y.State {
	st := a11y.State{Disabled: w.cfg.ResolvedDisabled(), Focused: w.IsFocused()}
	switch {
	case w.cfg.indeterminate:
		st.Checked = a11y.CheckedMixed
	case w.cfg.ResolvedChecked():
		st.Checked = a11y.CheckedTrue
	}
	return st
}

// AccessibilityActions returns what can be done.
func (*Widget) AccessibilityActions() []a11y.Action { return []a11y.Action{a11y.ActionClick} }

var _ a11y.Accessible = (*Widget)(nil)
