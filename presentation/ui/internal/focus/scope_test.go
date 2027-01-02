package focus

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// group returns a non-focusable container at x, 0 holding children.
func group(id string, x float32, children ...*mockWidget) *mockWidget {
	g := newMockWidget(id, false)
	g.SetBounds(geometry.NewRect(x, 0, 500, 500))
	for _, c := range children {
		g.addChild(c)
	}
	return g
}

// expectFocus checks which widget has focus.
func expectFocus(t *testing.T, m *Manager, what string, want string) {
	t.Helper()
	if got := focusedID(m); got != want {
		t.Fatalf("%s: focus %s, want %s", what, got, want)
	}
}

// Tab and Shift+Tab cycle inside a trapping scope.
func TestScope_TrapTab(t *testing.T) {
	a := placed("a", 0, 0, 10, 10)
	b := placed("b", 0, 0, 10, 10)
	c := placed("c", 0, 20, 10, 10)
	dialog := group("dialog", 100, b, c)
	d := placed("d", 0, 100, 10, 10)
	root := tree(a, dialog, d)
	m := New(root)
	m.SetScope(dialog, Scope{Trap: true})

	m.Focus(a)
	m.Next()
	expectFocus(t, m, "Tab from a enters the dialog in order", "b")
	m.Next()
	expectFocus(t, m, "Tab", "c")
	m.Next()
	expectFocus(t, m, "Tab wraps inside the trap", "b")
	m.Previous()
	expectFocus(t, m, "Shift+Tab wraps inside the trap", "c")

	// Without the trap, Tab leaves.
	m.SetScope(dialog, Scope{})
	m.Next()
	expectFocus(t, m, "Tab after untrapping", "d")
}

// Directional moves stop at a trap's edge.
func TestScope_TrapDirectional(t *testing.T) {
	outside := placed("outside", 0, 0, 10, 10)
	in1 := placed("in1", 0, 0, 10, 10)
	in2 := placed("in2", 0, 20, 10, 10)
	dialog := group("dialog", 100, in1, in2)
	m := New(tree(outside, dialog))
	m.SetScope(dialog, Scope{Trap: true})
	m.Focus(in1)

	if m.Move(Left) {
		t.Fatalf("Move(Left) escaped the trap to %s", focusedID(m))
	}
	if !m.Move(Down) {
		t.Fatal("Move(Down) inside the trap failed")
	}
	expectFocus(t, m, "Down inside the trap", "in2")
}

// A move into a scope from outside lands on the widget it remembers.
func TestScope_RestoreOnReentry(t *testing.T) {
	p1 := placed("p1", 0, 0, 10, 10)
	p2 := placed("p2", 0, 20, 10, 10)
	panel := group("panel", 0, p1, p2)
	r := placed("r", 100, 0, 10, 10) // level with p1
	m := New(tree(panel, r))
	m.SetScope(panel, Scope{})

	m.Focus(p2)
	m.Move(Right)
	expectFocus(t, m, "Right out of the panel", "r")
	m.Move(Left)
	expectFocus(t, m, "Left back into the panel restores p2", "p2")

	// Without memory, the geometric choice stands.
	m.RemoveScope(panel)
	m.Focus(r)
	m.SetScope(panel, Scope{})
	m.Move(Left)
	expectFocus(t, m, "Left into a fresh scope", "p1")

	// A remembered widget that can no longer take focus is skipped.
	m.Focus(p2)
	m.Focus(r)
	p2.SetEnabled(false)
	m.Move(Left)
	expectFocus(t, m, "Left with the remembered widget disabled", "p1")
}

