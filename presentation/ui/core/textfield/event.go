package textfield

import (
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/internal/grapheme"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// handleEvent processes input events for the text field widget.
// It manages hover, focus, text editing, and selection states.
func handleEvent(w *Widget, ctx widget.Context, e event.Event) bool {
	if w.cfg.ResolvedDisabled() {
		return false
	}

	// A bound signal may have made the text shorter.
	n := len(w.textRunes())
	w.sel.cursor, w.sel.anchor = clampPos(w.sel.cursor, n), clampPos(w.sel.anchor, n)

	switch ev := e.(type) {
	case *event.MouseEvent:
		return handleMouseEvent(w, ctx, ev)
	case *event.KeyEvent:
		if handleIMEKey(w, ctx, ev) {
			return true
		}
		return handleKeyEvent(w, ctx, ev)
	case *event.IMEEvent:
		return handleIMEEvent(w, ctx, ev)
	default:
		return false
	}
}

// handleMouseEvent processes mouse events for focus and hover state.
//
// Cursor placement, selection, drag, and multi-click are handled by the
// TapAndDragRecognizer via the gesture system (ADR-049 Phase 3, #225).
// Only hover (Enter/Leave) and focus acquisition (Press) remain here.
func handleMouseEvent(w *Widget, ctx widget.Context, e *event.MouseEvent) bool {
	switch e.MouseType {
	case event.MouseEnter:
		w.hovered = true
		ctx.SetCursor(widget.CursorText)
		w.SetNeedsRedraw(true)
		ctx.InvalidateRect(w.Bounds())
		return true

	case event.MouseLeave:
		w.hovered = false
		ctx.SetCursor(widget.CursorDefault)
		w.SetNeedsRedraw(true)
		ctx.InvalidateRect(w.Bounds())
		return true

	case event.MousePress:
		return handleMousePress(w, ctx, e)

	default:
		return false
	}
}

// handleMousePress handles focus acquisition and cursor placement via the
// derived MouseEvent from HandlePointerEvent. The mouse position is in
// draw-local coordinates (after Box dispatch translation).
//
// The gesture recognizer's OnTapDown also places the cursor (for double/triple
// click handling), but this handler runs AFTER the gesture callback and uses
// the correctly-translated position from the derived event, ensuring accurate
// cursor placement on single clicks.
func handleMousePress(w *Widget, ctx widget.Context, e *event.MouseEvent) bool {
	if e.Button != event.ButtonLeft {
		return false
	}

	ctx.RequestFocus(w)

	// The gesture recognizer's OnTapDown fires BEFORE this derived
	// MousePress handler (Part 1 vs Part 2 ordering in HandlePointerEvent).
	// For multi-click (double/triple), OnTapDown sets gestureHandledTap=true
	// and performs word/line selection. Skip cursor placement to preserve it.
	if w.gestureHandledTap {
		w.gestureHandledTap = false
	} else {
		runes := w.textRunes()
		pos := positionFromLocal(w, e.Position)
		pos = clampPos(pos, len(runes))

		if e.Modifiers()&event.ModShift != 0 {
			w.sel.SetCursorKeepSelection(pos)
		} else {
			w.sel.SetCursor(pos)
		}
	}

	w.SetNeedsRedraw(true)
	ctx.InvalidateRect(w.Bounds())
	return true
}

// handleKeyEvent processes keyboard events for text editing and navigation.
func handleKeyEvent(w *Widget, ctx widget.Context, e *event.KeyEvent) bool {
	if !w.IsFocused() {
		return false
	}

	// Only handle press and repeat events.
	if e.KeyType == event.KeyRelease {
		return false
	}

	shift := e.Modifiers().IsShift()
	ctrl := e.Modifiers().IsCtrl()
	w.syncUndo()

	if ctrl {
		switch e.Key {
		case event.KeyZ:
			if shift {
				return handleUndo(w, ctx, +1)
			}
			return handleUndo(w, ctx, -1)
		case event.KeyY:
			return handleUndo(w, ctx, +1)
		case event.KeyA:
			return handleSelectAll(w, ctx)
		case event.KeyC:
			return handleCopy(w)
		case event.KeyX:
			return handleCut(w, ctx)
		case event.KeyV:
			return handlePaste(w, ctx)
		}
	}
	switch e.Key {
	case event.KeyLeft, event.KeyRight:
		// A left arrow advances in an RTL paragraph, a right arrow in LTR.
		if (e.Key == event.KeyRight) != w.readsRight() {
			return handleArrowRight(w, ctx, shift, ctrl)
		}
		return handleArrowLeft(w, ctx, shift, ctrl)
	case event.KeyHome:
		return handleHome(w, ctx, shift)
	case event.KeyEnd:
		return handleEnd(w, ctx, shift)
	case event.KeyBackspace:
		return handleBackspace(w, ctx)
	case event.KeyDelete:
		return handleDelete(w, ctx)
	case event.KeyEnter, event.KeyNumpadEnter:
		return handleEnter(w, e)
	case event.KeyTab:
		return false // Let tab propagate for focus navigation
	default:
		return handleCharInput(w, ctx, e)
	}
}

// handleSelectAll selects all text in the field.
func handleSelectAll(w *Widget, ctx widget.Context) bool {
	runes := w.textRunes()
	w.sel.SelectAll(len(runes))
	// ADR-028: visual only — selection highlight change.
	w.SetNeedsRedraw(true)
	ctx.InvalidateRect(w.Bounds())
	return true
}

// handleCopy copies selected text to the clipboard.
func handleCopy(w *Widget) bool {
	if !w.sel.HasSelection() {
		return true
	}
	runes := w.textRunes()
	start, end := w.sel.OrderedRange()
	w.sel.copyToClipboard(string(runes[start:end]))
	return true
}

// handleCut cuts selected text to the clipboard.
func handleCut(w *Widget, ctx widget.Context) bool {
	if !w.sel.HasSelection() {
		return true
	}
	runes := w.textRunes()
	start, end := w.sel.OrderedRange()
	w.sel.copyToClipboard(string(runes[start:end]))
	w.deleteSelection()
	w.notifyChange(ctx)
	return true
}

// handlePaste inserts clipboard text at the cursor position.
func handlePaste(w *Widget, ctx widget.Context) bool {
	if w.paste(w.sel.pasteFromClipboard()) {
		ctx.InvalidateRect(w.Bounds())
	}
	return true
}

// handleArrowLeft moves the cursor left, optionally extending selection.
func handleArrowLeft(w *Widget, ctx widget.Context, shift, ctrl bool) bool {
	runes := w.textRunes()
	var newPos int
	if ctrl {
		newPos = prevWordBoundary(runes, w.sel.cursor)
	} else {
		if !shift && w.sel.HasSelection() {
			start, _ := w.sel.OrderedRange()
			newPos = start
		} else {
			newPos = grapheme.Prev(runes, w.sel.cursor)
		}
	}

	if shift {
		w.sel.SetCursorKeepSelection(newPos)
	} else {
		w.sel.SetCursor(newPos)
	}
	// ADR-028: visual only — cursor/selection position change.
	w.SetNeedsRedraw(true)
	ctx.InvalidateRect(w.Bounds())
	return true
}

// handleArrowRight moves the cursor right, optionally extending selection.
func handleArrowRight(w *Widget, ctx widget.Context, shift, ctrl bool) bool {
	runes := w.textRunes()
	var newPos int
	if ctrl {
		newPos = nextWordBoundary(runes, w.sel.cursor)
	} else {
		if !shift && w.sel.HasSelection() {
			_, end := w.sel.OrderedRange()
			newPos = end
		} else {
			newPos = grapheme.Next(runes, w.sel.cursor)
		}
	}

	if shift {
		w.sel.SetCursorKeepSelection(newPos)
	} else {
		w.sel.SetCursor(newPos)
	}
	// ADR-028: visual only — cursor/selection position change.
	w.SetNeedsRedraw(true)
	ctx.InvalidateRect(w.Bounds())
	return true
}

// handleHome moves the cursor to the beginning of the line.
func handleHome(w *Widget, ctx widget.Context, shift bool) bool {
	if shift {
		w.sel.SetCursorKeepSelection(0)
	} else {
		w.sel.SetCursor(0)
	}
	// ADR-028: visual only — cursor position change.
	w.SetNeedsRedraw(true)
	ctx.InvalidateRect(w.Bounds())
	return true
}

// handleEnd moves the cursor to the end of the line.
func handleEnd(w *Widget, ctx widget.Context, shift bool) bool {
	runes := w.textRunes()
	if shift {
		w.sel.SetCursorKeepSelection(len(runes))
	} else {
		w.sel.SetCursor(len(runes))
	}
	// ADR-028: visual only — cursor position change.
	w.SetNeedsRedraw(true)
	ctx.InvalidateRect(w.Bounds())
	return true
}

// handleBackspace deletes the character before the cursor or the selection.
func handleBackspace(w *Widget, ctx widget.Context) bool {
	if w.sel.HasSelection() {
		w.deleteSelection()
		w.notifyChange(ctx)
		return true
	}

	if w.sel.cursor == 0 {
		return true
	}

	runes := w.textRunes()
	pos := min(w.sel.cursor, len(runes))
	from := grapheme.Prev(runes, pos)
	newRunes := make([]rune, 0, len(runes)-(pos-from))
	newRunes = append(newRunes, runes[:from]...)
	newRunes = append(newRunes, runes[pos:]...)
	w.setText(string(newRunes))
	w.sel.SetCursor(from)
	w.notifyChange(ctx)
	return true
}

// handleDelete deletes the character after the cursor or the selection.
func handleDelete(w *Widget, ctx widget.Context) bool {
	if w.sel.HasSelection() {
		w.deleteSelection()
		w.notifyChange(ctx)
		return true
	}

	runes := w.textRunes()
	if w.sel.cursor >= len(runes) {
		return true
	}

	pos := w.sel.cursor
	to := grapheme.Next(runes, pos)
	newRunes := make([]rune, 0, len(runes)-(to-pos))
	newRunes = append(newRunes, runes[:pos]...)
	newRunes = append(newRunes, runes[to:]...)
	w.setText(string(newRunes))
	w.notifyChange(ctx)
	return true
}

// handleEnter submits the text field value.
func handleEnter(w *Widget, e *event.KeyEvent) bool {
	if e.IsRepeat() {
		return true
	}
	// Invalid input remains editable. A correction still belongs to the
	// same edit until the user leaves the field.
	text := w.resolvedText()
	if !w.HasError() && w.IsEnabled() {
		w.commit()
	}
	if w.cfg.onSubmit != nil {
		w.cfg.onSubmit(text)
	}
	return true
}

// handleCharInput inserts a printable character at the cursor position.
func handleCharInput(w *Widget, ctx widget.Context, e *event.KeyEvent) bool {
	if !e.HasRune() {
		return false
	}

	r := e.Rune
	// Filter out control characters.
	if r < ' ' || r == 0x7f {
		return false
	}

	w.deleteSelection()

	// Check max length.
	runes := w.textRunes()
	if w.cfg.maxLength > 0 && len(runes) >= w.cfg.maxLength {
		return true
	}

	w.insertText(string(r))
	w.notifyChange(ctx)
	return true
}
