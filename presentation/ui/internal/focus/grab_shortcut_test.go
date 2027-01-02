package focus

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/input/event"
)

// zGrabber claims Z the way a focused text field does for its own undo.
type zGrabber struct{ mockWidget }

func (g *zGrabber) GrabsKey(k event.Key) bool { return k == event.KeyZ }

// A key the focused widget grabs skips registered shortcuts; other keys and
// an unfocused manager still reach them.
func TestShortcutSkipsAGrabbedKey(t *testing.T) {
	g := &zGrabber{}
	g.focusable = true
	g.SetVisible(true)
	g.SetEnabled(true)
	m := New(g)
	var undo, save int
	m.RegisterShortcut(Shortcut{Key: event.KeyZ, Ctrl: true}, func() { undo++ })
	m.RegisterShortcut(Shortcut{Key: event.KeyS, Ctrl: true}, func() { save++ })
	ctrlZ := event.NewKeyEvent(event.KeyPress, event.KeyZ, 0, event.ModCtrl)
	ctrlS := event.NewKeyEvent(event.KeyPress, event.KeyS, 0, event.ModCtrl)

	m.Focus(g)
	if m.HandleKeyEvent(ctrlZ) || undo != 0 {
		t.Errorf("Ctrl+Z reached the shortcut while the focused widget grabs Z (handled %d)", undo)
	}
	if !m.HandleKeyEvent(ctrlS) || save != 1 {
		t.Errorf("Ctrl+S did not reach its shortcut (handled %d)", save)
	}

	m.Focus(nil)
	if !m.HandleKeyEvent(ctrlZ) || undo != 1 {
		t.Errorf("Ctrl+Z did not reach its shortcut with nothing focused (handled %d)", undo)
	}
}
