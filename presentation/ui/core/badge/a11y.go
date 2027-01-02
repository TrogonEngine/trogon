package badge

import "github.com/trogonengine/trogon/presentation/ui/a11y"

// AccessibilityRole returns that of a badge.
func (*Widget) AccessibilityRole() a11y.Role { return a11y.RoleBadge }

// AccessibilityLabel returns the [A11yLabel].
func (w *Widget) AccessibilityLabel() string { return w.cfg.a11yLabel }

// AccessibilityHint returns nothing.
func (*Widget) AccessibilityHint() string { return "" }

// AccessibilityValue returns the count as shown, such as "99+". A dot has
// none.
func (w *Widget) AccessibilityValue() string { return w.label() }

// AccessibilityState returns whether it shows anything and is used.
func (w *Widget) AccessibilityState() a11y.State {
	return a11y.State{Disabled: w.cfg.ResolvedDisabled(), Hidden: w.IsHidden()}
}

// AccessibilityActions returns nil: it only shows a count.
func (*Widget) AccessibilityActions() []a11y.Action { return nil }

var _ a11y.Accessible = (*Widget)(nil)
