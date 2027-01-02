package app

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/input/gesture"
	ifocus "github.com/trogonengine/trogon/presentation/ui/internal/focus"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// passWidget is a root that consumes nothing, like the empty area of a
// layout over a game view. With mark set it marks events handled instead.
type passWidget struct {
	mockWidget
	mark bool
}

func newPassWidget() *passWidget {
	return &passWidget{mockWidget: mockWidget{layoutSize: geometry.Sz(800, 600)}}
}

func (p *passWidget) Event(_ widget.Context, e event.Event) bool {
	p.eventCalled = true
	if p.mark {
		e.SetHandled()
	}
	return false
}

// modalOverlay is a modal overlay whose content consumes nothing.
type modalOverlay struct{ rawOverlay }

func (*modalOverlay) Modal() bool { return true }

func keyPress(k event.Key) *event.KeyEvent {
	return event.NewKeyEvent(event.KeyPress, k, 0, event.ModNone)
}

func mouse(t event.MouseEventType, buttons event.ButtonState) *event.MouseEvent {
	p := geometry.Pt(10, 10)
	return event.NewMouseEvent(t, event.ButtonLeft, buttons, p, p, event.ModNone)
}

func TestHandleEvent_ReportsConsumed(t *testing.T) {
	t.Run("no root", func(t *testing.T) {
		if New().HandleEvent(keyPress(event.KeyA)) {
			t.Error("consumed without a root")
		}
	})
	t.Run("nil event", func(t *testing.T) {
		a := New()
		a.SetRoot(newMockWidget())
		if a.HandleEvent(nil) {
			t.Error("consumed a nil event")
		}
	})
	t.Run("widget consumes", func(t *testing.T) {
		a := New()
		a.SetRoot(newMockWidget()) // consumes everything
		if !a.HandleEvent(keyPress(event.KeyA)) {
			t.Error("event the root consumed reported as not consumed")
		}
	})
	t.Run("nothing consumes", func(t *testing.T) {
		a := New()
		root := newPassWidget()
		a.SetRoot(root)
		if a.HandleEvent(keyPress(event.KeyW)) {
			t.Error("key no widget consumed reported as consumed")
		}
		if a.HandleEvent(mouse(event.MousePress, event.ButtonStateLeft)) {
			t.Error("click no widget consumed reported as consumed")
		}
		if !root.eventCalled {
			t.Error("root did not see the events")
		}
	})
	t.Run("marked handled", func(t *testing.T) {
		a := New()
		root := newPassWidget()
		root.mark = true
		a.SetRoot(root)
		if !a.HandleEvent(keyPress(event.KeyW)) {
			t.Error("event marked handled reported as not consumed")
		}
	})
	t.Run("modal overlay blocks", func(t *testing.T) {
		a := New()
		a.SetRoot(newPassWidget())
		a.Window().Overlays().Push(&modalOverlay{})
		if !a.HandleEvent(keyPress(event.KeyW)) {
			t.Error("event blocked by a modal overlay reported as not consumed")
		}
	})
	t.Run("non-modal overlay passes", func(t *testing.T) {
		a := New()
		a.SetRoot(newPassWidget())
		a.Window().Overlays().Push(&rawOverlay{})
		if a.HandleEvent(keyPress(event.KeyW)) {
			t.Error("event no one consumed reported as consumed")
		}
	})
	t.Run("shortcut", func(t *testing.T) {
		a := New()
		a.SetRoot(newPassWidget())
		fired := false
		a.Window().FocusManager().RegisterShortcut(ifocus.Shortcut{Key: event.KeyS, Ctrl: true}, func() { fired = true })
		if !a.HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyS, 0, event.ModCtrl)) || !fired {
			t.Errorf("shortcut: consumed false or handler not run (fired %v)", fired)
		}
	})
	t.Run("captured widget", func(t *testing.T) {
		a := New()
		a.SetRoot(newPassWidget())
		w := a.Window()
		captor := newMockWidget()
		w.Context().CapturePointer(captor)
		if !w.HandleEvent(mouse(event.MouseMove, event.ButtonStateLeft)) {
			t.Error("move consumed by the captor reported as not consumed")
		}
		if !captor.eventCalled {
			t.Error("captor did not see the move")
		}
	})
}

