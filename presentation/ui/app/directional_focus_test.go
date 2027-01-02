package app

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// arrowEaterMock is a focusable widget that uses Left and Right itself, as
// a slider does.
type arrowEaterMock struct {
	focusableMockWidget
}

func (w *arrowEaterMock) Event(_ widget.Context, e event.Event) bool {
	ke, ok := e.(*event.KeyEvent)
	return ok && w.IsFocused() && (ke.Key == event.KeyLeft || ke.Key == event.KeyRight)
}

// broadcastMock is a container that offers key events to its children, as
// primitives.Box does.
type broadcastMock struct {
	containerMockWidget
}

func (c *broadcastMock) Event(ctx widget.Context, e event.Event) bool {
	for _, child := range c.children {
		if child.Event(ctx, e) {
			return true
		}
	}
	return false
}

// Arrow keys move focus once directional navigation is on, but only those
// the focused widget does not consume.
func TestWindow_DirectionalNavigation(t *testing.T) {
	a := New()
	w := a.Window()

	topLeft := newFocusableMock("topLeft")
	topRight := newFocusableMock("topRight")
	slider := &arrowEaterMock{}
	slider.layoutSize = geometry.Sz(100, 30)
	slider.SetEnabled(true)
	slider.SetVisible(true)
	root := &broadcastMock{}
	root.children = []widget.Widget{topLeft, topRight, slider}
	root.SetEnabled(true)
	root.SetVisible(true)
	w.SetRoot(root)
	w.Frame()
	topLeft.SetBounds(geometry.NewRect(0, 0, 100, 30))
	topRight.SetBounds(geometry.NewRect(150, 0, 100, 30))
	slider.SetBounds(geometry.NewRect(0, 60, 100, 30))

	key := func(k event.Key) *event.KeyEvent {
		return event.NewKeyEvent(event.KeyPress, k, 0, event.ModNone)
	}

	w.Context().RequestFocus(topLeft)
	w.HandleEvent(key(event.KeyRight))
	if !topLeft.IsFocused() {
		t.Fatal("arrow key moved focus while directional navigation is off")
	}

	w.FocusManager().SetDirectionalNavigation(true)
	right := key(event.KeyRight)
	if !w.HandleEvent(right) {
		t.Error("a key that moved focus should be reported as consumed")
	}
	if !topRight.IsFocused() || w.Context().FocusedWidget() != topRight {
		t.Fatal("Right should move focus to topRight")
	}
	if !right.Handled() {
		t.Error("a key that moved focus should be marked handled")
	}

	w.HandleEvent(key(event.KeyLeft))
	w.HandleEvent(key(event.KeyDown))
	if !slider.IsFocused() {
		t.Fatal("Left then Down should reach the slider")
	}

	// The slider consumes Left and Right; focus stays.
	left := key(event.KeyLeft)
	w.HandleEvent(left)
	if !slider.IsFocused() || left.Handled() {
		t.Error("a widget's own arrow key must not move focus")
	}
	w.HandleEvent(key(event.KeyUp))
	if !topLeft.IsFocused() {
		t.Error("Up from the slider should reach topLeft")
	}
}
