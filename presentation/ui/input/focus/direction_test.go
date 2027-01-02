package focus_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/input/focus"
)

// placed returns a focusable 10x10 mock widget at x, y.
func placed(id string, x, y float32) *mockWidget {
	m := newMockWidget(id, true)
	m.SetBounds(geometry.NewRect(x, y, 10, 10))
	return m
}

func TestMove(t *testing.T) {
	root := newMockWidget("root", false)
	left := placed("left", 0, 0)
	right := placed("right", 50, 0)
	below := placed("below", 0, 50)
	root.addChild(left)
	root.addChild(right)
	root.addChild(below)
	fm := focus.New(root)

	if !fm.Move(focus.Down) || fm.Focused() != left {
		t.Fatal("Move(Down) with no focus should focus the first widget")
	}
	if !fm.Move(focus.Right) || fm.Focused() != right {
		t.Error("Move(Right) should focus right")
	}
	if fm.Move(focus.Up) || fm.Focused() != right {
		t.Error("Move(Up) at the top edge should not move")
	}
	fm.Move(focus.Left)
	if !fm.Move(focus.Down) || fm.Focused() != below {
		t.Error("Move(Down) should focus below")
	}
}

func TestHandleDirectionalKey(t *testing.T) {
	root := newMockWidget("root", false)
	top := placed("top", 0, 0)
	bottom := placed("bottom", 0, 50)
	root.addChild(top)
	root.addChild(bottom)
	fm := focus.New(root)
	fm.Focus(top)
	down := event.NewKeyEvent(event.KeyPress, event.KeyDown, 0, event.ModNone)

	if fm.DirectionalNavigation() || fm.HandleDirectionalKey(down) {
		t.Fatal("directional navigation should be off by default")
	}
	fm.SetDirectionalNavigation(true)
	if !fm.DirectionalNavigation() {
		t.Fatal("DirectionalNavigation() = false after enabling")
	}
	if !fm.HandleDirectionalKey(down) || fm.Focused() != bottom {
		t.Error("Down should move focus to bottom")
	}
	if focus.Left.String() != "Left" {
		t.Errorf("Left.String() = %q", focus.Left.String())
	}
}
