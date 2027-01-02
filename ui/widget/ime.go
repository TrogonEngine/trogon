package widget

import "github.com/gogpu/gpucontext"

// IMEInput is what a focused text input tells the platform input method:
// the kind of text it expects, the text around its insertion point, and
// where its caret is so the candidate window can be placed next to it.
type IMEInput struct {
	// Purpose and Hints describe the expected text (gpucontext content type).
	Purpose gpucontext.ContentPurpose
	Hints   gpucontext.ContentHint

	// Surrounding is the committed text around the insertion point, with
	// Cursor and Anchor as UTF-8 byte offsets. It never contains the
	// preedit. Inputs that must not expose their text (passwords) leave it
	// empty.
	Surrounding gpucontext.IMESurroundingText

	// CursorArea is the caret rectangle in logical window coordinates.
	// It is meaningful only when HasCursorArea is true; an input that has
	// not been drawn yet does not know where its caret is.
	CursorArea    gpucontext.IMECursorArea
	HasCursorArea bool
}

// IMEClient is implemented by widgets that take text from a platform input
// method. While such a widget has keyboard focus the window enables the
// platform IME, keeps its content type, surrounding text and cursor area in
// step with IMEInput, and disables it again when focus moves to a widget
// that is not an IMEClient. Composition reaches the widget as
// [event.IMEEvent]s.
//
// All methods are called on the UI thread, outside any widget or context
// lock.
type IMEClient interface {
	// IMEInput reports the widget's current IME state. ok is false when the
	// widget does not accept input method text right now (for example while
	// disabled); the window then treats it as a non-text widget.
	IMEInput() (input IMEInput, ok bool)

	// TakeIMECancel reports whether the widget dropped an active
	// composition on its own (Escape, a programmatic cancel, focus loss)
	// since the last call, and clears that request. The window answers a
	// true result by canceling the platform composition.
	TakeIMECancel() bool
}
