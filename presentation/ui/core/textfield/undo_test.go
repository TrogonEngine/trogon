package textfield_test

import (
	"fmt"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func focusedField(opts ...textfield.Option) (*textfield.Widget, widget.Context) {
	tf := textfield.New(opts...)
	tf.SetBounds(geometry.NewRect(0, 0, 300, 48))
	tf.SetFocused(true)
	return tf, widget.NewContext()
}

func undoKey(tf *textfield.Widget, ctx widget.Context) bool {
	return pressKey(tf, ctx, event.KeyZ, event.ModCtrl)
}

// Each edit is one undo step; undo restores the text and the cursor from
// before the edit, and redo (Ctrl+Y or Ctrl+Shift+Z) reapplies it.
func TestUndo_StepsBackAndForward(t *testing.T) {
	var changes []string
	tf, ctx := focusedField(textfield.InitialValue("ab"), textfield.OnChange(func(s string) { changes = append(changes, s) }))
	typeRune(tf, ctx, 'c')
	pressKey(tf, ctx, event.KeyLeft, event.ModNone)
	pressKey(tf, ctx, event.KeyBackspace, event.ModNone) // "ac", cursor 1

	if !undoKey(tf, ctx) || tf.Text() != "abc" || tf.CursorPosition() != 2 {
		t.Fatalf("after one undo: %q cursor %d, want \"abc\" cursor 2", tf.Text(), tf.CursorPosition())
	}
	undoKey(tf, ctx)
	if tf.Text() != "ab" || tf.CursorPosition() != 2 {
		t.Fatalf("after two undos: %q cursor %d, want \"ab\" cursor 2", tf.Text(), tf.CursorPosition())
	}
	if !pressKey(tf, ctx, event.KeyY, event.ModCtrl) || tf.Text() != "abc" {
		t.Fatalf("Ctrl+Y: %q, want \"abc\"", tf.Text())
	}
	if !pressKey(tf, ctx, event.KeyZ, event.ModCtrl|event.ModShift) || tf.Text() != "ac" || tf.CursorPosition() != 1 {
		t.Fatalf("Ctrl+Shift+Z: %q cursor %d, want \"ac\" cursor 1", tf.Text(), tf.CursorPosition())
	}
	want := fmt.Sprint([]string{"abc", "ac", "abc", "ab", "abc", "ac"})
	if fmt.Sprint(changes) != want {
		t.Errorf("OnChange saw %v, want %v", changes, want)
	}
}

// The undo keys are consumed even when there is nothing to undo or redo, so
// a focused field never lets them through to an application undo.
func TestUndo_ConsumedWithoutHistory(t *testing.T) {
	tf, ctx := focusedField(textfield.InitialValue("keep"))
	if !undoKey(tf, ctx) || !pressKey(tf, ctx, event.KeyY, event.ModCtrl) {
		t.Fatal("an undo key with no history was not consumed")
	}
	if tf.Text() != "keep" {
		t.Errorf("text = %q, want \"keep\"", tf.Text())
	}
	if !tf.GrabsKey(event.KeyZ) || !tf.GrabsKey(event.KeyY) || tf.GrabsKey(event.KeyS) {
		t.Error("GrabsKey must claim exactly Z and Y")
	}

	blurred := textfield.New(textfield.InitialValue("x"))
	if undoKey(blurred, ctx) {
		t.Error("an unfocused field consumed Ctrl+Z")
	}
}

// Undo restores a selection that a typed character replaced, and a new edit
// after an undo discards the steps that could have been redone.
func TestUndo_SelectionAndBranching(t *testing.T) {
	tf, ctx := focusedField(textfield.InitialValue("hello"))
	pressKey(tf, ctx, event.KeyA, event.ModCtrl)
	typeRune(tf, ctx, 'x')
	undoKey(tf, ctx)
	if a, b := tf.Selection(); tf.Text() != "hello" || a != 0 || b != 5 {
		t.Fatalf("undo: %q selection %d..%d, want \"hello\" 0..5", tf.Text(), a, b)
	}
	typeRune(tf, ctx, 'y')
	pressKey(tf, ctx, event.KeyY, event.ModCtrl)
	if tf.Text() != "y" {
		t.Errorf("redo after a new edit: %q, want \"y\"", tf.Text())
	}
}

// Text set from outside (SetText or a bound signal) starts a new history,
// so undo never brings back text the program replaced.
func TestUndo_ExternalChangeRestarts(t *testing.T) {
	tf, ctx := focusedField()
	typeRune(tf, ctx, 'a')
	tf.SetText("loaded")
	undoKey(tf, ctx)
	if tf.Text() != "loaded" {
		t.Errorf("undo crossed SetText: %q", tf.Text())
	}
	typeRune(tf, ctx, '!')
	undoKey(tf, ctx)
	if tf.Text() != "loaded" {
		t.Errorf("undo after SetText: %q, want \"loaded\"", tf.Text())
	}
}

// The history keeps the most recent edits only.
func TestUndo_Bounded(t *testing.T) {
	tf, ctx := focusedField()
	for range 150 {
		typeRune(tf, ctx, 'a')
	}
	for range 200 {
		undoKey(tf, ctx)
	}
	if got := len([]rune(tf.Text())); got != 51 {
		t.Errorf("after undoing everything %d runes remain, want 51 (100 states kept)", got)
	}
}
