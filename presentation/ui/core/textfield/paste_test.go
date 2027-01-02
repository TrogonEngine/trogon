package textfield_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
)

func TestPaste(t *testing.T) {
	tests := []struct {
		name       string
		opts       []textfield.Option
		start      int // where the caret goes with Home and Right; -1 selects all
		text, want string
		changed    bool
	}{
		{name: "at the caret", opts: []textfield.Option{textfield.InitialValue("ad")}, start: 1, text: "bc", want: "abcd", changed: true},
		{name: "over the selection", opts: []textfield.Option{textfield.InitialValue("old")}, start: -1, text: "new", want: "new", changed: true},
		{name: "control characters", opts: []textfield.Option{textfield.InitialValue("")}, text: "a\r\nb\tc\x7f\b", want: "abc", changed: true},
		{name: "only control characters", opts: []textfield.Option{textfield.InitialValue("keep")}, start: -1, text: "\n", want: "keep"},
		{name: "cut to the most characters", opts: []textfield.Option{textfield.InitialValue("ab"), textfield.MaxLength(5)}, start: 1, text: "xyzzy", want: "axyzb", changed: true},
		{name: "full", opts: []textfield.Option{textfield.InitialValue("abc"), textfield.MaxLength(3)}, start: 3, text: "d", want: "abc"},
		{name: "a full field over the selection", opts: []textfield.Option{textfield.InitialValue("abc"), textfield.MaxLength(3)}, start: -1, text: "défg", want: "déf", changed: true},
		{name: "runes of many bytes", opts: []textfield.Option{textfield.InitialValue("日本")}, start: 1, text: "😀é", want: "日😀é本", changed: true},
		{name: "disabled", opts: []textfield.Option{textfield.InitialValue("x"), textfield.Disabled(true)}, text: "y", want: "x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			changes := 0
			tf, ctx := focusedField(append(tt.opts, textfield.OnChange(func(string) { changes++ }))...)
			pressKey(tf, ctx, event.KeyHome, event.ModNone)
			if tt.start < 0 {
				pressKey(tf, ctx, event.KeyA, event.ModCtrl)
			}
			for range tt.start {
				pressKey(tf, ctx, event.KeyRight, event.ModNone)
			}
			if got := tf.Paste(tt.text); got != tt.changed {
				t.Errorf("Paste = %v, want %v", got, tt.changed)
			}
			if tf.Text() != tt.want {
				t.Errorf("text = %q, want %q", tf.Text(), tt.want)
			}
			if want := map[bool]int{true: 1}[tt.changed]; changes != want {
				t.Errorf("%d changes, want %d", changes, want)
			}
		})
	}
}

// A paste is one edit, and the caret ends after it.
func TestPasteUndo(t *testing.T) {
	tf, ctx := focusedField(textfield.InitialValue("ac"))
	pressKey(tf, ctx, event.KeyHome, event.ModNone)
	pressKey(tf, ctx, event.KeyRight, event.ModNone)
	tf.Paste("bbb")
	if tf.CursorPosition() != 4 {
		t.Errorf("caret at %d, want 4", tf.CursorPosition())
	}
	pressKey(tf, ctx, event.KeyZ, event.ModCtrl)
	if tf.Text() != "ac" || tf.CursorPosition() != 1 {
		t.Errorf("after undo %q with the caret at %d, want \"ac\" at 1", tf.Text(), tf.CursorPosition())
	}
}

// Ctrl+V drops line breaks too, which a field of one line cannot show.
func TestClipboard_PasteDropsControls(t *testing.T) {
	useClipboard(t, "one\ntwo")
	tf, ctx := focusedField()
	pressKey(tf, ctx, event.KeyV, event.ModCtrl)
	if tf.Text() != "onetwo" {
		t.Errorf("text = %q, want %q", tf.Text(), "onetwo")
	}
}
