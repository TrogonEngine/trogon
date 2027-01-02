package radio

import "github.com/trogonengine/trogon/presentation/ui/a11y"

// AccessibilityRole returns that of a group of radio buttons.
func (*Group) AccessibilityRole() a11y.Role { return a11y.RoleRadioGroup }

// AccessibilityLabel returns the [GroupA11yLabel].
func (g *Group) AccessibilityLabel() string { return g.cfg.a11yLabel }

// AccessibilityHint returns nothing.
func (*Group) AccessibilityHint() string { return "" }

// AccessibilityValue returns the label of the chosen item.
func (g *Group) AccessibilityValue() string {
	value := g.Selected()
	g.mu.RLock()
	defer g.mu.RUnlock()
	for _, it := range g.items {
		if it.value == value {
			return it.label
		}
	}
	return ""
}

// AccessibilityState returns whether it can be used.
func (g *Group) AccessibilityState() a11y.State {
	return a11y.State{Disabled: g.cfg.ResolvedDisabled()}
}

// AccessibilityActions returns nil: the items are chosen.
func (*Group) AccessibilityActions() []a11y.Action { return nil }

// AccessibilityRole returns that of a radio button.
func (*Item) AccessibilityRole() a11y.Role { return a11y.RoleRadio }

// AccessibilityLabel returns the label.
func (it *Item) AccessibilityLabel() string { return it.label }

// AccessibilityHint returns nothing.
func (*Item) AccessibilityHint() string { return "" }

// AccessibilityValue returns nothing, as the state says it.
func (*Item) AccessibilityValue() string { return "" }

// AccessibilityState returns whether it is chosen and can be used.
func (it *Item) AccessibilityState() a11y.State {
	st := a11y.State{Disabled: it.group.cfg.ResolvedDisabled(), Focused: it.IsFocused()}
	if it.group.isSelected(it.value) {
		st.Checked = a11y.CheckedTrue
	}
	return st
}

// AccessibilityActions returns what can be done.
func (*Item) AccessibilityActions() []a11y.Action { return []a11y.Action{a11y.ActionClick} }

// PerformAccessibilityAction chooses the item, as a click does.
func (it *Item) PerformAccessibilityAction(action a11y.Action) bool {
	if action != a11y.ActionClick || it.group.cfg.ResolvedDisabled() || !it.IsEnabled() {
		return false
	}
	it.SetNeedsRedraw(true)
	if prev := it.group.selectValue(it.value); prev != nil {
		prev.SetNeedsRedraw(true)
	}
	return true
}

var (
	_ a11y.Accessible = (*Group)(nil)
	_ a11y.Accessible = (*Item)(nil)
	_ a11y.Performer  = (*Item)(nil)
)
