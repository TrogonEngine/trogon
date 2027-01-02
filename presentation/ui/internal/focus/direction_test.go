package focus

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// placed returns a focusable mock widget with layout bounds x, y, w, h.
func placed(id string, x, y, w, h float32) *mockWidget {
	m := newMockWidget(id, true)
	m.SetBounds(geometry.NewRect(x, y, w, h))
	return m
}

// tree returns a non-focusable root holding children.
func tree(children ...*mockWidget) *mockWidget {
	root := newMockWidget("root", false)
	root.SetBounds(geometry.NewRect(0, 0, 1000, 1000))
	for _, c := range children {
		root.addChild(c)
	}
	return root
}

func focusedID(m *Manager) string {
	if w, ok := m.Focused().(*mockWidget); ok {
		return w.ID()
	}
	return "<none>"
}

// A 3x3 grid of 40x20 cells with 10px gaps.
func grid() (*mockWidget, map[string]*mockWidget) {
	cells := map[string]*mockWidget{}
	list := make([]*mockWidget, 0, 9)
	for r, row := range []string{"a", "b", "c"} {
		for c := range 3 {
			id := row + string(rune('1'+c))
			w := placed(id, float32(c*50), float32(r*30), 40, 20)
			cells[id] = w
			list = append(list, w)
		}
	}
	return tree(list...), cells
}

func TestMove_Grid(t *testing.T) {
	root, cells := grid()
	m := New(root)
	m.Focus(cells["b2"])

	steps := []struct {
		dir  Direction
		want string
		ok   bool
	}{
		{Up, "a2", true},
		{Up, "a2", false}, // top edge: stays
		{Right, "a3", true},
		{Right, "a3", false},
		{Down, "b3", true},
		{Down, "c3", true},
		{Down, "c3", false},
		{Left, "c2", true},
		{Left, "c1", true},
		{Left, "c1", false},
		{Up, "b1", true},
	}
	for i, s := range steps {
		got := m.Move(s.dir)
		if got != s.ok || focusedID(m) != s.want {
			t.Fatalf("step %d Move(%v) = %v, focus %s; want %v, focus %s",
				i, s.dir, got, focusedID(m), s.ok, s.want)
		}
	}
}

// A candidate in the same column beats a closer one beside it.
func TestMove_BeamWins(t *testing.T) {
	src := placed("src", 0, 0, 10, 10)
	far := placed("far", 0, 200, 10, 10)
	near := placed("near", 20, 15, 10, 10)
	m := New(tree(src, near, far))
	m.Focus(src)
	if !m.Move(Down) || focusedID(m) != "far" {
		t.Errorf("Move(Down) focused %s, want far (in the same column)", focusedID(m))
	}
}

// Without a candidate in the beam, the gap along the direction of travel
// counts most: the next row wins over a closer widget further down. Within
// a row, the smaller sideways offset wins.
func TestMove_OutOfBeam(t *testing.T) {
	src := placed("src", 0, 0, 10, 10)
	nextRowFar := placed("nextRowFar", 100, 12, 10, 10)
	nextRowNear := placed("nextRowNear", 50, 12, 10, 10)
	further := placed("further", 20, 40, 10, 10)
	m := New(tree(src, further, nextRowFar, nextRowNear))
	m.Focus(src)
	m.Move(Down)
	if focusedID(m) != "nextRowNear" {
		t.Errorf("Move(Down) focused %s, want nextRowNear", focusedID(m))
	}
}

// The gap along the direction of travel outweighs the sideways offset.
func TestMove_GapOutweighsOffset(t *testing.T) {
	src := placed("src", 0, 0, 100, 10)
	straight := placed("straight", 40, 100, 20, 10) // centered, far
	beside := placed("beside", 80, 30, 20, 10)      // off-center, near
	m := New(tree(src, straight, beside))
	m.Focus(src)
	m.Move(Down)
	if focusedID(m) != "beside" {
		t.Errorf("Move(Down) focused %s, want beside", focusedID(m))
	}
}

// Equal scores go to the widget first in tab order.
func TestMove_TieGoesToTabOrder(t *testing.T) {
	for _, tc := range []struct {
		name  string
		order []string
		want  string
	}{
		{"left first", []string{"left", "right"}, "left"},
		{"right first", []string{"right", "left"}, "right"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := placed("src", 40, 0, 20, 10)
			ws := map[string]*mockWidget{
				"left":  placed("left", 0, 20, 50, 10),
				"right": placed("right", 50, 20, 50, 10),
			}
			m := New(tree(src, ws[tc.order[0]], ws[tc.order[1]]))
			m.Focus(src)
			m.Move(Down)
			if focusedID(m) != tc.want {
				t.Errorf("Move(Down) focused %s, want %s", focusedID(m), tc.want)
			}
		})
	}
}

