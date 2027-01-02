package textfield

import (
	"strings"
	"unicode/utf8"

	"github.com/gogpu/gpucontext"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/internal/textmetrics"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Input method (IME) composition.
//
// While an input method composes (CJK and other complex scripts), the field
// shows the preedit inline at the caret, in place of any selection, and
// underlined. The field's value does not change and no change callback runs
// until the composition ends: a commit inserts the committed text as one
// edit, a cancel drops the preedit and leaves the value as it was.

// composition is the field's input method state.
type composition struct {
	// active is true between the start of a composition and its end.
	active bool

	// text is the current preedit.
	text string

	// cursor is the preedit cursor as a byte range in text, or
	// event.IMEHiddenCursor when the input method hides it.
	cursor event.IMERange

	// target is the clause being converted, as a byte range in text.
	target event.IMERange

	// cancelRequested is set when the field drops a composition on its own,
	// so the window cancels the platform composition too (TakeIMECancel).
	cancelRequested bool

	// caret is the caret rectangle from the last Draw, in the widget's draw
	// coordinates (the space of Bounds). caretValid is false until then.
	caret      geometry.Rect
	caretValid bool
}

// reset drops the preedit and ends the composition.
func (c *composition) reset() {
	c.active = false
	c.text = ""
	c.cursor = event.IMERange{}
	c.target = event.IMERange{}
}

// update stores a preedit update. A cursor or clause the text cannot hold
// is not trusted: the cursor goes to the end and the clause is dropped.
func (c *composition) update(e *event.IMEEvent) {
	c.active = true
	c.text = e.Text
	switch {
	case !e.HasCursor():
		c.cursor = event.IMEHiddenCursor
	case e.Cursor.ValidIn(e.Text):
		c.cursor = e.Cursor
	default:
		c.cursor = event.IMERange{Start: len(e.Text), End: len(e.Text)}
	}
	c.target = event.IMERange{}
	if e.Selection.ValidIn(e.Text) {
		c.target = e.Selection
	}
}

// Composing reports whether an input method composition is active.
func (w *Widget) Composing() bool {
	return w.ime.active
}

// CompositionText returns the current preedit text, or "" when no
// composition is active. The preedit is not part of [Widget.Text].
func (w *Widget) CompositionText() string {
	return w.ime.text
}

// CancelComposition drops an active composition without changing the value.
// The window cancels the platform composition as well before the next
// frame. It does nothing when no composition is active.
func (w *Widget) CancelComposition() {
	if !w.dropComposition() {
		return
	}
	w.SetNeedsRedraw(true)
}

// dropComposition ends an active composition on the field's own initiative
// and asks the window to cancel it at the platform. It reports whether a
// composition was active. It does not redraw, so it is safe while the
// widget context holds its focus lock.
func (w *Widget) dropComposition() bool {
	if !w.ime.active {
		return false
	}
	w.ime.reset()
	w.ime.cancelRequested = true
	return true
}

// SetFocused sets the focus state. Losing focus cancels an active
// composition: the preedit is dropped, never committed.
func (w *Widget) SetFocused(focused bool) {
	w.WidgetBase.SetFocused(focused)
	if !focused {
		// Called under the context's focus lock: no redraw here, the focus
		// owner redraws the field after releasing it.
		w.dropComposition()
	}
}

// TakeIMECancel reports whether the field dropped a composition on its own
// since the last call and clears the request. Implements [widget.IMEClient].
func (w *Widget) TakeIMECancel() bool {
	requested := w.ime.cancelRequested
	w.ime.cancelRequested = false
	return requested
}

// IMEInput reports what the platform input method needs to know about the
// focused field. Implements [widget.IMEClient].
//
// A password field asks for a password purpose with hidden, sensitive text
// and never exposes its value as surrounding text.
func (w *Widget) IMEInput() (widget.IMEInput, bool) {
	if !w.IsFocused() || !w.IsFocusable() {
		return widget.IMEInput{}, false
	}
	in := widget.IMEInput{Purpose: gpucontext.ContentPurposeNormal}
	switch w.cfg.inputType {
	case TypePassword:
		in.Purpose = gpucontext.ContentPurposePassword
		in.Hints = gpucontext.ContentHintHiddenText | gpucontext.ContentHintSensitiveData
	case TypeEmail:
		in.Purpose = gpucontext.ContentPurposeEmail
	case TypeNumber:
		in.Purpose = gpucontext.ContentPurposeNumber
	}
	if w.cfg.inputType != TypePassword {
		text := w.resolvedText()
		in.Surrounding = gpucontext.IMESurroundingText{
			Text:   text,
			Cursor: byteOffset(text, w.sel.cursor),
			Anchor: byteOffset(text, w.sel.anchor),
		}
	}
	if w.ime.caretValid {
		origin := w.ScreenOrigin().Sub(w.Bounds().Min)
		r := w.ime.caret
		in.CursorArea = gpucontext.IMECursorArea{
			X:      float64(r.Min.X + origin.X),
			Y:      float64(r.Min.Y + origin.Y),
			Width:  float64(r.Width()),
			Height: float64(r.Height()),
		}
		in.HasCursorArea = true
	}
	return in, true
}

// byteOffset converts a rune index in text to a UTF-8 byte offset, clamped
// to the text.
func byteOffset(text string, runePos int) int {
	if runePos <= 0 {
		return 0
	}
	for i := range text {
		if runePos == 0 {
			return i
		}
		runePos--
	}
	return len(text)
}

// handleIMEEvent applies an input method event to the focused field.
func handleIMEEvent(w *Widget, ctx widget.Context, e *event.IMEEvent) bool {
	if !w.IsFocused() {
		return false
	}
	switch e.IMEType {
	case event.IMECompositionStart:
		w.ime.reset()
		w.ime.active = true
	case event.IMECompositionUpdate:
		w.ime.update(e)
	case event.IMECompositionEnd:
		w.ime.reset()
		w.commitComposition(ctx, e.Text)
	case event.IMECanceled, event.IMEDisabled:
		// The platform ended it, so there is nothing to cancel there.
		w.ime.reset()
	case event.IMEDeleteSurrounding:
		w.deleteSurrounding(ctx, e.Before, e.After)
	default:
		return false
	}
	w.SetNeedsRedraw(true)
	ctx.InvalidateRect(w.Bounds())
	return true
}

// handleIMEKey cancels an active composition on Escape. Other keys keep
// their normal meaning.
func handleIMEKey(w *Widget, ctx widget.Context, e *event.KeyEvent) bool {
	if !w.ime.active || !w.IsFocused() || e.KeyType != event.KeyPress || e.Key != event.KeyEscape {
		return false
	}
	w.CancelComposition()
	ctx.InvalidateRect(w.Bounds())
	return true
}

// commitComposition inserts committed text at the caret, replacing any
// selection, as one edit: one undo step and one change notification.
// Control characters are dropped, as for typed characters.
func (w *Widget) commitComposition(ctx widget.Context, committed string) {
	committed = printable(committed)
	if committed == "" {
		return
	}
	w.syncUndo()
	before := w.resolvedText()
	w.deleteSelection()
	w.insertText(committed)
	if w.resolvedText() != before {
		w.notifyChange(ctx)
	}
}

// deleteSurrounding deletes before bytes before and after bytes after the
// insertion point, as one edit. With a selection the counts apply outside
// it and the selection is kept. A count that ends inside a character is
// shortened to the character boundary: only whole characters the input
// method asked for are deleted.
func (w *Widget) deleteSurrounding(ctx widget.Context, before, after int) {
	text := w.resolvedText()
	n := utf8.RuneCountInString(text)
	startRune, endRune := w.sel.OrderedRange()
	startRune, endRune = clampPos(startRune, n), clampPos(endRune, n)
	selStart, selEnd := byteOffset(text, startRune), byteOffset(text, endRune)

	from := max(selStart-max(before, 0), 0)
	for from < selStart && !utf8.RuneStart(text[from]) {
		from++
	}
	to := min(selEnd+max(after, 0), len(text))
	for to > selEnd && to < len(text) && !utf8.RuneStart(text[to]) {
		to--
	}
	if from == selStart && to == selEnd {
		return
	}

	w.syncUndo()
	removed := utf8.RuneCountInString(text[from:selStart])
	w.setText(text[:from] + text[selStart:selEnd] + text[to:])
	cursorAtEnd := w.sel.cursor >= w.sel.anchor
	start, end := startRune-removed, endRune-removed
	if cursorAtEnd {
		w.sel.anchor, w.sel.cursor = start, end
	} else {
		w.sel.anchor, w.sel.cursor = end, start
	}
	w.notifyChange(ctx)
}

// imeView is what Draw shows while a composition has preedit text: the
// value with the preedit in place of the selection.
type imeView struct {
	active bool

	// text is the composed text: value before the selection, preedit,
	// value after the selection.
	text string

	// caret is the rune index of the caret in text; showCaret is false when
	// the input method hides it.
	caret     int
	showCaret bool

	// start and end are the preedit's rune span in text; targetStart and
	// targetEnd the clause being converted (equal when there is none).
	start, end             int
	targetStart, targetEnd int
}

// compositionView builds the composed text for value. It is inactive while
// no composition has preedit text, so starting a composition does not hide
// the selection before the input method shows anything.
func (w *Widget) compositionView(value string) imeView {
	c := &w.ime
	if !c.active || c.text == "" {
		return imeView{}
	}
	runes := []rune(value)
	start, end := w.sel.OrderedRange()
	start, end = clampPos(start, len(runes)), clampPos(end, len(runes))

	var b strings.Builder
	b.Grow(len(value) + len(c.text))
	b.WriteString(string(runes[:start]))
	b.WriteString(c.text)
	b.WriteString(string(runes[end:]))

	runeAt := func(byteOff int) int { return start + utf8.RuneCountInString(c.text[:byteOff]) }
	v := imeView{
		active:      true,
		text:        b.String(),
		start:       start,
		end:         runeAt(len(c.text)),
		targetStart: runeAt(c.target.Start),
		targetEnd:   runeAt(c.target.End),
	}
	if c.cursor == event.IMEHiddenCursor {
		v.caret = v.end
	} else {
		v.caret, v.showCaret = runeAt(c.cursor.End), true
	}
	return v
}

// CompositionPainter is an optional extension of [Painter] for drawing the
// input method preedit decoration. Painters that do not implement it get a
// neutral underline.
type CompositionPainter interface {
	PaintComposition(canvas widget.Canvas, st *CompositionPaintState)
}

// CompositionPaintState describes the preedit decoration to draw.
type CompositionPaintState struct {
	// ContentRect is the clip rectangle, as in [PaintState].
	ContentRect geometry.Rect

	// Underline spans the whole preedit just below the text.
	Underline geometry.Rect

	// Target spans the clause the input method is converting, drawn
	// heavier; it is empty when there is none.
	Target geometry.Rect
}

// compositionFallbackColor is visible on both light and dark fields.
var compositionFallbackColor = widget.RGBA(0.5, 0.5, 0.5, 1)

// PaintComposition underlines the preedit in the text color.
func (DefaultPainter) PaintComposition(canvas widget.Canvas, st *CompositionPaintState) {
	paintCompositionUnderline(canvas, st, defaultColorScheme.TextColor)
}

func paintCompositionUnderline(canvas widget.Canvas, st *CompositionPaintState, color widget.Color) {
	canvas.PushClip(st.ContentRect)
	defer canvas.PopClip()
	canvas.DrawRect(st.Underline, color)
	if !st.Target.IsEmpty() {
		canvas.DrawRect(st.Target, color)
	}
}

// Underline thicknesses for the preedit and its target clause.
const (
	compositionUnderline float32 = 1
	compositionTarget    float32 = 2
)

// paintIME records the caret rectangle for the IME candidate window and,
// while composing, draws the preedit underline. caretRect is the caret at
// caret in displayText, already shifted by the scroll offset.
func (w *Widget) paintIME(canvas widget.Canvas, tm *textmetrics.Metrics, contentRect geometry.Rect, displayText string, caretRect geometry.Rect, v imeView) {
	w.ime.caret, w.ime.caretValid = caretRect, true
	if !v.active {
		return
	}
	span := func(from, to int, thickness float32) geometry.Rect {
		x1 := tm.CursorX(contentRect, displayText, from) + w.scrollOffsetX
		x2 := tm.CursorX(contentRect, displayText, to) + w.scrollOffsetX
		y := caretRect.Max.Y
		return geometry.Rect{Min: geometry.Pt(x1, y), Max: geometry.Pt(x2, y+thickness)}
	}
	st := &CompositionPaintState{
		ContentRect: contentRect,
		Underline:   span(v.start, v.end, compositionUnderline),
	}
	if v.targetEnd > v.targetStart {
		st.Target = span(v.targetStart, v.targetEnd, compositionTarget)
	}
	if cp, ok := w.painter.(CompositionPainter); ok {
		cp.PaintComposition(canvas, st)
		return
	}
	paintCompositionUnderline(canvas, st, compositionFallbackColor)
}

// Verify Widget implements the IME client interface at compile time.
var _ widget.IMEClient = (*Widget)(nil)
