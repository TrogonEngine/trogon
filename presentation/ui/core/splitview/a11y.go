package splitview

import "github.com/trogonengine/trogon/presentation/ui/a11y"

// a11yStep is how far one increment moves the divider, as a share of the
// space.
const a11yStep float32 = 0.05

// AccessibilityRole returns that of a group: the two panels and the
// divider between them.
func (*Widget) AccessibilityRole() a11y.Role { return a11y.RoleGroup }

// AccessibilityLabel returns nothing.
func (*Widget) AccessibilityLabel() string { return "" }

// AccessibilityHint returns nothing.
func (*Widget) AccessibilityHint() string { return "" }

// AccessibilityValue returns nothing: the divider holds the position.
func (*Widget) AccessibilityValue() string { return "" }

// AccessibilityState returns whether it can be used.
func (w *Widget) AccessibilityState() a11y.State { return a11y.State{Disabled: !w.IsEnabled()} }

// AccessibilityActions returns nil: the divider moves.
func (*Widget) AccessibilityActions() []a11y.Action { return nil }

// AccessibilityChildren returns the divider. Its value is the share of the
// first panel in percent; it moves by 5, and if [CollapsibleOpt] is set it
// collapses and restores the first panel.
func (w *Widget) AccessibilityChildren() []a11y.Accessible {
	label := "Vertical divider"
	if w.cfg.orientation == Vertical {
		label = "Horizontal divider"
	}
	divider := &a11y.Element{
		Role:  a11y.RoleSeparator,
		Label: label,
		State: a11y.State{
			Disabled: !w.IsEnabled(),
			ValueMin: a11y.Float64Ptr(0),
			ValueMax: a11y.Float64Ptr(100),
			ValueNow: a11y.Float64Ptr(float64(w.effectiveRatio()) * 100),
		},
		Actions: []a11y.Action{a11y.ActionIncrement, a11y.ActionDecrement},
		Perform: w.performDivider,
	}
	if w.cfg.collapsible {
		divider.State.Expanded = a11y.BoolPtr(!w.collapsed)
		if w.collapsed {
			divider.Actions = append(divider.Actions, a11y.ActionExpand)
		} else {
			divider.Actions = append(divider.Actions, a11y.ActionCollapse)
		}
	}
	return []a11y.Accessible{divider}
}

// performDivider moves the divider, as a drag does, or collapses and
// restores the first panel, as a double click does.
func (w *Widget) performDivider(action a11y.Action) bool {
	if !w.IsEnabled() {
		return false
	}
	before, collapsed := w.effectiveRatio(), w.collapsed
	switch action {
	case a11y.ActionIncrement, a11y.ActionDecrement:
		step := a11yStep
		if action == a11y.ActionDecrement {
			step = -step
		}
		ratio := before + step
		if b := w.Bounds(); !b.IsEmpty() {
			space := b.Width()
			if w.cfg.orientation == Vertical {
				space = b.Height()
			}
			ratio = w.clampRatioToConstraints(ratio, space-w.cfg.resolvedDividerWidth())
		}
		if w.collapsed && ratio > 0 {
			w.collapsed = false
		}
		w.setRatio(ratio)
	case a11y.ActionExpand, a11y.ActionCollapse:
		if w.collapsed == (action == a11y.ActionCollapse) {
			return false
		}
		w.toggleCollapse()
	default:
		return false
	}
	if w.effectiveRatio() == before && w.collapsed == collapsed {
		return false
	}
	w.MarkNeedsLayout()
	return true
}

var (
	_ a11y.Accessible = (*Widget)(nil)
	_ a11y.Parent     = (*Widget)(nil)
)
