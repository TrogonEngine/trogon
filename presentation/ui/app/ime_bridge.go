package app

import (
	"github.com/gogpu/gpucontext"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Input method (IME) bridge.
//
// Two directions meet here. Platform composition events from the
// EventSource (and the optional IMEEventSource) become event.IMEEvents for
// the focused widget. In the other direction the window keeps the platform
// IMEController in step with the focused widget: enabled while a
// widget.IMEClient has focus, with its content type, surrounding text and
// caret rectangle, and disabled when focus moves to anything else.

// imeBridge is the window's view of the platform IME.
type imeBridge struct {
	// ctrl is the platform IME controller, or nil when the host has none
	// (headless, tests, platforms without IME support).
	ctrl gpucontext.IMEController

	// client is the focused IMEClient the IME is enabled for, or nil.
	client widget.IMEClient

	// sent is the state last pushed for client; the has* flags say which
	// parts of it were pushed.
	sent           widget.IMEInput
	hasContentType bool
	hasSurrounding bool
	hasCursorArea  bool
}

// findIMEController returns the first candidate that implements
// gpucontext.IMEController. gogpu's App implements it and is usually
// passed as both the WindowProvider and the PlatformProvider.
func findIMEController(candidates ...any) gpucontext.IMEController {
	for _, c := range candidates {
		if ctrl, ok := c.(gpucontext.IMEController); ok && ctrl != nil {
			return ctrl
		}
	}
	return nil
}

// SetIMEController sets the platform IME controller the window drives, or
// nil for none. [New] finds it on the PlatformProvider, WindowProvider or
// EventSource; call this to override that choice. Replacing a controller
// disables IME on the old one.
func (w *Window) SetIMEController(ctrl gpucontext.IMEController) {
	if w.ime.ctrl == ctrl {
		return
	}
	if w.ime.ctrl != nil && w.ime.client != nil {
		w.ime.ctrl.SetIMEEnabled(false)
	}
	w.ime = imeBridge{ctrl: ctrl}
	w.syncIME()
}

// IMEController returns the platform IME controller the window drives, or
// nil when there is none.
func (w *Window) IMEController() gpucontext.IMEController {
	return w.ime.ctrl
}

// HandleIMEEvent delivers an input method event to the focused widget, the
// same way the platform's own IME events arrive, and reports whether the
// widget consumed it. It does nothing when no widget has focus.
func (w *Window) HandleIMEEvent(e *event.IMEEvent) bool {
	if e == nil || w.ctx == nil {
		return false
	}
	consumed := false
	if focused := w.ctx.FocusedWidget(); focused != nil {
		consumed = focused.Event(w.ctx, e)
	}
	w.syncIME()
	return consumed
}

// TextInputFocused reports whether keyboard focus is in a widget that
// takes text input right now: a [widget.IMEClient], such as a text field,
// whose IMEInput reports ok. A disabled field does not count.
//
// A host that shares the keyboard with other consumers (game controls,
// editor shortcuts) checks it to hold those back while the user types.
// Typed characters reach the field as separate character events (a
// KeyEvent with a Rune, or IME events), so [Window.HandleEvent] reports the
// key press and release of a letter as not consumed even while the user
// types it into the field.
func (w *Window) TextInputFocused() bool {
	if w.ctx == nil {
		return false
	}
	c, ok := w.ctx.FocusedWidget().(widget.IMEClient)
	if !ok {
		return false
	}
	_, ok = c.IMEInput()
	return ok
}

// syncIME brings the platform IME in line with the focused widget. It runs
// after every event and frame and only calls the controller for what
// changed since the last call.
func (w *Window) syncIME() {
	b := &w.ime
	if b.ctrl == nil || w.ctx == nil {
		return
	}

	var next widget.IMEClient
	var in widget.IMEInput
	if c, ok := w.ctx.FocusedWidget().(widget.IMEClient); ok {
		if input, ok := c.IMEInput(); ok {
			next, in = c, input
		}
	}

	// A client that dropped its composition (Escape, a programmatic cancel,
	// losing focus) has the platform drop it too.
	cancel := b.client != nil && b.client != next && b.client.TakeIMECancel()
	if next != nil && next.TakeIMECancel() {
		cancel = true
	}
	if cancel {
		b.ctrl.CancelIME()
	}

	if next != b.client {
		if next == nil {
			b.ctrl.SetIMEEnabled(false)
		} else if b.client == nil {
			b.ctrl.SetIMEEnabled(true)
		}
		*b = imeBridge{ctrl: b.ctrl, client: next}
	}
	if next == nil {
		return
	}

	in.CursorArea = w.pointArea(in.CursorArea)
	b.sendInput(in)
}

// sendInput updates only the properties that changed for this client.
func (b *imeBridge) sendInput(in widget.IMEInput) {
	if !b.hasContentType || in.Purpose != b.sent.Purpose || in.Hints != b.sent.Hints {
		b.ctrl.SetIMEContentType(in.Purpose, in.Hints)
		b.sent.Purpose, b.sent.Hints, b.hasContentType = in.Purpose, in.Hints, true
	}
	if !b.hasSurrounding || in.Surrounding != b.sent.Surrounding {
		b.ctrl.SetIMESurroundingText(in.Surrounding)
		b.sent.Surrounding, b.hasSurrounding = in.Surrounding, true
	}
	if in.HasCursorArea && (!b.hasCursorArea || in.CursorArea != b.sent.CursorArea) {
		b.ctrl.SetIMECursorArea(in.CursorArea)
		b.sent.CursorArea, b.hasCursorArea = in.CursorArea, true
	}
}

// attachIMEBridge turns the platform's IME callbacks into event.IMEEvents
// for the focused widget. The lifecycle callbacks beyond composition come
// from the optional gpucontext.IMEEventSource.
func attachIMEBridge(es gpucontext.EventSource, w *Window) {
	es.OnIMECompositionStart(func() {
		w.HandleIMEEvent(event.NewIMEEvent(event.IMECompositionStart))
	})
	es.OnIMECompositionUpdate(func(s gpucontext.IMEState) {
		cursor := event.IMEHiddenCursor
		if s.HasCursor() {
			cursor = event.IMERange{Start: s.Cursor.Start, End: s.Cursor.End}
		}
		selection := event.IMERange{Start: s.Selection.Start, End: s.Selection.End}
		w.HandleIMEEvent(event.NewIMECompositionUpdate(s.CompositionText, cursor, selection))
	})
	es.OnIMECompositionEnd(func(committed string) {
		w.HandleIMEEvent(event.NewIMECompositionEnd(committed))
	})

	ies, ok := es.(gpucontext.IMEEventSource)
	if !ok {
		return
	}
	ies.OnIMECanceled(func() {
		w.HandleIMEEvent(event.NewIMEEvent(event.IMECanceled))
	})
	ies.OnIMEDisabled(func() {
		w.HandleIMEEvent(event.NewIMEEvent(event.IMEDisabled))
	})
	ies.OnIMEDeleteSurrounding(func(d gpucontext.IMEDeleteSurroundingEvent) {
		if !d.IsValid() {
			return
		}
		w.HandleIMEEvent(event.NewIMEDeleteSurrounding(d.Before, d.After))
	})
}
