package menu

import "github.com/trogonengine/trogon/presentation/ui/a11y"

// AccessibilityRole returns that of a menu bar.
func (*Bar) AccessibilityRole() a11y.Role { return a11y.RoleMenuBar }

// AccessibilityLabel returns "menu bar".
func (b *Bar) AccessibilityLabel() string { return b.A11yLabel() }

// AccessibilityHint returns nothing.
func (*Bar) AccessibilityHint() string { return "" }

// AccessibilityValue returns nothing.
func (*Bar) AccessibilityValue() string { return "" }

// AccessibilityState returns whether it has the focus and can be used.
func (b *Bar) AccessibilityState() a11y.State {
	return a11y.State{Disabled: !b.IsEnabled(), Focused: b.IsFocused()}
}

// AccessibilityActions returns nil: its menus open.
func (*Bar) AccessibilityActions() []a11y.Action { return nil }

// AccessibilityChildren returns an item for each menu, which expands to
// open it. The open menu itself is on the overlay stack.
func (b *Bar) AccessibilityChildren() []a11y.Accessible {
	items := make([]a11y.Accessible, len(b.menus))
	for i, m := range b.menus {
		open := i == b.openIndex
		action := a11y.ActionExpand
		if open {
			action = a11y.ActionCollapse
		}
		items[i] = &a11y.Element{
			Role:    a11y.RoleMenuItem,
			Label:   m.Label,
			State:   a11y.State{Disabled: !b.IsEnabled(), Expanded: a11y.BoolPtr(open), Focused: b.IsFocused() && i == b.hoveredIndex},
			Actions: []a11y.Action{action},
			Perform: func(action a11y.Action) bool { return b.performMenu(i, action) },
		}
	}
	return items
}

// performMenu opens or closes a menu, as a click on its label does. It
// needs the bar to have been drawn.
func (b *Bar) performMenu(i int, action a11y.Action) bool {
	if b.ctx == nil || !b.IsEnabled() || i >= len(b.menus) {
		return false
	}
	switch action {
	case a11y.ActionExpand:
		b.openMenu(b.ctx, i)
		return b.openIndex == i
	case a11y.ActionCollapse:
		if b.openIndex != i {
			return false
		}
		b.closeMenu(b.ctx)
		return true
	default:
		return false
	}
}

// AccessibilityRole returns that of a menu.
func (*menuPanel) AccessibilityRole() a11y.Role { return a11y.RoleMenu }

// AccessibilityLabel returns nothing: the item or bar that opened it has
// the name.
func (*menuPanel) AccessibilityLabel() string { return "" }

// AccessibilityHint returns nothing.
func (*menuPanel) AccessibilityHint() string { return "" }

// AccessibilityValue returns nothing.
func (*menuPanel) AccessibilityValue() string { return "" }

// AccessibilityState returns nothing special.
func (*menuPanel) AccessibilityState() a11y.State { return a11y.State{} }

// AccessibilityActions returns dismiss, which closes it as Escape does.
func (m *menuPanel) AccessibilityActions() []a11y.Action {
	if m.onClose == nil {
		return nil
	}
	return []a11y.Action{a11y.ActionDismiss}
}

// PerformAccessibilityAction closes the menu, as Escape does.
func (m *menuPanel) PerformAccessibilityAction(action a11y.Action) bool {
	if action != a11y.ActionDismiss || m.onClose == nil {
		return false
	}
	m.closeAllSubmenus(m.ctx)
	m.onClose()
	return true
}

// AccessibilityChildren returns the items and separators. An item runs
// its action when clicked; one with a submenu expands, and the open
// submenu is its child. The shortcut is the item's hint.
func (m *menuPanel) AccessibilityChildren() []a11y.Accessible {
	items := make([]a11y.Accessible, len(m.items))
	for i := range m.items {
		item := &m.items[i]
		if item.IsSeparator() {
			items[i] = &a11y.Element{Role: a11y.RoleSeparator}
			continue
		}
		e := &a11y.Element{
			Role:    a11y.RoleMenuItem,
			Label:   item.Label,
			Hint:    item.Shortcut,
			State:   a11y.State{Disabled: item.Disabled, Focused: i == m.highlightedIndex},
			Actions: []a11y.Action{a11y.ActionClick},
			Perform: func(action a11y.Action) bool { return m.performItem(i, action) },
		}
		if item.HasChildren() {
			open := i == m.subMenuIndex && m.subMenuPanel != nil
			e.State.Expanded = a11y.BoolPtr(open)
			e.Actions = []a11y.Action{a11y.ActionExpand}
			if open {
				e.Actions = []a11y.Action{a11y.ActionCollapse}
				e.Children = []a11y.Accessible{m.subMenuPanel}
			}
		}
		items[i] = e
	}
	return items
}

// performItem runs an item, as a click on it does, or opens and closes its
// submenu, as the arrow keys do.
func (m *menuPanel) performItem(i int, action a11y.Action) bool {
	if i >= len(m.items) || m.items[i].Disabled {
		return false
	}
	item := &m.items[i]
	switch action {
	case a11y.ActionClick:
		if item.HasChildren() {
			return false
		}
		m.selectItem(item)
	case a11y.ActionExpand:
		m.highlightedIndex = i
		m.openSubmenu(m.ctx, i)
		m.SetNeedsRedraw(true)
	case a11y.ActionCollapse:
		if m.subMenuIndex != i {
			return false
		}
		m.closeAllSubmenus(m.ctx)
	default:
		return false
	}
	return true
}

var (
	_ a11y.Accessible = (*Bar)(nil)
	_ a11y.Parent     = (*Bar)(nil)
	_ a11y.Accessible = (*menuPanel)(nil)
	_ a11y.Performer  = (*menuPanel)(nil)
	_ a11y.Parent     = (*menuPanel)(nil)
)
