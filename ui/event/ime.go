package event

import (
	"fmt"
	"unicode/utf8"
)

// IMEEventType is the specific kind of input method (IME) event.
type IMEEventType uint8

// IME event type constants. They follow the platform IME lifecycle
// (gpucontext EventSource and IMEEventSource): a composition starts, is
// updated any number of times, and then ends with a commit or is canceled.
const (
	// IMECompositionStart reports that the input method began composing.
	IMECompositionStart IMEEventType = iota + 1

	// IMECompositionUpdate carries the current preedit text and its cursor.
	IMECompositionUpdate

	// IMECompositionEnd ends the composition and carries the committed text.
	// The committed text is delivered exactly once, here; it does not also
	// arrive as character key events.
	IMECompositionEnd

	// IMECanceled ends the composition without committing anything.
	IMECanceled

	// IMEDisabled reports that the platform turned text input off, for
	// example after the window lost focus. It never commits anything.
	IMEDisabled

	// IMEDeleteSurrounding asks the focused input to delete text around its
	// insertion point.
	IMEDeleteSurrounding
)

// IME event type string constants.
const (
	imeStartStr   = "CompositionStart"
	imeUpdateStr  = "CompositionUpdate"
	imeEndStr     = "CompositionEnd"
	imeCancelStr  = "Canceled"
	imeDisableStr = "Disabled"
	imeDeleteStr  = "DeleteSurrounding"
)

// String returns a human-readable name for the IME event type.
func (t IMEEventType) String() string {
	switch t {
	case IMECompositionStart:
		return imeStartStr
	case IMECompositionUpdate:
		return imeUpdateStr
	case IMECompositionEnd:
		return imeEndStr
	case IMECanceled:
		return imeCancelStr
	case IMEDisabled:
		return imeDisableStr
	case IMEDeleteSurrounding:
		return imeDeleteStr
	default:
		return unknownStr
	}
}

// IMERange is a half-open range [Start, End) of UTF-8 byte offsets in an
// IME string, the unit used by the platform IME contract.
type IMERange struct {
	Start int
	End   int
}

// IMEHiddenCursor is the Cursor of an IMEEvent whose input method asked for
// no visible cursor in the preedit.
var IMEHiddenCursor = IMERange{Start: -1, End: -1}

// Empty reports whether the range contains no bytes.
func (r IMERange) Empty() bool {
	return r.Start == r.End
}

// ValidIn reports whether the range lies within text and starts and ends on
// UTF-8 rune boundaries.
func (r IMERange) ValidIn(text string) bool {
	if r.Start < 0 || r.End < r.Start || r.End > len(text) {
		return false
	}
	if r.Start < len(text) && !utf8.RuneStart(text[r.Start]) {
		return false
	}
	return r.End == len(text) || utf8.RuneStart(text[r.End])
}

// IMEEvent is an input method event for international text input (CJK and
// other complex scripts). It is delivered to the focused widget only, like
// key events, and never reaches widgets through hit-testing.
//
// While a composition is active the widget shows Text (the preedit) inline
// at its insertion point without changing its value; the value changes only
// when the composition ends with committed text.
type IMEEvent struct {
	Base

	// IMEType is the specific kind of IME event.
	IMEType IMEEventType

	// Text is the preedit for IMECompositionUpdate and the committed text
	// for IMECompositionEnd. It is empty for the other kinds.
	Text string

	// Cursor is the preedit cursor as a byte range in Text, or
	// IMEHiddenCursor when the input method hides it. Only set for
	// IMECompositionUpdate.
	Cursor IMERange

	// Selection is the clause the input method is converting, as a byte
	// range in Text; empty when the platform reports none. Only set for
	// IMECompositionUpdate.
	Selection IMERange

	// Before and After are the byte counts to delete before and after the
	// insertion point for IMEDeleteSurrounding.
	Before, After int
}

// NewIMEEvent creates an IME event of the given kind with no payload. Use it
// for IMECompositionStart, IMECanceled and IMEDisabled.
func NewIMEEvent(kind IMEEventType) *IMEEvent {
	return &IMEEvent{Base: NewBase(TypeText, ModNone), IMEType: kind}
}

// NewIMECompositionUpdate creates an IMECompositionUpdate event carrying the
// preedit text, its cursor (IMEHiddenCursor for none) and the clause being
// converted.
func NewIMECompositionUpdate(text string, cursor, selection IMERange) *IMEEvent {
	e := NewIMEEvent(IMECompositionUpdate)
	e.Text, e.Cursor, e.Selection = text, cursor, selection
	return e
}

// NewIMECompositionEnd creates an IMECompositionEnd event carrying the
// committed text.
func NewIMECompositionEnd(committed string) *IMEEvent {
	e := NewIMEEvent(IMECompositionEnd)
	e.Text = committed
	return e
}

// NewIMEDeleteSurrounding creates an IMEDeleteSurrounding event asking for
// before bytes before and after bytes after the insertion point to be
// deleted. Negative counts are treated as zero.
func NewIMEDeleteSurrounding(before, after int) *IMEEvent {
	e := NewIMEEvent(IMEDeleteSurrounding)
	e.Before, e.After = max(before, 0), max(after, 0)
	return e
}

// HasCursor reports whether the input method asked for a visible preedit
// cursor.
func (e *IMEEvent) HasCursor() bool {
	return e.Cursor != IMEHiddenCursor
}

// String returns a human-readable representation of the event.
func (e *IMEEvent) String() string {
	switch e.IMEType {
	case IMECompositionUpdate:
		return fmt.Sprintf("IMEEvent{Type: %s, Text: %q, Cursor: %d-%d}", e.IMEType, e.Text, e.Cursor.Start, e.Cursor.End)
	case IMECompositionEnd:
		return fmt.Sprintf("IMEEvent{Type: %s, Text: %q}", e.IMEType, e.Text)
	case IMEDeleteSurrounding:
		return fmt.Sprintf("IMEEvent{Type: %s, Before: %d, After: %d}", e.IMEType, e.Before, e.After)
	default:
		return fmt.Sprintf("IMEEvent{Type: %s}", e.IMEType)
	}
}
