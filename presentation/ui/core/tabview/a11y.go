package tabview

import "github.com/trogonengine/trogon/presentation/ui/a11y"

// AccessibilityRole returns that of a tab list. As in GTK's notebook, the
// tab contents are its children too.
func (*Widget) AccessibilityRole() a11y.Role { return a11y.RoleTabList }

// AccessibilityLabel returns nothing: each tab has a label.
func (*Widget) AccessibilityLabel() string { return "" }

// AccessibilityHint returns nothing.
func (*Widget) AccessibilityHint() string { return "" }

// AccessibilityValue returns the label of the chosen tab.
func (w *Widget) AccessibilityValue() string {
	if i := w.cfg.ResolvedSelected(); i >= 0 && i < len(w.cfg.tabs) {
		return w.cfg.tabs[i].Label
	}
	return ""
}

// AccessibilityState returns whether it has the focus and can be used.
func (w *Widget) AccessibilityState() a11y.State {
	return a11y.State{Disabled: !w.IsEnabled(), Focused: w.IsFocused()}
}

// AccessibilityActions returns nil: the tabs are chosen.
func (*Widget) AccessibilityActions() []a11y.Action { return nil }

// AccessibilityChildren returns the tabs: each can be selected, and closed
// if it is closeable.
func (w *Widget) AccessibilityChildren() []a11y.Accessible {
	selected := w.cfg.ResolvedSelected()
	tabs := make([]a11y.Accessible, len(w.cfg.tabs))
	for i, tab := range w.cfg.tabs {
		disabled := tab.Disabled || !w.IsEnabled()
		actions := []a11y.Action{a11y.ActionSelect}
		if w.cfg.closeable || tab.Closeable {
			actions = append(actions, a11y.ActionDismiss)
		}
		tabs[i] = &a11y.Element{
			Role:    a11y.RoleTab,
			Label:   tab.Label,
			State:   a11y.State{Selected: i == selected, Disabled: disabled},
			Actions: actions,
			Perform: func(action a11y.Action) bool { return w.performTab(i, action) },
		}
	}
	return tabs
}

// performTab selects or closes a tab, as a click on it or its close
// button does.
func (w *Widget) performTab(i int, action a11y.Action) bool {
	if i >= len(w.cfg.tabs) || w.cfg.tabs[i].Disabled || !w.IsEnabled() {
		return false
	}
	switch action {
	case a11y.ActionSelect:
		if i == w.cfg.ResolvedSelected() {
			return false
		}
		w.selectTab(i)
		return true
	case a11y.ActionDismiss:
		if w.cfg.onClose != nil {
			w.cfg.onClose(i)
		}
		w.MarkNeedsLayout()
		return true
	default:
		return false
	}
}

var (
	_ a11y.Accessible = (*Widget)(nil)
	_ a11y.Parent     = (*Widget)(nil)
)