func TestHandleIMEEvent_ReportsConsumed(t *testing.T) {
	a, tf, _, _ := newIMEApp(t)
	w := a.Window()
	start := event.NewIMEEvent(event.IMECompositionStart)

	if w.HandleIMEEvent(nil) {
		t.Error("consumed a nil IME event")
	}
	if a.HandleEvent(start) {
		t.Error("IME event without focus reported as consumed")
	}
	w.Context().RequestFocus(tf)
	if !a.HandleEvent(start) {
		t.Error("IME event the focused field took reported as not consumed")
	}
	if (&Window{}).HandleIMEEvent(start) {
		t.Error("zero Window consumed an IME event")
	}
}

func TestHandlePointerEvent_ReportsConsumed(t *testing.T) {
	down := func(id int) *gesture.PointerEvent {
		return &gesture.PointerEvent{EventType: gesture.PointerDown, PointerID: id, Button: event.ButtonLeft,
			Buttons: event.ButtonStateLeft, Position: geometry.Pt(10, 10), GlobalPosition: geometry.Pt(10, 10)}
	}
	ev := func(typ gesture.PointerEventType, id int) *gesture.PointerEvent {
		e := down(id)
		e.EventType = typ
		if typ != gesture.PointerMove {
			e.Buttons = 0
		}
		return e
	}

	t.Run("nil", func(t *testing.T) {
		if New().Window().HandlePointerEvent(down(1)) {
			t.Error("consumed without a root")
		}
	})

	t.Run("gesture takes the press", func(t *testing.T) {
		a := New()
		w := a.Window()
		root := newGestureAwareMock(gesture.NewClickRecognizer(gesture.ClickConfig{}))
		root.layoutSize = geometry.Sz(800, 600)
		w.SetRoot(root) // Event returns false: only the recognizer acts.
		w.Frame()

		for _, step := range []*gesture.PointerEvent{down(1), ev(gesture.PointerMove, 1), ev(gesture.PointerUp, 1)} {
			if !w.HandlePointerEvent(step) {
				t.Errorf("%v of a press a recognizer took reported as not consumed", step.EventType)
			}
		}
		if w.HandlePointerEvent(ev(gesture.PointerMove, 1)) {
			t.Error("hover after the press ended reported as consumed")
		}

		if !w.HandlePointerEvent(down(2)) || !w.HandlePointerEvent(ev(gesture.PointerCancel, 2)) {
			t.Error("cancel of a tracked press reported as not consumed")
		}
		if w.HandlePointerEvent(ev(gesture.PointerMove, 2)) {
			t.Error("move after cancel reported as consumed")
		}
	})

	t.Run("no gesture", func(t *testing.T) {
		a := New()
		w := a.Window()
		w.SetRoot(newPassWidget())
		w.Frame()
		if w.HandlePointerEvent(down(1)) || w.HandlePointerEvent(ev(gesture.PointerUp, 1)) {
			t.Error("press nothing consumed reported as consumed")
		}

		w.SetRoot(newMockWidget()) // consumes the derived mouse events
		w.Frame()
		if !w.HandlePointerEvent(down(1)) {
			t.Error("press the root consumed reported as not consumed")
		}
	})
}

func TestTextInputFocused(t *testing.T) {
	if (&Window{}).TextInputFocused() {
		t.Error("zero Window reports text input focus")
	}

	a, tf, _, _ := newIMEApp(t)
	w := a.Window()
	if w.TextInputFocused() {
		t.Error("text input focus with nothing focused")
	}
	w.Context().RequestFocus(tf)
	if !w.TextInputFocused() {
		t.Error("focused text field not reported")
	}

	// A letter typed into the field: the key press is not consumed, so a
	// host needs TextInputFocused to keep it from its own shortcuts.
	if a.HandleEvent(keyPress(event.KeyW)) {
		t.Error("letter key press reported as consumed; the doc says it is not")
	}
	if !a.HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyUnknown, 'w', event.ModNone)) {
		t.Error("character the field inserted reported as not consumed")
	}
	if tf.Text() != "w" {
		t.Errorf("field text = %q, want %q", tf.Text(), "w")
	}

	btn := button.New(button.Text("OK"))
	w.Context().RequestFocus(btn)
	if w.TextInputFocused() {
		t.Error("focused button reported as text input")
	}

	off := textfield.New(textfield.Disabled(true))
	w.Context().RequestFocus(off)
	if w.TextInputFocused() {
		t.Error("focused disabled field reported as text input")
	}
}