// Nested scopes: the inner one remembers its own widget, an outer trap
// bounds Tab, and an inner trap bounds it further.
func TestScope_Nested(t *testing.T) {
	x := placed("x", 0, 0, 10, 10)
	y := placed("y", 0, 0, 10, 10)
	z := placed("z", 0, 20, 10, 10)
	inner := group("inner", 100, y, z)
	outer := group("outer", 0, x)
	outer.addChild(inner)
	o := placed("o", 0, 600, 10, 10)
	m := New(tree(outer, o))
	m.SetScope(outer, Scope{Trap: true})
	m.SetScope(inner, Scope{})

	m.Focus(y)
	m.Next()
	expectFocus(t, m, "Tab in inner", "z")
	m.Next()
	expectFocus(t, m, "Tab wraps within the outer trap", "x")
	m.Move(Right)
	expectFocus(t, m, "Right into inner restores z", "z")
	if m.Move(Down) {
		t.Fatalf("Move(Down) left the outer trap for %s", focusedID(m))
	}

	// An inner trap bounds traversal to itself.
	m.SetScope(inner, Scope{Trap: true})
	m.Next()
	expectFocus(t, m, "Tab wraps within the inner trap", "y")
	if m.Move(Left) {
		t.Fatalf("Move(Left) left the inner trap for %s", focusedID(m))
	}

	// Entering the outer scope from outside restores its memory, which is
	// inside the inner scope.
	m.SetScope(outer, Scope{})
	m.Focus(o)
	if !m.EnterScope(outer) {
		t.Fatal("EnterScope(outer) failed")
	}
	expectFocus(t, m, "EnterScope(outer)", "y")
}

// A scope with Wrap continues from the far end of the row or column.
func TestScope_Wrap(t *testing.T) {
	m1 := placed("m1", 0, 0, 10, 10)
	m2 := placed("m2", 0, 20, 10, 10)
	m3 := placed("m3", 0, 40, 10, 10)
	side := placed("side", 100, 40, 10, 10) // same row as m3, not column
	menu := group("menu", 0, m1, m2, m3)
	root := tree(menu, side)
	m := New(root)
	m.SetScope(menu, Scope{Wrap: true})

	m.Focus(m3)
	if !m.Move(Down) {
		t.Fatal("Move(Down) did not wrap")
	}
	expectFocus(t, m, "Down from the bottom wraps", "m1")
	m.Move(Up)
	expectFocus(t, m, "Up from the top wraps", "m3")
	if m.Move(Left) {
		t.Fatalf("Move(Left) with nothing in the row moved to %s", focusedID(m))
	}

	// Wrap on the root applies to widgets in no other scope.
	m.SetScope(root, Scope{Wrap: true})
	m.Focus(side)
	m.Move(Right)
	expectFocus(t, m, "Right from side wraps to the far end of its row", "m3")

	// A trap without Wrap stops the search for a wrapping scope.
	m.SetScope(menu, Scope{Trap: true})
	if m.Move(Down) {
		t.Fatalf("Move(Down) wrapped through a trap to %s", focusedID(m))
	}
}

// Wrap picks the farthest widget behind; ties go to the smaller offset.
func TestScope_WrapTieBreak(t *testing.T) {
	src := placed("src", 20, 100, 20, 10)
	nearer := placed("nearer", 0, 50, 20, 10)
	farLeft := placed("farLeft", 0, 0, 25, 10)
	farCentered := placed("farCentered", 20, 0, 20, 10)
	root := tree(farLeft, farCentered, nearer, src)
	m := New(root)
	m.SetScope(root, Scope{Wrap: true})
	m.Focus(src)
	m.Move(Down)
	expectFocus(t, m, "Down wraps", "farCentered")
}

func TestEnterScope(t *testing.T) {
	a := placed("a", 0, 0, 10, 10)
	b := placed("b", 0, 20, 10, 10)
	screen := group("screen", 0, a, b)
	other := placed("other", 100, 0, 10, 10)
	root := tree(screen, other)
	m := New(root)

	if m.EnterScope(nil) {
		t.Error("EnterScope(nil) reported focus")
	}
	if !m.EnterScope(screen) {
		t.Fatal("EnterScope of an unregistered subtree failed")
	}
	expectFocus(t, m, "EnterScope without memory", "a")

	m.SetScope(screen, Scope{})
	m.Focus(b)
	m.Focus(other)
	if !m.EnterScope(screen) {
		t.Fatal("EnterScope failed")
	}
	expectFocus(t, m, "EnterScope restores", "b")

	m.Focus(a)
	if !m.EnterScope(screen) {
		t.Fatal("EnterScope with focus inside failed")
	}
	expectFocus(t, m, "EnterScope with focus inside", "a")

	empty := group("empty", 0)
	if m.EnterScope(empty) {
		t.Error("EnterScope of a subtree outside the tree reported focus")
	}
	root.addChild(empty)
	if m.EnterScope(empty) {
		t.Error("EnterScope of a subtree without focusable widgets reported focus")
	}
}

