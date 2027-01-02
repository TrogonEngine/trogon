package dropdown

import "github.com/trogonengine/trogon/presentation/ui/a11y"

// A11yRole returns the ARIA role for the dropdown widget.
// Returns "combobox" per WAI-ARIA 1.2 spec for dropdown/select controls.
func (w *Widget) A11yRole() string {
	return "combobox"
}

// A11yLabel returns the accessible label for the dropdown.
// It uses the configured accessibility hint if set, or falls back to
// "dropdown" as a generic label.
func (w *Widget) A11yLabel() string {
	if w.cfg.a11yHint != "" {
		return w.cfg.a11yHint
	}
	return "dropdown"
}

// A11yValue returns the currently displayed value for assistive technology.
// If no item is selected, it returns the placeholder text.
func (w *Widget) A11yValue() string {
	items := w.resolvedItems()
	if w.selectedIndex >= 0 && w.selectedIndex < len(items) {
		return items[w.selectedIndex].DisplayText()
	}
	if w.cfg.placeholder != "" {
		return w.cfg.placeholder
	}
	return ""
}

// A11yExpanded returns true if the dropdown menu is currently visible.
// Maps to the aria-expanded attribute.
func (w *Widget) A11yExpanded() bool {
	return w.open
}

// AccessibilityRole returns that of a control with a menu to choose from.
func (w *Widget) AccessibilityRole() a11y.Role { return a11y.RoleComboBox }

// AccessibilityLabel returns the [A11yHint], or a word for what it is.
func (w *Widget) AccessibilityLabel() string { return w.A11yLabel() }

// AccessibilityHint returns nothing.
func (w *Widget) AccessibilityHint() string { return "" }

// AccessibilityValue returns the chosen item, or the placeholder.
func (w *Widget) AccessibilityValue() string { return w.A11yValue() }

// AccessibilityState returns whether it can be used and the menu is open.
func (w *Widget) AccessibilityState() a11y.State {
	return a11y.State{Disabled: w.cfg.ResolvedDisabled(), Focused: w.IsFocused(), Expanded: a11y.BoolPtr(w.open)}
}

// AccessibilityActions returns what can be done.
func (w *Widget) AccessibilityActions() []a11y.Action {
	if w.open {
		return []a11y.Action{a11y.ActionCollapse}
	}
	return []a11y.Action{a11y.ActionExpand, a11y.ActionFocus}
}

var _ a11y.Accessible = (*Widget)(nil)
