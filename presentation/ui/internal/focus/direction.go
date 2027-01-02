package focus

import (
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Direction is a way to move focus on screen, as arrow keys and a gamepad
// D-pad do.
type Direction uint8

// Directions for [Manager.Move].
const (
	Up Direction = iota + 1
	Down
	Left
	Right
)

// String returns the direction's name.
func (d Direction) String() string {
	switch d {
	case Up:
		return "Up"
	case Down:
		return "Down"
	case Left:
		return "Left"
	case Right:
		return "Right"
	}
	return "Direction(invalid)"
}

// keyDirection maps an arrow key to its direction.
func keyDirection(k event.Key) (Direction, bool) {
	switch k {
	case event.KeyUp:
		return Up, true
	case event.KeyDown:
		return Down, true
	case event.KeyLeft:
		return Left, true
	case event.KeyRight:
		return Right, true
	}
	return 0, false
}

// majorWeight weighs the gap along the direction of travel against the
// sideways offset, as Android's FocusFinder does: a widget close ahead
// beats one further on, even when it sits a little to the side.
const majorWeight = 13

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
func (m *Manager) Move(dir Direction) bool {
	if dir < Up || dir > Right {
		return false
	}
	cur := m.current()
	nodes := m.collect(nil)
	if len(nodes) == 0 {
		return false
	}
	from := nodeIndex(nodes, cur)
	var target int
	switch {
	case from >= 0:
		target = nearest(nodes, m.domain(nodes, from), from, dir)
		if target < 0 {
			target = m.wrap(nodes, from, dir)
		}
		if target < 0 {
			return false
		}
	case dir == Up || dir == Left:
		target = len(nodes) - 1
	default:
		target = 0
	}
	m.Focus(nodes[m.restore(nodes, from, target)].f)
	return m.focused != cur
}

// SetDirectionalNavigation turns arrow-key navigation on or off. It is off
// by default, leaving arrow keys to widgets alone.
//
// When it is on, [Manager.HandleDirectionalKey] moves focus with the arrow
// keys. A window offers it the arrow keys no widget consumed, so a text
// field, slider or list keeps the arrows it uses.
func (m *Manager) SetDirectionalNavigation(enabled bool) {
	m.directional = enabled
}

// DirectionalNavigation reports whether arrow-key navigation is on.
func (m *Manager) DirectionalNavigation() bool {
	return m.directional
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
	if !m.directional || e == nil {
		return false
	}
	dir, ok := keyDirection(e.Key)
	if !ok || e.Modifiers()&(event.ModShift|event.ModCtrl|event.ModAlt|event.ModSuper) != 0 {
		return false
	}
	cur := m.current()
	if cur == nil || m.grabbed(e.Key) || indexOf(collectFocusable(m.root), cur) < 0 {
		return false
	}
	switch e.KeyType {
	case event.KeyPress, event.KeyRepeat:
		m.Move(dir)
	}
	return true
}

// node is a focusable widget with its window-space bounds and the scopes
// that hold it.
type node struct {
	f    widget.Focusable
	rect geometry.Rect

	// scopes lists the scope widgets above f, outermost first; f itself
	// comes last when it is a scope.
	scopes []widget.Widget
}

// in reports whether n lies in scope s.
func (n node) in(s widget.Widget) bool {
	for _, sc := range n.scopes {
		if sc == s {
			return true
		}
	}
	return false
}

// collect lists the focusable widgets of the tree in tab order, as
// [collectFocusable] does, with their bounds in window coordinates and
// the registered scopes holding them. A non-nil extra counts as a scope
// too.
func (m *Manager) collect(extra widget.Widget) []node {
	var nodes []node
	isScope := func(w widget.Widget) bool {
		_, ok := m.scopes[w]
		return ok || w == extra
	}
	var walk func(w widget.Widget, origin geometry.Point, chain []widget.Widget)
	walk = func(w widget.Widget, origin geometry.Point, chain []widget.Widget) {
		if w == nil || !eligible(w) {
			return
		}
		if (len(m.scopes) > 0 || extra != nil) && isScope(w) {
			chain = append(chain[:len(chain):len(chain)], w)
		}
		r := windowBounds(w, origin)
		if f, ok := w.(widget.Focusable); ok && f.IsFocusable() {
			nodes = append(nodes, node{f: f, rect: r, scopes: chain})
		}
		// w's layout bounds are relative to its parent, so its children's
		// are relative to w.
		for _, child := range w.Children() {
			walk(child, r.Min, chain)
		}
	}
	walk(m.root, geometry.Point{}, nil)
	return nodes
}

// eligible reports whether w and its subtree can take focus: it is
// visible and enabled.
func eligible(w widget.Widget) bool {
	if vis, ok := w.(interface{ IsVisible() bool }); ok && !vis.IsVisible() {
		return false
	}
	if en, ok := w.(interface{ IsEnabled() bool }); ok && !en.IsEnabled() {
		return false
	}
	return true
}

// windowBounds returns w's bounds in window coordinates. A widget that has
// been drawn knows them, scroll offsets included. Otherwise its layout
// bounds, which are relative to its parent, are offset by origin.
func windowBounds(w widget.Widget, origin geometry.Point) geometry.Rect {
	type screenBounds interface {
		ScreenBounds() geometry.Rect
		IsScreenOriginValid() bool
	}
	if s, ok := w.(screenBounds); ok && s.IsScreenOriginValid() {
		return s.ScreenBounds()
	}
	if b, ok := w.(interface{ Bounds() geometry.Rect }); ok {
		return b.Bounds().Translate(origin)
	}
	return geometry.FromPointSize(origin, geometry.Size{})
}

// nodeIndex returns the index of f in nodes, or -1.
func nodeIndex(nodes []node, f widget.Focusable) int {
	if f == nil {
		return -1
	}
	for i, n := range nodes {
		if n.f == f {
			return i
		}
	}
	return -1
}

// span is an interval on one axis.
type span struct{ lo, hi float32 }

func (s span) center() float32 { return (s.lo + s.hi) / 2 }

// overlaps reports whether s and o share more than an edge.
func (s span) overlaps(o span) bool { return s.lo < o.hi && o.lo < s.hi }

// axes splits r into its extent along dir (major), oriented so that
// "ahead" is larger, and across it (minor).
func axes(r geometry.Rect, dir Direction) (major, minor span) {
	x, y := span{r.Min.X, r.Max.X}, span{r.Min.Y, r.Max.Y}
	switch dir {
	case Up:
		return span{-y.hi, -y.lo}, x
	case Down:
		return y, x
	case Left:
		return span{-x.hi, -x.lo}, y
	default:
		return x, y
	}
}

// ahead reports whether candidate c lies ahead of source s: both of its
// edges along the direction of travel are past the source's.
func ahead(s, c span) bool {
	return (s.lo < c.lo || s.hi <= c.lo) && s.hi < c.hi
}

// nearest returns the index of the best candidate among nodes[i] for i in
// candidates ahead of nodes[from] in direction dir, or -1.
func nearest(nodes []node, candidates []int, from int, dir Direction) int {
	srcMajor, srcMinor := axes(nodes[from].rect, dir)
	best, bestInBeam, bestScore := -1, false, float32(0)
	for _, i := range candidates {
		if i == from {
			continue
		}
		major, minor := axes(nodes[i].rect, dir)
		if !ahead(srcMajor, major) {
			continue
		}
		inBeam := srcMinor.overlaps(minor)
		gap := max(0, major.lo-srcMajor.hi)
		side := minor.center() - srcMinor.center()
		score := majorWeight*gap*gap + side*side
		if best < 0 || inBeam && !bestInBeam || inBeam == bestInBeam && score < bestScore {
			best, bestInBeam, bestScore = i, inBeam, score
		}
	}
	return best
}

// opposite returns the direction pointing the other way.
func (d Direction) opposite() Direction {
	switch d {
	case Up:
		return Down
	case Down:
		return Up
	case Left:
		return Right
	}
	return Left
}

// farthestBehind returns the index of the candidate furthest behind
// nodes[from] in direction dir within its row or column, or -1. Ties go to
// the smaller sideways offset, then to tab order.
func farthestBehind(nodes []node, candidates []int, from int, dir Direction) int {
	back := dir.opposite()
	srcMajor, srcMinor := axes(nodes[from].rect, back)
	best, bestGap, bestSide := -1, float32(0), float32(0)
	for _, i := range candidates {
		if i == from {
			continue
		}
		major, minor := axes(nodes[i].rect, back)
		if !ahead(srcMajor, major) || !srcMinor.overlaps(minor) {
			continue
		}
		gap := major.lo - srcMajor.hi
		side := abs(minor.center() - srcMinor.center())
		if best < 0 || gap > bestGap || gap == bestGap && side < bestSide {
			best, bestGap, bestSide = i, gap, side
		}
	}
	return best
}

func abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