// A scope keeps its memory while it is out of the tree, as a game screen
// popped and pushed again does.
func TestScope_MemoryOutlivesRemoval(t *testing.T) {
	s1 := placed("s1", 0, 0, 10, 10)
	s2 := placed("s2", 0, 20, 10, 10)
	screen := group("screen", 0, s1, s2)
	options := placed("options", 0, 0, 10, 10)
	withScreen := tree(screen)
	withOptions := tree(options)
	m := New(withScreen)
	m.SetScope(screen, Scope{Trap: true})
	m.Focus(s2)

	m.SetRoot(withOptions)
	m.Focus(options)
	m.SetRoot(withScreen)
	if !m.EnterScope(screen) {
		t.Fatal("EnterScope failed")
	}
	expectFocus(t, m, "EnterScope after the screen came back", "s2")

	// RemoveScope forgets.
	m.RemoveScope(screen)
	m.Blur()
	m.SetScope(screen, Scope{})
	m.EnterScope(screen)
	expectFocus(t, m, "EnterScope after RemoveScope", "s1")
	m.SetScope(nil, Scope{Trap: true}) // ignored
}

// SetScope picks up focus already inside the subtree.
func TestSetScope_RemembersCurrentFocus(t *testing.T) {
	a := placed("a", 0, 0, 10, 10)
	b := placed("b", 0, 20, 10, 10)
	panel := group("panel", 0, a, b)
	other := placed("other", 100, 0, 10, 10)
	m := New(tree(panel, other))
	m.Focus(b)
	m.SetScope(panel, Scope{})
	m.Focus(other)
	m.EnterScope(panel)
	expectFocus(t, m, "EnterScope", "b")
}

// A context-bound manager remembers focus set through the context, such as
// by a click.
func TestScope_RemembersContextFocus(t *testing.T) {
	a := placed("a", 0, 0, 10, 10)
	b := placed("b", 0, 20, 10, 10)
	panel := group("panel", 0, a, b)
	r := placed("r", 100, 0, 10, 10)
	ctx := widget.NewContext()
	m := NewForContext(ctx)
	m.SetRoot(tree(panel, r))
	m.SetScope(panel, Scope{})

	ctx.RequestFocus(b) // a click
	m.Move(Right)
	expectFocus(t, m, "Right from b", "r")
	m.Move(Left)
	expectFocus(t, m, "Left restores the clicked widget", "b")

	m.Focus(a)
	m.Focus(r)
	m.EnterScope(panel)
	expectFocus(t, m, "EnterScope through the context", "a")
	if ctx.FocusedWidget() != a {
		t.Error("context focus did not follow EnterScope")
	}
}

// With nothing focused, Tab starts at the first widget in the tree even
// when scopes exist.
func TestScope_TabFromNothing(t *testing.T) {
	a := placed("a", 0, 0, 10, 10)
	b := placed("b", 0, 20, 10, 10)
	dialog := group("dialog", 0, b)
	m := New(tree(a, dialog))
	m.SetScope(dialog, Scope{Trap: true})
	m.Next()
	expectFocus(t, m, "Tab", "a")
	m.Blur()
	m.Previous()
	expectFocus(t, m, "Shift+Tab", "b")
}

func TestEnterNestedScope(t *testing.T) {
	a, b := placed("outside", 0, 0, 10, 10), placed("inside", 0, 0, 10, 10)
	dialog := group("dialog", 100, b)
	parent := group("screen", 0, a, dialog)
	m := New(tree(parent))
	m.SetScope(parent, Scope{})
	m.SetScope(dialog, Scope{Trap: true})
	m.Focus(a)
	m.EnterScope(dialog)
	expectFocus(t, m, "dialog", "inside")
}
