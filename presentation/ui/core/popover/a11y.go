package popover

import "github.com/trogonengine/trogon/presentation/ui/a11y"

// AccessibilityRole returns that of a button: the popover takes the focus,
// and Enter or a click on the trigger opens its content.
func (*Popover) AccessibilityRole() a11y.Role { return a11y.RoleButton }

// AccessibilityLabel returns the [A11yLabel], or else that of the trigger.
func (p *Popover) AccessibilityLabel() string {
	if p.cfg.a11yLabel != "" {
		return p.cfg.a11yLabel
	}
	if t, ok := p.cfg.trigger.(a11y.Accessible); ok {
		return t.AccessibilityLabel()
	}
	return ""
}

// AccessibilityHint returns nothing.
func (*Popover) AccessibilityHint() string { return "" }

// AccessibilityValue returns nothing.
func (*Popover) AccessibilityValue() string { return "" }

// AccessibilityState returns whether the content is open, and whether it
// has the focus and can be used.
func (p *Popover) AccessibilityState() a11y.State {
	return a11y.State{Disabled: p.cfg.ResolvedDisabled(), Focused: p.IsFocused(), Expanded: a11y.BoolPtr(p.visible)}
}

// AccessibilityActions returns what can be done.
func (p *Popover) AccessibilityActions() []a11y.Action {
	if p.visible {
		return []a11y.Action{a11y.ActionCollapse}
	}
	return []a11y.Action{a11y.ActionExpand}
}

// PerformAccessibilityAction opens or closes the content, as Enter does. It
// needs the popover to have been drawn.
func (p *Popover) PerformAccessibilityAction(action a11y.Action) bool {
	if p.ctx == nil || p.cfg.ResolvedDisabled() || !p.IsEnabled() {
		return false
	}
	switch action {
	case a11y.ActionExpand:
		p.Show(p.ctx)
		return p.visible
	case a11y.ActionCollapse:
		if !p.visible {
			return false
		}
		p.hide(p.ctx)
		return true
	default:
		return false
	}
}

// AccessibilityRole returns that of a dialog, one that is not modal.
func (*overlayContent) AccessibilityRole() a11y.Role { return a11y.RoleDialog }

// AccessibilityLabel returns that of the popover.
func (oc *overlayContent) AccessibilityLabel() string {
	if oc.popover == nil {
		return ""
	}
	return oc.popover.AccessibilityLabel()
}

// AccessibilityHint returns nothing.
func (*overlayContent) AccessibilityHint() string { return "" }

// AccessibilityValue returns nothing.
func (*overlayContent) AccessibilityValue() string { return "" }

// AccessibilityState returns nothing special: it is not modal.
func (*overlayContent) AccessibilityState() a11y.State { return a11y.State{} }

// AccessibilityActions returns dismiss.
func (oc *overlayContent) AccessibilityActions() []a11y.Action {
	if oc.popover == nil {
		return nil
	}
	return []a11y.Action{a11y.ActionDismiss}
}

// PerformAccessibilityAction closes the content, as Escape does.
func (oc *overlayContent) PerformAccessibilityAction(action a11y.Action) bool {
	p := oc.popover
	if action != a11y.ActionDismiss || p == nil || p.ctx == nil || p.overlayWidget != oc {
		return false
	}
	p.hide(p.ctx)
	return true
}

// AccessibilityRole returns that of a group: the trigger, which the
// tooltip describes.
func (*Tooltip) AccessibilityRole() a11y.Role { return a11y.RoleGroup }

// AccessibilityLabel returns nothing: the trigger has the name.
func (*Tooltip) AccessibilityLabel() string { return "" }

// AccessibilityHint returns the tooltip text, which describes the trigger
// also while it is hidden.
func (t *Tooltip) AccessibilityHint() string { return t.cfg.tooltipText }

// AccessibilityValue returns nothing.
func (*Tooltip) AccessibilityValue() string { return "" }

// AccessibilityState returns whether it can be used.
func (t *Tooltip) AccessibilityState() a11y.State {
	return a11y.State{Disabled: t.cfg.ResolvedDisabled()}
}

// AccessibilityActions returns nil.
func (*Tooltip) AccessibilityActions() []a11y.Action { return nil }

// AccessibilityRole returns that of a tooltip.
func (*tooltipOverlay) AccessibilityRole() a11y.Role { return a11y.RoleTooltip }

// AccessibilityLabel returns the text.
func (o *tooltipOverlay) AccessibilityLabel() string { return o.text }

// AccessibilityHint returns nothing.
func (*tooltipOverlay) AccessibilityHint() string { return "" }

// AccessibilityValue returns nothing.
func (*tooltipOverlay) AccessibilityValue() string { return "" }

// AccessibilityState returns nothing special.
func (*tooltipOverlay) AccessibilityState() a11y.State { return a11y.State{} }

// AccessibilityActions returns nil: it hides when the pointer leaves.
func (*tooltipOverlay) AccessibilityActions() []a11y.Action { return nil }

var (
	_ a11y.Accessible = (*Popover)(nil)
	_ a11y.Performer  = (*Popover)(nil)
	_ a11y.Accessible = (*overlayContent)(nil)
	_ a11y.Performer  = (*overlayContent)(nil)
	_ a11y.Accessible = (*Tooltip)(nil)
	_ a11y.Accessible = (*tooltipOverlay)(nil)
)