// Overlapping widgets count as ahead only when both edges are past.
func TestMove_AheadNeedsBothEdges(t *testing.T) {
	src := placed("src", 0, 0, 20, 20)
	enclosing := placed("enclosing", -5, -5, 40, 40) // not ahead in any direction
	m := New(tree(src, enclosing))
	m.Focus(src)
	for _, d := range []Direction{Up, Down, Left, Right} {
		if m.Move(d) {
			t.Errorf("Move(%v) moved to %s, an enclosing widget", d, focusedID(m))
		}
	}

	partial := placed("partial", 0, 10, 20, 20) // overlaps, but further down
	m = New(tree(src, partial))
	m.Focus(src)
	if !m.Move(Down) || focusedID(m) != "partial" {
		t.Errorf("Move(Down) focused %s, want partial", focusedID(m))
	}
	if !m.Move(Up) || focusedID(m) != "src" {
		t.Errorf("Move(Up) focused %s, want src", focusedID(m))
	}
}

func TestMove_NothingFocused(t *testing.T) {
	root, _ := grid()
	for _, tc := range []struct {
		dir  Direction
		want string
	}{{Down, "a1"}, {Right, "a1"}, {Up, "c3"}, {Left, "c3"}} {
		m := New(root)
		if !m.Move(tc.dir) || focusedID(m) != tc.want {
			t.Errorf("Move(%v) with no focus focused %s, want %s", tc.dir, focusedID(m), tc.want)
		}
	}
}

func TestMove_NoOp(t *testing.T) {
	root, cells := grid()
	m := New(root)
	m.Focus(cells["b2"])
	if m.Move(0) || m.Move(Right+1) {
		t.Error("Move with an invalid direction moved focus")
	}
	if focusedID(m) != "b2" {
		t.Errorf("focus = %s, want b2", focusedID(m))
	}

	empty := New(tree())
	if empty.Move(Down) {
		t.Error("Move in a tree without focusable widgets reported a move")
	}
	if New(nil).Move(Down) {
		t.Error("Move with a nil root reported a move")
	}
}

// Layout bounds are relative to the parent; Move works in window space.
func TestMove_NestedOffsets(t *testing.T) {
	src := placed("src", 0, 0, 10, 10)
	// The panel sits to the right; its child is at its own origin, which
	// in parent coordinates would overlap src.
	panel := newMockWidget("panel", false)
	panel.SetBounds(geometry.NewRect(100, 0, 50, 50))
	inner := placed("inner", 0, 0, 10, 10)
	panel.addChild(inner)
	m := New(tree(src, panel))
	m.Focus(src)
	if !m.Move(Right) || focusedID(m) != "inner" {
		t.Errorf("Move(Right) focused %s, want inner", focusedID(m))
	}
}

// A drawn widget's screen bounds, which include scroll offsets, win over
// its layout bounds.
func TestMove_UsesScreenBounds(t *testing.T) {
	src := placed("src", 0, 0, 10, 10)
	below := placed("below", 0, 50, 10, 10)
	// Laid out below src but drawn above it, as if scrolled.
	scrolled := placed("scrolled", 0, 100, 10, 10)
	scrolled.SetScreenOrigin(geometry.Pt(0, -50))
	m := New(tree(src, below, scrolled))
	m.Focus(src)
	if !m.Move(Up) || focusedID(m) != "scrolled" {
		t.Errorf("Move(Up) focused %s, want scrolled", focusedID(m))
	}
}

func TestMove_SkipsHiddenAndDisabled(t *testing.T) {
	src := placed("src", 0, 0, 10, 10)
	hidden := placed("hidden", 0, 20, 10, 10)
	hidden.SetVisible(false)
	disabled := placed("disabled", 0, 40, 10, 10)
	disabled.SetEnabled(false)
	last := placed("last", 0, 60, 10, 10)
	m := New(tree(src, hidden, disabled, last))
	m.Focus(src)
	m.Move(Down)
	if focusedID(m) != "last" {
		t.Errorf("Move(Down) focused %s, want last", focusedID(m))
	}
}

// A context-bound manager starts from the focus the context holds, such
// as after a click.
func TestMove_StartsFromContextFocus(t *testing.T) {
	root, cells := grid()
	ctx := widget.NewContext()
	m := NewForContext(ctx)
	m.SetRoot(root)
	m.Focus(cells["a1"])
	ctx.RequestFocus(cells["c3"])
	if !m.Move(Left) || focusedID(m) != "c2" {
		t.Errorf("Move(Left) focused %s, want c2", focusedID(m))
	}
	if ctx.FocusedWidget() != cells["c2"] {
		t.Error("context focus did not follow the move")
	}
}

