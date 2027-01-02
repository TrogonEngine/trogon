package textfield

import "github.com/trogonengine/trogon/presentation/ui/a11y"

// AccessibilityRole returns that of a text field, or of one to search.
func (w *Widget) AccessibilityRole() a11y.Role {
	if w.cfg.inputType == TypeSearch {
		return a11y.RoleSearchBox
	}
	return a11y.RoleTextField
}

// AccessibilityLabel returns the [A11yLabel], or else the placeholder.
func (w *Widget) AccessibilityLabel() string {
	if w.cfg.a11yLabel != "" {
		return w.cfg.a11yLabel
	}
	return w.cfg.placeholder
}

// AccessibilityHint returns nothing.
func (*Widget) AccessibilityHint() string { return "" }

// AccessibilityValue returns the text. That of a password is masked.
func (w *Widget) AccessibilityValue() string {
	text := w.resolvedText()
	if w.cfg.inputType == TypePassword {
		return maskText(len([]rune(text)))
	}
	return text
}

// AccessibilityState returns whether it can be used.
func (w *Widget) AccessibilityState() a11y.State {
	return a11y.State{Disabled: w.cfg.ResolvedDisabled(), Focused: w.IsFocused()}
}

// AccessibilityActions returns what can be done.
func (*Widget) AccessibilityActions() []a11y.Action {
	return []a11y.Action{a11y.ActionFocus, a11y.ActionSetValue}
}

var _ a11y.Accessible = (*Widget)(nil)
