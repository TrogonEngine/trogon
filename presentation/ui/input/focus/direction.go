package focus

import (
	ifocus "github.com/trogonengine/trogon/presentation/ui/internal/focus"

	"github.com/trogonengine/trogon/presentation/ui/input/event"
)

// Direction is a way to move focus on screen, as arrow keys and a gamepad
// D-pad do. See [Manager.Move].
type Direction = ifocus.Direction

// Directions for [Manager.Move].
const (
	Up    = ifocus.Up
	Down  = ifocus.Down
	Left  = ifocus.Left
	Right = ifocus.Right
)

// Move moves focus to the focusable widget nearest to the focused one in
// direction dir, and reports whether focus changed.
//
// A candidate must lie ahead: both its leading and trailing edges are past
// the focused widget's in that direction. Candidates that overlap the
// focused widget across the direction of travel (the same row for Left and
// Right, the same column for Up and Down) win over the rest. Among those,
// the nearest wins, measuring the gap to the candidate's near edge and,
// with less weight, the sideways offset between centers. Equal scores go
// to the widget first in tab order.
//
// When nothing ahead qualifies, focus stays put, unless a scope with Wrap
// set continues from the far end of the row or column (see [Scope]).
// Inside a trapping scope, only the scope's widgets are candidates. A move
// into a scope from outside lands on the widget the scope remembers, if
// any. With nothing focused, Move focuses the first widget in tab order,
// or the last for Up and Left.
//
// Positions are window coordinates: a widget's screen bounds once it has
// been drawn, otherwise its layout bounds offset by its ancestors'.
//
// A gamepad host calls Move for D-pad presses:
//
//	case padUp:
//	    fm.Move(focus.Up)
func (m *Manager) Move(dir Direction) bool {
	return m.impl.Move(dir)
}

// SetDirectionalNavigation turns arrow-key navigation on or off. It is off
// by default, leaving arrow keys to widgets alone.
//
// When it is on, [Manager.HandleDirectionalKey] moves focus with the arrow
// keys. A window offers it the arrow keys no widget consumed, so a text
// field, slider or list keeps the arrows it uses.
func (m *Manager) SetDirectionalNavigation(enabled bool) {
	m.impl.SetDirectionalNavigation(enabled)
}

// DirectionalNavigation reports whether arrow-key navigation is on.
func (m *Manager) DirectionalNavigation() bool {
	return m.impl.DirectionalNavigation()
}

// HandleDirectionalKey moves focus for an arrow key and reports whether it
// consumed the event.
//
// It acts only while directional navigation is on (see
// [Manager.SetDirectionalNavigation]), a widget in the tree has focus, the
// key carries no Shift, Ctrl, Alt or Super modifier, and the focused
// widget does not grab the key (see [widget.KeyGrabber]). Press and repeat
// move focus with [Manager.Move]; release is consumed without moving. At
// an edge the key is still consumed, so it does not fall through to
// whatever the host would do with an unconsumed arrow key.
//
// Call it with arrow keys the widget tree did not consume.
func (m *Manager) HandleDirectionalKey(e *event.KeyEvent) bool {
	return m.impl.HandleDirectionalKey(e)
}
