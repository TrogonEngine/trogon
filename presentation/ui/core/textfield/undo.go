package textfield

import (
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// maxUndo caps the edits a field remembers. The oldest are dropped first.
const maxUndo = 100

// editState is one point in a field's undo history: the text and the
// selection to restore with it.
type editState struct {
	text           string
	cursor, anchor int
}

// undoHistory holds the edits of one field. states[at] is the current text.
// It belongs to the field, so undo and redo while the field is focused
// never reach an application-wide undo stack.
type undoHistory struct {
	states []editState
	at     int
}

// state returns the field's current text and selection.
func (w *Widget) state() editState {
	return editState{text: w.resolvedText(), cursor: w.sel.cursor, anchor: w.sel.anchor}
}

// syncUndo runs before each key the focused field handles. It starts the
// history from the current text, restarts it when the text was changed from
// outside (SetText or a bound signal), and otherwise remembers the current
// selection so undoing the next edit puts the cursor back where it was.
func (w *Widget) syncUndo() {
	h := &w.undo
	now := w.state()
	if len(h.states) == 0 || h.states[h.at].text != now.text {
		h.states, h.at = append(h.states[:0], now), 0
		return
	}
	h.states[h.at] = now
}

// recordUndo adds the current text to the history after an edit changed it,
// discarding any edits that were undone.
func (w *Widget) recordUndo() {
	h := &w.undo
	now := w.state()
	if len(h.states) == 0 || h.states[h.at].text == now.text {
		return
	}
	h.states = append(h.states[:h.at+1], now)
	if len(h.states) > maxUndo {
		h.states = h.states[len(h.states)-maxUndo:]
	}
	h.at = len(h.states) - 1
}

// handleUndo steps the history back (step -1) or forward (step +1) and
// restores that text and selection. It always consumes the key, even with
// nothing to undo, so the shortcut does not fall through to the
// application while a field is focused.
func handleUndo(w *Widget, ctx widget.Context, step int) bool {
	h := &w.undo
	next := h.at + step
	if next < 0 || next >= len(h.states) {
		return true
	}
	h.at = next
	s := h.states[next]
	w.setText(s.text)
	w.sel.cursor, w.sel.anchor = s.cursor, s.anchor
	w.notifyChange(ctx)
	return true
}

// GrabsKey keeps the undo keys (Z for Ctrl+Z and Ctrl+Shift+Z, Y for Ctrl+Y)
// from window shortcuts while the field is focused, so they undo typing in
// the field instead of reaching an application-wide undo.
// Implements [widget.KeyGrabber].
func (w *Widget) GrabsKey(k event.Key) bool {
	return k == event.KeyZ || k == event.KeyY
}
