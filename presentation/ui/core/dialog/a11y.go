package dialog

import (
	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// The overlay surface is what a screen reader reads while the dialog is
// open. It is modal: it takes all keys, and Tab moves between its buttons.

// AccessibilityRole returns that of a dialog.
func (*surfaceWidget) AccessibilityRole() a11y.Role { return a11y.RoleDialog }

// AccessibilityLabel returns the title.
func (s *surfaceWidget) AccessibilityLabel() string { return s.dialog.cfg.ResolvedTitle() }

// AccessibilityHint returns nothing.
func (*surfaceWidget) AccessibilityHint() string { return "" }

// AccessibilityValue returns nothing.
func (*surfaceWidget) AccessibilityValue() string { return "" }

// AccessibilityState returns that it is modal.
func (*surfaceWidget) AccessibilityState() a11y.State { return a11y.State{Modal: true} }

// AccessibilityActions returns dismiss, if a click outside or Escape
// closes the dialog.
func (s *surfaceWidget) AccessibilityActions() []a11y.Action {
	if s.dialog.cfg.dismissible || s.dialog.cfg.escToClose {
		return []a11y.Action{a11y.ActionDismiss}
	}
	return nil
}

// PerformAccessibilityAction closes the dialog, as Escape does.
func (s *surfaceWidget) PerformAccessibilityAction(action a11y.Action) bool {
	if action != a11y.ActionDismiss || !s.dialog.visible || len(s.AccessibilityActions()) == 0 {
		return false
	}
	s.dialog.doClose(s.ctx)
	return true
}

// AccessibilityChildren returns the content, if it is accessible, and the
// action buttons. The focused button is the one Enter presses.
func (s *surfaceWidget) AccessibilityChildren() []a11y.Accessible {
	d := s.dialog
	children := make([]a11y.Accessible, 0, len(d.cfg.actions)+1)
	if content, ok := d.cfg.content.(a11y.Accessible); ok {
		children = append(children, content)
	}
	for i, action := range d.cfg.actions {
		children = append(children, &a11y.Element{
			Role:    a11y.RoleButton,
			Label:   action.Label,
			State:   a11y.State{Focused: i == s.focusIndex},
			Actions: []a11y.Action{a11y.ActionClick},
			Perform: func(a11y.Action) bool { return s.press(i) },
		})
	}
	return children
}

// press runs the action at index i and closes the dialog, as a click on
// its button does.
func (s *surfaceWidget) press(i int) bool {
	d := s.dialog
	if !d.visible || i >= len(d.cfg.actions) {
		return false
	}
	if onClick := d.cfg.actions[i].OnClick; onClick != nil {
		onClick()
	}
	d.doClose(s.ctx)
	return true
}

var (
	_ a11y.Accessible = (*surfaceWidget)(nil)
	_ a11y.Performer  = (*surfaceWidget)(nil)
	_ a11y.Parent     = (*surfaceWidget)(nil)
	_ widget.Widget   = (*surfaceWidget)(nil)
)