func TestDirection_String(t *testing.T) {
	for d, want := range map[Direction]string{
		Up: "Up", Down: "Down", Left: "Left", Right: "Right", 0: "Direction(invalid)",
	} {
		if got := d.String(); got != want {
			t.Errorf("Direction(%d).String() = %q, want %q", d, got, want)
		}
	}
}

// arrowGrabber claims the arrow keys, as a game view would.
type arrowGrabber struct{ mockWidget }

func (g *arrowGrabber) GrabsKey(k event.Key) bool { return k == event.KeyLeft }

func TestHandleDirectionalKey(t *testing.T) {
	root, cells := grid()
	m := New(root)
	press := func(k event.Key, mods event.Modifiers) bool {
		return m.HandleDirectionalKey(event.NewKeyEvent(event.KeyPress, k, 0, mods))
	}

	m.Focus(cells["b2"])
	if m.DirectionalNavigation() {
		t.Fatal("directional navigation is on by default")
	}
	if press(event.KeyDown, event.ModNone) || focusedID(m) != "b2" {
		t.Fatal("arrow key handled while directional navigation is off")
	}

	m.SetDirectionalNavigation(true)
	if !m.DirectionalNavigation() {
		t.Fatal("DirectionalNavigation() = false after enabling")
	}
	if !press(event.KeyDown, event.ModNone) || focusedID(m) != "c2" {
		t.Errorf("Down: focus %s, want c2", focusedID(m))
	}
	repeat := event.NewKeyEvent(event.KeyRepeat, event.KeyRight, 0, event.ModNone)
	if !m.HandleDirectionalKey(repeat) || focusedID(m) != "c3" {
		t.Errorf("Right repeat: focus %s, want c3", focusedID(m))
	}
	release := event.NewKeyEvent(event.KeyRelease, event.KeyUp, 0, event.ModNone)
	if !m.HandleDirectionalKey(release) || focusedID(m) != "c3" {
		t.Errorf("Up release: consumed=false or moved focus to %s", focusedID(m))
	}
	// At an edge the key is still consumed.
	if !press(event.KeyRight, event.ModNone) || focusedID(m) != "c3" {
		t.Errorf("Right at the edge: focus %s, want c3 and consumed", focusedID(m))
	}
	// NumLock is not a modifier that blocks navigation.
	if !press(event.KeyUp, event.ModNumLock) || focusedID(m) != "b3" {
		t.Errorf("Up with NumLock: focus %s, want b3", focusedID(m))
	}

	for _, tc := range []struct {
		name string
		key  event.Key
		mods event.Modifiers
	}{
		{"shift", event.KeyUp, event.ModShift},
		{"ctrl", event.KeyUp, event.ModCtrl},
		{"alt", event.KeyUp, event.ModAlt},
		{"super", event.KeyUp, event.ModSuper},
		{"not an arrow", event.KeyA, event.ModNone},
	} {
		if press(tc.key, tc.mods) || focusedID(m) != "b3" {
			t.Errorf("%s: handled, focus %s", tc.name, focusedID(m))
		}
	}
	if m.HandleDirectionalKey(nil) {
		t.Error("nil event handled")
	}

	m.Blur()
	if press(event.KeyUp, event.ModNone) || m.Focused() != nil {
		t.Error("arrow key handled with nothing focused")
	}

	// Focus outside the tree: the key is not the manager's.
	stray := newMockWidget("stray", true)
	m.Focus(stray)
	if press(event.KeyUp, event.ModNone) || m.Focused() != stray {
		t.Error("arrow key handled with focus outside the tree")
	}
}

func TestHandleDirectionalKey_Grabbed(t *testing.T) {
	g := &arrowGrabber{}
	g.focusable = true
	g.SetVisible(true)
	g.SetEnabled(true)
	g.SetBounds(geometry.NewRect(100, 0, 10, 10))
	other := placed("other", 0, 0, 10, 10)
	root := newMockWidget("root", false)
	root.children = []widget.Widget{other, g}
	m := New(root)
	m.SetDirectionalNavigation(true)
	m.Focus(g)
	if m.HandleDirectionalKey(event.NewKeyEvent(event.KeyPress, event.KeyLeft, 0, event.ModNone)) {
		t.Error("manager took Left from a widget that grabs it")
	}
	if m.Focused() != g {
		t.Error("focus left the grabbing widget")
	}
}
