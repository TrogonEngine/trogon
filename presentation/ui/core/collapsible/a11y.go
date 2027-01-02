package collapsible

import "github.com/trogonengine/trogon/presentation/ui/a11y"

// AccessibilityRole returns that of a group: the section around its header
// button and content.
func (*Widget) AccessibilityRole() a11y.Role { return a11y.RoleGroup }

// AccessibilityLabel returns the title.
func (w *Widget) AccessibilityLabel() string { return w.cfg.ResolvedTitle() }

// AccessibilityHint returns nothing.
func (*Widget) AccessibilityHint() string { return "" }

// AccessibilityValue returns nothing.
func (*Widget) AccessibilityValue() string { return "" }

// AccessibilityState returns whether it can be used.
func (w *Widget) AccessibilityState() a11y.State { return a11y.State{Disabled: !w.IsEnabled()} }

// AccessibilityActions returns nil: the header button expands it.
func (*Widget) AccessibilityActions() []a11y.Action { return nil }

// AccessibilityRole returns that of a button.
func (*headerTextWidget) AccessibilityRole() a11y.Role { return a11y.RoleButton }

// AccessibilityLabel returns the title.
func (h *headerTextWidget) AccessibilityLabel() string { return h.owner.cfg.ResolvedTitle() }

// AccessibilityHint returns nothing.
func (*headerTextWidget) AccessibilityHint() string { return "" }

// AccessibilityValue returns nothing.
func (*headerTextWidget) AccessibilityValue() string { return "" }

// AccessibilityState returns whether the section is expanded, has the
// focus and can be used.
func (h *headerTextWidget) AccessibilityState() a11y.State {
	return a11y.State{
		Disabled: !h.owner.IsEnabled(),
		Focused:  h.owner.IsFocused(),
		Expanded: a11y.BoolPtr(h.owner.IsExpanded()),
	}
}

// AccessibilityActions returns what can be done.
func (h *headerTextWidget) AccessibilityActions() []a11y.Action {
	if h.owner.IsExpanded() {
		return []a11y.Action{a11y.ActionCollapse}
	}
	return []a11y.Action{a11y.ActionExpand}
}

// PerformAccessibilityAction expands or collapses the section, as a click
// on the header does.
func (h *headerTextWidget) PerformAccessibilityAction(action a11y.Action) bool {
	w := h.owner
	if !w.IsEnabled() {
		return false
	}
	switch action {
	case a11y.ActionExpand, a11y.ActionCollapse:
		expand := action == a11y.ActionExpand
		if w.IsExpanded() == expand {
			return false
		}
		w.SetExpanded(expand)
		w.MarkNeedsLayout()
		return true
	default:
		return false
	}
}

var (
	_ a11y.Accessible = (*Widget)(nil)
	_ a11y.Accessible = (*headerTextWidget)(nil)
	_ a11y.Performer  = (*headerTextWidget)(nil)
)
