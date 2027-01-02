package focus

import (
	ifocus "github.com/trogonengine/trogon/presentation/ui/internal/focus"

	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Scope sets how a widget's subtree takes part in focus traversal. Register
// one with [Manager.SetScope].
//
// Every scope remembers the widget in it that last had focus. When a
// directional move or [Manager.EnterScope] brings focus into the scope from
// outside, that widget gets focus again if it still can, rather than the
// nearest or first one. Tab and Shift+Tab keep strict tab order, so they
// reach every widget.
//
// The zero Scope groups its subtree without restricting traversal. Its
// fields:
//
//   - Trap keeps traversal inside the subtree while focus is in it, as a
//     dialog, menu or game screen needs: Tab and Shift+Tab cycle through
//     its widgets, and directional moves stop at its edge. Focus can still
//     leave by a click or [Manager.Focus].
//   - Wrap lets a directional move that finds nothing ahead within the
//     subtree continue from the far end of the same row or column, as game
//     menus do. The innermost scope around the focused widget that has Wrap
//     set decides, up to the innermost trapping scope.
type Scope = ifocus.Scope

// SetScope makes w's subtree a focus scope, or changes the settings of an
// existing one. Scopes nest: a scope inside another is part of it.
//
// The registration and the scope's memory last until [Manager.RemoveScope],
// even while w is out of the tree, so a screen or panel that is taken out
// and put back returns focus to where it was. Remove scopes that are gone
// for good.
//
// Example:
//
//	fm.SetScope(dialogBody, focus.Scope{Trap: true})
//	fm.EnterScope(dialogBody)
func (m *Manager) SetScope(w widget.Widget, s Scope) {
	m.impl.SetScope(w, s)
}

// RemoveScope unregisters the scope at w and forgets its memory.
func (m *Manager) RemoveScope(w widget.Widget) {
	m.impl.RemoveScope(w)
}

// EnterScope moves focus into w's subtree and reports whether a widget in
// it has focus afterwards.
//
// If w is a registered scope whose remembered widget can still take focus,
// that widget gets it. Otherwise the first focusable widget of the subtree
// in tab order does. When focus is already inside, it stays where it is.
// w must be in the tree; it need not be a registered scope.
func (m *Manager) EnterScope(w widget.Widget) bool {
	return m.impl.EnterScope(w)
}
