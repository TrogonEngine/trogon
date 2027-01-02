package app

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	ifocus "github.com/trogonengine/trogon/presentation/ui/internal/focus"
)

// With Ctrl+Z registered as a window shortcut (document undo), Ctrl+Z in a
// focused text field undoes the typing and never runs the shortcut.
func TestWindow_FocusedTextFieldKeepsCtrlZ(t *testing.T) {
	a := New()
	w := a.Window()
	tf := textfield.New(textfield.InitialValue("ab"))
	tf.SetBounds(geometry.NewRect(0, 0, 300, 48))
	w.SetRoot(tf)
	var documentUndo int
	w.FocusManager().RegisterShortcut(ifocus.Shortcut{Key: event.KeyZ, Ctrl: true}, func() { documentUndo++ })
	w.Context().RequestFocus(tf)
	tf.SetFocused(true)

	w.HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyUnknown, 'c', event.ModNone))
	w.HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyZ, 0, event.ModCtrl))
	if tf.Text() != "ab" || documentUndo != 0 {
		t.Fatalf("text %q, document undo ran %d times; want \"ab\" and 0", tf.Text(), documentUndo)
	}
	w.HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyZ, 0, event.ModCtrl))
	if documentUndo != 0 {
		t.Errorf("Ctrl+Z with no typing left reached document undo")
	}

	w.Context().RequestFocus(nil)
	tf.SetFocused(false)
	w.HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyZ, 0, event.ModCtrl))
	if documentUndo != 1 {
		t.Errorf("Ctrl+Z with no field focused ran document undo %d times, want 1", documentUndo)
	}
}
