package focus

import "github.com/trogonengine/trogon/presentation/ui/widget"

// Scope sets how a widget's subtree takes part in focus traversal. Register
// one with [Manager.SetScope].
//
// Every scope remembers the widget in it that last had focus. When a
// directional move or [Manager.EnterScope] brings focus into the scope from
// outside, that widget gets focus again if it still can, rather than the
// nearest or first one. Tab and Shift+Tab keep strict tab order, so they
// reach every widget.
//
// The zero Scope groups its subtree without restricting traversal.
type Scope struct {
	// Trap keeps traversal inside the subtree while focus is in it, as a
	// dialog, menu or game screen needs: Tab and Shift+Tab cycle through
	// its widgets, and directional moves stop at its edge. Focus can still
	// leave by a click or [Manager.Focus].
	Trap bool

	// Wrap lets a directional move that finds nothing ahead within the
	// subtree continue from the far end of the same row or column, as menus
	// on a game pad do. The innermost scope around the focused widget that
	// has Wrap set decides, up to the innermost trapping scope.
	Wrap bool
}

// scopeState is a registered scope and its memory.
type scopeState struct {
	Scope
	last widget.Focusable
}

// SetScope makes w's subtree a focus scope, or changes the settings of an
// existing one. Scopes nest: a scope inside another is part of it.
//
// The registration and the scope's memory last until [Manager.RemoveScope],
// even while w is out of the tree, so a screen or panel that is taken out
// and put back returns focus to where it was. Remove scopes that are gone
// for good.
func (m *Manager) SetScope(w widget.Widget, s Scope) {
	if w == nil {
		return
	}
	if st, ok := m.scopes[w]; ok {
		st.Scope = s
		return
	}
	if m.scopes == nil {
		m.scopes = make(map[widget.Widget]*scopeState)
	}
	m.scopes[w] = &scopeState{Scope: s}
	m.remember(m.current())
}

// RemoveScope unregisters the scope at w and forgets its memory.
func (m *Manager) RemoveScope(w widget.Widget) {
	delete(m.scopes, w)
}

// EnterScope moves focus into w's subtree and reports whether a widget in
// it has focus afterwards.
//
// If w is a registered scope whose remembered widget can still take focus,
// that widget gets it. Otherwise the first focusable widget of the subtree
// in tab order does. When focus is already inside, it stays where it is.
// w must be in the tree; it need not be a registered scope.
func (m *Manager) EnterScope(w widget.Widget) bool {
	if w == nil {
		return false
	}
	cur := m.current()
	nodes := m.collect(w)
	target := -1
	for i, n := range nodes {
		if !n.in(w) {
			continue
		}
		if n.f == cur {
			return true
		}
		if target < 0 {
			target = i
		}
	}
	if target < 0 {
		return false
	}
	// Explicit entry must not restore a sibling remembered by an ancestor.
	if st := m.scopes[w]; st != nil && st.last != nil {
		if i := nodeIndex(nodes, st.last); i >= 0 && nodes[i].in(w) {
			target = i
		}
	}
	m.Focus(nodes[target].f)
	i := nodeIndex(nodes, m.focused)
	return i >= 0 && nodes[i].in(w)
}

// remember records f as the last focused widget of every scope holding it.
func (m *Manager) remember(f widget.Focusable) {
	if len(m.scopes) == 0 || f == nil {
		return
	}
	nodes := m.collect(nil)
	if i := nodeIndex(nodes, f); i >= 0 {
		for _, s := range nodes[i].scopes {
			m.scopes[s].last = f
		}
	}
}

// domain returns the indices of the nodes traversal from nodes[from] may
// reach: those in the innermost trapping scope around it, or all of them.
func (m *Manager) domain(nodes []node, from int) []int {
	var trap widget.Widget
	chain := nodes[from].scopes
	for i := len(chain) - 1; i >= 0; i-- {
		if st := m.scopes[chain[i]]; st != nil && st.Trap {
			trap = chain[i]
			break
		}
	}
	return within(nodes, trap)
}

// within returns the indices of the nodes in scope s, or of all nodes if s
// is nil.
func within(nodes []node, s widget.Widget) []int {
	out := make([]int, 0, len(nodes))
	for i, n := range nodes {
		if s == nil || n.in(s) {
			out = append(out, i)
		}
	}
	return out
}

// wrap returns the node a directional move from nodes[from] wraps to when
// nothing lies ahead, or -1. The innermost scope around nodes[from] with
// Wrap set decides, searching outward no further than the innermost
// trapping scope.
func (m *Manager) wrap(nodes []node, from int, dir Direction) int {
	chain := nodes[from].scopes
	for i := len(chain) - 1; i >= 0; i-- {
		st := m.scopes[chain[i]]
		if st != nil && st.Wrap {
			return farthestBehind(nodes, within(nodes, chain[i]), from, dir)
		}
		if st != nil && st.Trap {
			break
		}
	}
	return -1
}

// restore returns the node focus should land on when traversal from
// nodes[from] (-1 for none) picks nodes[target]. If that enters scopes,
// the outermost entered scope whose remembered widget is still in it wins.
func (m *Manager) restore(nodes []node, from, target int) int {
	for _, s := range nodes[target].scopes {
		if from >= 0 && nodes[from].in(s) {
			continue
		}
		st := m.scopes[s]
		if st == nil || st.last == nil {
			continue
		}
		if i := nodeIndex(nodes, st.last); i >= 0 && nodes[i].in(s) {
			return i
		}
	}
	return target
}
